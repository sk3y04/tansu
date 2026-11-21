package engine

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// fakeSlskd stands in for the slskd v0 API. It records the enqueue body so the
// test can assert what the facade actually asked for.
type fakeSlskd struct {
	t        *testing.T
	status   int
	response any
	gotPath  string
	gotKey   string
	gotBody  map[string]any
}

func (f *fakeSlskd) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.gotPath = r.URL.Path
	f.gotKey = r.Header.Get("X-API-Key")
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&f.gotBody)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(f.status)
	if f.response != nil {
		_ = json.NewEncoder(w).Encode(f.response)
	}
}

// TestSoulseekEnqueuePinsTheDestinationAndRecordsTheJob proves the durable half:
// the job is written before the request, the destination is pinned to the job id,
// the external id matches, and the transfer ids are stored so a cancel can find
// them.
func TestSoulseekEnqueuePinsTheDestinationAndRecordsTheJob(t *testing.T) {
	fake := &fakeSlskd{
		t:      t,
		status: http.StatusCreated,
		response: map[string]any{
			"batch": map[string]any{
				"id":       "batch-1",
				"username": "peer",
				"transfers": []map[string]any{
					{"id": "tr-1", "filename": `peer\albums\example\01.flac`, "size": 1024, "state": "Queued, Remotely"},
					{"id": "tr-2", "filename": `peer\albums\example\02.flac`, "size": 2048, "state": "Queued, Remotely"},
				},
			},
		},
	}
	server := httptest.NewServer(fake)
	defer server.Close()

	profile := SoulseekProfile{BaseURL: server.URL, APIKey: "test-key", Enabled: true}
	root := t.TempDir()

	job, err := SoulseekEnqueue(context.Background(), profile, SoulseekEnqueueRequest{
		JobRoot:    root,
		SearchID:   "search-1",
		SearchText: "example",
		Peer:       "peer",
		Directory:  `peer\albums\example`,
		Files: []SoulseekFile{
			{Path: `peer\albums\example\01.flac`, SizeBytes: 1024},
			{Path: `peer\albums\example\02.flac`, SizeBytes: 2048},
		},
	})
	if err != nil {
		t.Fatalf("enqueue: %v", err)
	}

	if fake.gotPath != "/api/v0/transfers/downloads/batches" {
		t.Fatalf("path = %q", fake.gotPath)
	}
	if fake.gotKey != "test-key" {
		t.Fatalf("api key header = %q", fake.gotKey)
	}
	options, _ := fake.gotBody["options"].(map[string]any)
	if options["externalId"] != job.ID {
		t.Fatalf("externalId = %v, want the job id %q", options["externalId"], job.ID)
	}
	if options["destination"] != "provenance/"+job.ID {
		t.Fatalf("destination = %v, want provenance/<job id>", options["destination"])
	}
	if fake.gotBody["username"] != "peer" {
		t.Fatalf("username = %v", fake.gotBody["username"])
	}

	if job.Status != "IN_PROGRESS" {
		t.Fatalf("status = %q, want IN_PROGRESS", job.Status)
	}
	if job.TotalBytes != 3072 {
		t.Fatalf("total bytes = %d, want 3072", job.TotalBytes)
	}
	if len(job.Items) != 2 || job.Items[0].TransferID != "tr-1" || job.Items[1].TransferID != "tr-2" {
		t.Fatalf("items = %+v, want both transfer ids recorded", job.Items)
	}

	// The record survives on disk: a restart can list it.
	jobs, err := SoulseekJobs(root)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(jobs) != 1 || jobs[0].ID != job.ID {
		t.Fatalf("jobs = %+v, want the enqueued job", jobs)
	}
}

