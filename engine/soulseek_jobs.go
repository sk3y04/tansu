package engine

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/sk3y04/provenance-engine/internal/slskd"
)

// Soulseek download jobs
// -----------------------------------------------------------------------------
//
// A download job is durable: the record lives on disk, carries the peer, the
// pinned destination and every file, and is what the reconciler and the importer
// read after a restart. The facade owns creation, listing and cancellation; it
// does not reconcile transfers or import captures, because both need the capture
// pipeline rather than a single request.

// ErrSoulseekJob rejects a malformed enqueue request or job reference.
var ErrSoulseekJob = errors.New("engine: invalid soulseek job")

// MaxSoulseekJobFiles bounds one enqueue batch.
const MaxSoulseekJobFiles = 200

// SoulseekJobItem is one file of a job.
type SoulseekJobItem struct {
	RemoteFilename string `json:"remoteFilename"`
	SizeBytes      int64  `json:"sizeBytes"`
	TransferID     string `json:"transferId,omitempty"`
	State          string `json:"state,omitempty"`
	LocalPath      string `json:"localPath,omitempty"`
	Rejected       bool   `json:"rejected,omitempty"`
	FailureReason  string `json:"failureReason,omitempty"`
}

// SoulseekJob is one durable download job.
type SoulseekJob struct {
	ID                string            `json:"id"`
	Peer              string            `json:"peer"`
	Directory         string            `json:"directory,omitempty"`
	SearchID          string            `json:"searchId,omitempty"`
	SearchText        string            `json:"searchText,omitempty"`
	Status            string            `json:"status"`
	DestinationSubdir string            `json:"destinationSubdir"`
	TotalBytes        int64             `json:"totalBytes"`
	CreatedAt         time.Time         `json:"createdAt"`
	UpdatedAt         time.Time         `json:"updatedAt"`
	FailureReason     string            `json:"failureReason,omitempty"`
	ImportRoot        string            `json:"importRoot,omitempty"`
	Items             []SoulseekJobItem `json:"items"`
}

// SoulseekEnqueueRequest asks for one peer folder to be downloaded.
type SoulseekEnqueueRequest struct {
	// JobRoot is where the durable job records are written. It must be absolute.
	JobRoot string
	// SearchID and SearchText record which search produced this folder.
	SearchID   string
	SearchText string
	// Peer is the peer's username.
	Peer string
	// Directory is the peer's folder, kept for display and for "try another
	// source" without a fresh search.
	Directory string
	// Files are the exact remote files to fetch, as the search reported them.
	Files []SoulseekFile
}

// SoulseekEnqueue records a durable job and enqueues its transfers.
//
// The destination is not the caller's to choose: it is pinned to
// "provenance/<job id>", so a job can never be steered outside the download root
// and a restart can always find its own bytes.
func SoulseekEnqueue(ctx context.Context, profile SoulseekProfile, req SoulseekEnqueueRequest) (SoulseekJob, error) {
	jobRoot := strings.TrimSpace(req.JobRoot)
	if jobRoot == "" || !filepath.IsAbs(jobRoot) {
		return SoulseekJob{}, fmt.Errorf("%w: the job root must be absolute", ErrSoulseekJob)
	}
	peer := strings.TrimSpace(req.Peer)
	if peer == "" || len(peer) > 64 {
		return SoulseekJob{}, fmt.Errorf("%w: a peer name of 1..64 characters is required", ErrSoulseekJob)
	}
	if len(req.Files) == 0 || len(req.Files) > MaxSoulseekJobFiles {
		return SoulseekJob{}, fmt.Errorf("%w: 1..%d files per job", ErrSoulseekJob, MaxSoulseekJobFiles)
	}

	client, err := soulseekClient(profile)
	if err != nil {
		return SoulseekJob{}, err
	}
	store, err := slskd.OpenJobStore(jobRoot)
	if err != nil {
		return SoulseekJob{}, err
	}

	jobID, err := slskd.NewJobID()
	if err != nil {
		return SoulseekJob{}, err
	}
	now := time.Now().UTC()
	items := make([]slskd.Item, 0, len(req.Files))
	batch := make([]slskd.EnqueueBatchItem, 0, len(req.Files))
	for _, file := range req.Files {
		remote := strings.TrimSpace(file.Path)
		if err := validateRemotePath(remote); err != nil {
			return SoulseekJob{}, err
		}
		if file.SizeBytes <= 0 {
			return SoulseekJob{}, fmt.Errorf("%w: %q has no size", ErrSoulseekJob, remote)
		}
		items = append(items, slskd.Item{RemoteFilename: remote, Size: file.SizeBytes})
		batch = append(batch, slskd.EnqueueBatchItem{Filename: remote, Size: file.SizeBytes})
	}

	destination := "provenance/" + jobID
	job, err := store.Create(slskd.Job{
		ID:                jobID,
		SearchID:          strings.TrimSpace(req.SearchID),
		SearchText:        strings.TrimSpace(req.SearchText),
		Peer:              peer,
		PeerDirectory:     strings.TrimSpace(req.Directory),
		DestinationSubdir: destination,
		Status:            slskd.JobQueued,
		CreatedAt:         now,
		UpdatedAt:         now,
		Items:             items,
	})
	if err != nil {
		return SoulseekJob{}, err
	}

	response, enqueueErr := client.EnqueueBatch(ctx, slskd.EnqueueBatchRequest{
		ID:       jobID,
		SearchID: job.SearchID,
		Username: peer,
		Files:    batch,
		Options: &slskd.EnqueueBatchOptions{
			Destination: destination,
			ExternalID:  jobID,
		},
	})

	// Whatever slskd did, the record is updated: a rejected file is marked so the
	// job cannot wait forever for a transfer that will never exist.
	updated, err := store.Update(jobID, func(stored *slskd.Job) error {
		if enqueueErr != nil {
			stored.Status = slskd.JobFailed
			stored.FailureReason = enqueueErr.Error()
			return nil
		}
		stored.Status = slskd.JobInProgress
		transfers := []slskd.Transfer(nil)
		if response != nil && response.Batch != nil {
			transfers = response.Batch.Transfers
		}
		byFilename := make(map[string]slskd.Transfer, len(transfers))
		for _, transfer := range transfers {
			byFilename[transfer.Filename] = transfer
		}
		refused := make(map[string]string)
		if response != nil {
			for _, failure := range response.Failures {
				refused[failure.Filename] = failure.Message
			}
		}
		for i := range stored.Items {
			transfer, ok := byFilename[stored.Items[i].RemoteFilename]
			if !ok {
				stored.Items[i].Rejected = true
				stored.Items[i].FailureReason = refused[stored.Items[i].RemoteFilename]
				if stored.Items[i].FailureReason == "" {
					stored.Items[i].FailureReason = "slskd returned no transfer"
				}
				continue
			}
			stored.Items[i].TransferID = transfer.ID
			stored.Items[i].State = transfer.State
		}
		stored.UpdatedAt = time.Now().UTC()
		return nil
	})
	if err != nil {
		return SoulseekJob{}, err
	}
	if enqueueErr != nil {
		return mapSoulseekJob(updated), enqueueErr
	}
	return mapSoulseekJob(updated), nil
}