// TestSoulseekEnqueueMarksRefusedFiles proves a partial batch does not leave the
// job waiting forever: a file with no transfer is marked rejected.
func TestSoulseekEnqueueMarksRefusedFiles(t *testing.T) {
	fake := &fakeSlskd{
		t:      t,
		status: http.StatusMultiStatus,
		response: map[string]any{
			"batch": map[string]any{
				"id": "batch-1",
				"transfers": []map[string]any{
					{"id": "tr-1", "filename": `peer\a\01.flac`, "size": 1024, "state": "Queued"},
				},
			},
			"failures": []map[string]any{
				{"filename": `peer\a\02.flac`, "message": "File not shared."},
			},
		},
	}
	server := httptest.NewServer(fake)
	defer server.Close()

	job, err := SoulseekEnqueue(context.Background(),
		SoulseekProfile{BaseURL: server.URL, APIKey: "k", Enabled: true},
		SoulseekEnqueueRequest{
			JobRoot: t.TempDir(),
			Peer:    "peer",
			Files: []SoulseekFile{
				{Path: `peer\a\01.flac`, SizeBytes: 1024},
				{Path: `peer\a\02.flac`, SizeBytes: 2048},
			},
		})
	if err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	if len(job.Items) != 2 {
		t.Fatalf("items = %d", len(job.Items))
	}
	if !job.Items[1].Rejected {
		t.Fatalf("second item = %+v, want rejected", job.Items[1])
	}
	if job.Items[1].FailureReason != "File not shared." {
		t.Fatalf("failure reason = %q", job.Items[1].FailureReason)
	}
}

// TestSoulseekEnqueueValidatesBeforeTouchingSlskd keeps bad requests local.
func TestSoulseekEnqueueValidatesBeforeTouchingSlskd(t *testing.T) {
	profile := SoulseekProfile{BaseURL: "http://127.0.0.1:1", APIKey: "k", Enabled: true}
	root := t.TempDir()
	cases := []struct {
		name string
		req  SoulseekEnqueueRequest
	}{
		{"relative root", SoulseekEnqueueRequest{JobRoot: "jobs", Peer: "peer", Files: []SoulseekFile{{Path: "a", SizeBytes: 1}}}},
		{"no peer", SoulseekEnqueueRequest{JobRoot: root, Files: []SoulseekFile{{Path: "a", SizeBytes: 1}}}},
		{"no files", SoulseekEnqueueRequest{JobRoot: root, Peer: "peer"}},
		{"file without size", SoulseekEnqueueRequest{JobRoot: root, Peer: "peer", Files: []SoulseekFile{{Path: "a"}}}},
		{"file without path", SoulseekEnqueueRequest{JobRoot: root, Peer: "peer", Files: []SoulseekFile{{SizeBytes: 1}}}},
	}
	for _, tc := range cases {
		if _, err := SoulseekEnqueue(context.Background(), profile, tc.req); !errors.Is(err, ErrSoulseekJob) {
			t.Errorf("%s: err = %v, want ErrSoulseekJob", tc.name, err)
		}
	}
	if _, err := SoulseekCancel(context.Background(), profile, root, "not-a-job"); !errors.Is(err, ErrSoulseekJob) {
		t.Errorf("bad job id: err = %v, want ErrSoulseekJob", err)
	}
	if _, err := SoulseekJobs("relative"); !errors.Is(err, ErrSoulseekJob) {
		t.Errorf("relative job root: err = %v, want ErrSoulseekJob", err)
	}
}

// TestSoulseekCancelCancelsEveryTransfer proves cancellation reaches slskd per
// transfer and always lands the record in CANCELLED.
func TestSoulseekCancelCancelsEveryTransfer(t *testing.T) {
	var cancelled []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/api/v0/transfers/downloads/batches" {
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"batch": map[string]any{"id": "b", "transfers": []map[string]any{
					{"id": "tr-1", "filename": `p\a\1.flac`, "size": 1, "state": "Queued"},
					{"id": "tr-2", "filename": `p\a\2.flac`, "size": 1, "state": "Queued"},
				}},
			})
			return
		}
		if r.Method == http.MethodDelete {
			cancelled = append(cancelled, r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	profile := SoulseekProfile{BaseURL: server.URL, APIKey: "k", Enabled: true}
	root := t.TempDir()
	job, err := SoulseekEnqueue(context.Background(), profile, SoulseekEnqueueRequest{
		JobRoot: root, Peer: "p",
		Files: []SoulseekFile{{Path: `p\a\1.flac`, SizeBytes: 1}, {Path: `p\a\2.flac`, SizeBytes: 1}},
	})
	if err != nil {
		t.Fatalf("enqueue: %v", err)
	}

	cancelledJob, err := SoulseekCancel(context.Background(), profile, root, job.ID)
	if err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if cancelledJob.Status != "CANCELLED" {
		t.Fatalf("status = %q, want CANCELLED", cancelledJob.Status)
	}
	if len(cancelled) != 2 {
		t.Fatalf("cancel requests = %v, want one per transfer", cancelled)
	}
	_ = filepath.Join(root, job.ID)
}

// swarmFake serves both the enqueue and the transfer listing endpoints, so a job
// can travel from enqueue to a fold-in of its transfer state.
func swarmFake(t *testing.T, transfers []map[string]any) (*httptest.Server, *[]string) {
	t.Helper()
	paths := &[]string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*paths = append(*paths, r.Method+" "+r.URL.Path)
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v0/transfers/downloads/batches":
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"batch": map[string]any{"id": "b", "transfers": transfers},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v0/transfers/downloads":
			_ = json.NewEncoder(w).Encode(transfers)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)
	return server, paths
}

// TestSoulseekPollFoldsSucceededTransfersIntoTheJob proves the desktop can see a
// job advance without a daemon: polling folds slskd's state into the record.
func TestSoulseekPollFoldsSucceededTransfersIntoTheJob(t *testing.T) {
	const remote = `peer\albums\example\01.flac`
	transfers := []map[string]any{
		{"id": "tr-1", "username": "peer", "filename": remote, "size": 1024, "state": "Completed, Succeeded"},
	}
	server, paths := swarmFake(t, transfers)
	profile := SoulseekProfile{BaseURL: server.URL, APIKey: "k", Enabled: true}
	root := t.TempDir()

	job, err := SoulseekEnqueue(context.Background(), profile, SoulseekEnqueueRequest{
		JobRoot: root, Peer: "peer",
		Files: []SoulseekFile{{Path: remote, SizeBytes: 1024}},
	})
	if err != nil {
		t.Fatalf("enqueue: %v", err)
	}

	polled, err := SoulseekPoll(context.Background(), profile, root)
	if err != nil {
		t.Fatalf("poll: %v", err)
	}
	if len(polled) != 1 || polled[0].ID != job.ID {
		t.Fatalf("polled = %+v", polled)
	}
	if polled[0].Status != "COMPLETED_PENDING_IMPORT" {
		t.Fatalf("status = %q, want COMPLETED_PENDING_IMPORT", polled[0].Status)
	}
	if polled[0].Items[0].State != "Completed, Succeeded" {
		t.Fatalf("item state = %q", polled[0].Items[0].State)
	}
	if len(*paths) < 2 {
		t.Fatalf("paths = %v, want an enqueue and a listing", *paths)
	}
}