// SoulseekJobs lists the durable jobs, newest first.
//
// The store sorts oldest first (it is a log), so the facade reverses it: a reader
// wants the job it just started at the top, and the two paths — a fresh enqueue
// and a reload — must agree on the order.
func SoulseekJobs(jobRoot string) ([]SoulseekJob, error) {
	root := strings.TrimSpace(jobRoot)
	if root == "" || !filepath.IsAbs(root) {
		return nil, fmt.Errorf("%w: the job root must be absolute", ErrSoulseekJob)
	}
	store, err := slskd.OpenJobStore(root)
	if err != nil {
		return nil, err
	}
	jobs, err := store.List()
	if err != nil {
		return nil, err
	}
	out := make([]SoulseekJob, 0, len(jobs))
	for i := len(jobs) - 1; i >= 0; i-- {
		out = append(out, mapSoulseekJob(jobs[i]))
	}
	return out, nil
}

// SoulseekCancel cancels every transfer of a job and marks it cancelled.
func SoulseekCancel(ctx context.Context, profile SoulseekProfile, jobRoot, jobID string) (SoulseekJob, error) {
	root := strings.TrimSpace(jobRoot)
	if root == "" || !filepath.IsAbs(root) {
		return SoulseekJob{}, fmt.Errorf("%w: the job root must be absolute", ErrSoulseekJob)
	}
	if !slskd.ValidJobID(strings.TrimSpace(jobID)) {
		return SoulseekJob{}, fmt.Errorf("%w: %q is not a job id", ErrSoulseekJob, jobID)
	}
	client, err := soulseekClient(profile)
	if err != nil {
		return SoulseekJob{}, err
	}
	store, err := slskd.OpenJobStore(root)
	if err != nil {
		return SoulseekJob{}, err
	}
	existing, err := store.Get(jobID)
	if err != nil {
		return SoulseekJob{}, err
	}

	// Cancel what exists, then record the outcome: a transfer slskd already
	// forgot is not an error the user needs to see.
	var cancelErr error
	for _, item := range existing.Items {
		if item.TransferID == "" {
			continue
		}
		if err := client.CancelDownload(ctx, existing.Peer, item.TransferID, false); err != nil {
			cancelErr = err
		}
	}
	updated, err := store.Update(jobID, func(stored *slskd.Job) error {
		stored.Status = slskd.JobCancelled
		stored.UpdatedAt = time.Now().UTC()
		return nil
	})
	if err != nil {
		return SoulseekJob{}, err
	}
	if cancelErr != nil {
		return mapSoulseekJob(updated), cancelErr
	}
	return mapSoulseekJob(updated), nil
}