// TestSoulseekIngestRefusesWhenTheBytesAreMissing pins the safety property: an
// import that cannot verify its files fails the job and leaves staging alone.
func TestSoulseekIngestRefusesWhenTheBytesAreMissing(t *testing.T) {
	const remote = `peer\albums\example\01.flac`
	transfers := []map[string]any{
		{"id": "tr-1", "username": "peer", "filename": remote, "size": 1024, "state": "Completed, Succeeded"},
	}
	server, _ := swarmFake(t, transfers)
	mount := t.TempDir()
	profile := SoulseekProfile{
		BaseURL:        server.URL,
		APIKey:         "k",
		Enabled:        true,
		DownloadsMount: mount,
	}
	root := t.TempDir()

	job, err := SoulseekEnqueue(context.Background(), profile, SoulseekEnqueueRequest{
		JobRoot: root, Peer: "peer",
		Files: []SoulseekFile{{Path: remote, SizeBytes: 1024}},
	})
	if err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	if _, err := SoulseekPoll(context.Background(), profile, root); err != nil {
		t.Fatalf("poll: %v", err)
	}

	ingested, err := SoulseekIngest(context.Background(), profile, root, "", false)
	if err == nil {
		t.Fatal("ingest with no bytes on disk: want an error")
	}
	if len(ingested) != 1 || ingested[0].ID != job.ID {
		t.Fatalf("ingested = %+v", ingested)
	}
	if ingested[0].Status != "IMPORT_FAILED" {
		t.Fatalf("status = %q, want IMPORT_FAILED", ingested[0].Status)
	}
	// Nothing was deleted or fabricated.
	entries, err := os.ReadDir(mount)
	if err != nil {
		t.Fatalf("read mount: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("mount grew %d entries during a failed import", len(entries))
	}
}

// TestSoulseekPollRefusesWithoutAMountOrRoot keeps the two configuration
// mistakes local, with a client error rather than a network attempt.
func TestSoulseekPollRefusesWithoutAMountOrRoot(t *testing.T) {
	profile := SoulseekProfile{BaseURL: "http://127.0.0.1:1", APIKey: "k", Enabled: true}
	if _, err := SoulseekPoll(context.Background(), profile, "relative"); !errors.Is(err, ErrSoulseekJob) {
		t.Fatalf("poll: err = %v, want ErrSoulseekJob", err)
	}
	if _, err := SoulseekIngest(context.Background(), profile, t.TempDir(), "", false); !errors.Is(err, ErrSoulseekJob) {
		t.Fatalf("ingest without a mount: err = %v, want ErrSoulseekJob", err)
	}
}

// TestValidateRemotePathRefusesEscapes proves a peer-supplied path cannot become a
// local escape when the importer turns it into one.
func TestValidateRemotePathRefusesEscapes(t *testing.T) {
	good := []string{
		`peer\albums\one\01.flac`,
		"peer/albums/one/01.flac",
		`deep\nested\folder\file.mp3`,
	}
	for _, path := range good {
		if err := validateRemotePath(path); err != nil {
			t.Errorf("%q: %v", path, err)
		}
	}
	bad := []string{
		"",
		"/etc/passwd",
		`\windows\system32`,
		`C:\Users\me\file.mp3`,
		`peer\..\..\escape.flac`,
		"peer/../escape.flac",
		`peer\.\file.flac`,
		string([]byte{'a', 0, 'b'}),
	}
	for _, path := range bad {
		if err := validateRemotePath(path); !errors.Is(err, ErrSoulseekJob) {
			t.Errorf("%q: err = %v, want ErrSoulseekJob", path, err)
		}
	}
}

// TestSoulseekJobsListsNewestFirst pins the order a reader sees: the store is an
// append-only log (oldest first), the facade reverses it, and a reload therefore
// shows the job that was just started at the top.
func TestSoulseekJobsListsNewestFirst(t *testing.T) {
	transfers := []map[string]any{
		{"id": "tr-1", "username": "peer", "filename": `p\a\1.flac`, "size": 1, "state": "Queued"},
	}
	server, _ := swarmFake(t, transfers)
	profile := SoulseekProfile{BaseURL: server.URL, APIKey: "k", Enabled: true}
	root := t.TempDir()

	first, err := SoulseekEnqueue(context.Background(), profile, SoulseekEnqueueRequest{
		JobRoot: root, Peer: "peer", Files: []SoulseekFile{{Path: `p\a\1.flac`, SizeBytes: 1}},
	})
	if err != nil {
		t.Fatalf("first enqueue: %v", err)
	}
	// The store keys records by id and orders by CreatedAt; ensure a distinct
	// timestamp so the assertion is about order, not a tie-break.
	time.Sleep(2 * time.Millisecond)
	second, err := SoulseekEnqueue(context.Background(), profile, SoulseekEnqueueRequest{
		JobRoot: root, Peer: "peer", Files: []SoulseekFile{{Path: `p\a\1.flac`, SizeBytes: 1}},
	})
	if err != nil {
		t.Fatalf("second enqueue: %v", err)
	}

	jobs, err := SoulseekJobs(root)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(jobs) != 2 {
		t.Fatalf("jobs = %d, want 2", len(jobs))
	}
	if jobs[0].ID != second.ID || jobs[1].ID != first.ID {
		t.Fatalf("order = [%s %s], want newest first [%s %s]", jobs[0].ID, jobs[1].ID, second.ID, first.ID)
	}
}