// mapSoulseekJob converts a stored record into the facade shape.
func mapSoulseekJob(job slskd.Job) SoulseekJob {
	out := SoulseekJob{
		ID:                job.ID,
		Peer:              job.Peer,
		SearchID:          job.SearchID,
		SearchText:        job.SearchText,
		Status:            string(job.Status),
		DestinationSubdir: job.DestinationSubdir,
		CreatedAt:         job.CreatedAt,
		UpdatedAt:         job.UpdatedAt,
		FailureReason:     job.FailureReason,
		ImportRoot:        job.ImportRoot,
		Items:             make([]SoulseekJobItem, 0, len(job.Items)),
	}
	out.Directory = job.PeerDirectory
	if out.Directory == "" && len(job.Alternates) > 0 {
		// Older records kept the folder only as a candidate.
		out.Directory = job.Alternates[0].Directory
	}
	for _, item := range job.Items {
		out.Items = append(out.Items, SoulseekJobItem{
			RemoteFilename: item.RemoteFilename,
			SizeBytes:      item.Size,
			TransferID:     item.TransferID,
			State:          item.State,
			LocalPath:      item.LocalPath,
			Rejected:       item.Rejected,
			FailureReason:  item.FailureReason,
		})
		out.TotalBytes += item.Size
	}
	return out
}

// SoulseekPoll reconciles every pending job against slskd's transfer list.
//
// It refuses to guess: when slskd cannot be read, no job is touched, because
// "cannot see slskd" is not "slskd forgot the job".
func SoulseekPoll(ctx context.Context, profile SoulseekProfile, jobRoot string) ([]SoulseekJob, error) {
	root, err := soulseekJobRoot(jobRoot)
	if err != nil {
		return nil, err
	}
	client, err := soulseekClient(profile)
	if err != nil {
		return nil, err
	}
	store, err := slskd.OpenJobStore(root)
	if err != nil {
		return nil, err
	}
	jobs, err := slskd.NewReconciler(client, store).Poll(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]SoulseekJob, 0, len(jobs))
	for _, job := range jobs {
		out = append(out, mapSoulseekJob(job))
	}
	return out, nil
}

// SoulseekIngest imports every job whose bytes have arrived as a capture.
//
// importRoot is where the capture manifests and files are written; when empty the
// mount itself is used, matching the CLI. A job whose files are missing is left in
// IMPORT_FAILED with its staging bytes untouched: an import that is not verified
// must never cost the bytes.
func SoulseekIngest(ctx context.Context, profile SoulseekProfile, jobRoot, importRoot string, cleanup bool) ([]SoulseekJob, error) {
	root, err := soulseekJobRoot(jobRoot)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(profile.DownloadsMount) == "" {
		return nil, fmt.Errorf("%w: the profile does not map slskd's download root", ErrSoulseekJob)
	}
	client, err := soulseekClient(profile)
	if err != nil {
		return nil, err
	}
	store, err := slskd.OpenJobStore(root)
	if err != nil {
		return nil, err
	}
	ingestor := &slskd.Ingestor{
		SlskdDownloadsRoot: profile.SlskdDownloadsRoot,
		Mount:              profile.DownloadsMount,
		ImportRoot:         strings.TrimSpace(importRoot),
		Cleanup:            cleanup,
		Client:             client,
	}
	ingestor.AttachStore(store)
	jobs, err := ingestor.IngestPending(ctx, store)
	out := make([]SoulseekJob, 0, len(jobs))
	for _, job := range jobs {
		out = append(out, mapSoulseekJob(job))
	}
	if err != nil {
		return out, err
	}
	return out, nil
}

// soulseekJobRoot validates the durable job directory.
func soulseekJobRoot(jobRoot string) (string, error) {
	root := strings.TrimSpace(jobRoot)
	if root == "" || !filepath.IsAbs(root) {
		return "", fmt.Errorf("%w: the job root must be absolute", ErrSoulseekJob)
	}
	return root, nil
}

// validateRemotePath shape-checks a peer-supplied path.
//
// The string is not a local path — slskd uses backslashes and the peer owns the
// name — but the importer later turns it into one. So an absolute path, a drive
// prefix, a `..` segment or a NUL byte is refused here, where the error still
// names the request, rather than silently accepted and resolved later.
func validateRemotePath(remote string) error {
	if remote == "" || len(remote) > 4096 {
		return fmt.Errorf("%w: every file needs a remote path", ErrSoulseekJob)
	}
	if strings.ContainsRune(remote, 0) {
		return fmt.Errorf("%w: remote path contains a NUL byte", ErrSoulseekJob)
	}
	if strings.HasPrefix(remote, "/") || strings.HasPrefix(remote, `\`) {
		return fmt.Errorf("%w: %q is absolute", ErrSoulseekJob, remote)
	}
	if len(remote) >= 2 && remote[1] == ':' {
		return fmt.Errorf("%w: %q carries a drive prefix", ErrSoulseekJob, remote)
	}
	for _, part := range strings.FieldsFunc(remote, func(r rune) bool { return r == '/' || r == '\\' }) {
		if part == ".." || part == "." {
			return fmt.Errorf("%w: %q contains a traversal segment", ErrSoulseekJob, remote)
		}
	}
	return nil
}
