package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sk3y04/provenance-engine/internal/torrentqueue"
	"github.com/sk3y04/provenance-engine/internal/transfer/bittorrent"
)

const torrentDefaultCollection = "torrent"

// TorrentFileDTO is one file inside a torrent inspection result.
type TorrentFileDTO struct {
	Path     string `json:"path"`
	Bytes    int64  `json:"bytes"`
	Selected bool   `json:"selected"`
}

// TorrentInspectDTO is the torrent inspection response.
type TorrentInspectDTO struct {
	InfoHash  string           `json:"infoHash"`
	Name      string           `json:"name"`
	SizeBytes int64            `json:"sizeBytes"`
	IsPrivate bool             `json:"isPrivate,omitempty"`
	Files     []TorrentFileDTO `json:"files"`
}

// TorrentImportTargetDTO is a queue entry import target.
type TorrentImportTargetDTO struct {
	Kind   string `json:"kind"`
	Target string `json:"target,omitempty"`
}

// TorrentEntryDTO is one durable queue entry.
type TorrentEntryDTO struct {
	ID           string                  `json:"id"`
	Name         string                  `json:"name"`
	Desired      string                  `json:"desired"`
	Phase        string                  `json:"phase"`
	ImportTarget *TorrentImportTargetDTO `json:"importTarget,omitempty"`
	AddedAt      string                  `json:"addedAt,omitempty"`
	Error        string                  `json:"error,omitempty"`
}

// TorrentQueueDTO is the queue listing response.
type TorrentQueueDTO struct {
	Entries []TorrentEntryDTO `json:"entries"`
}

// TorrentAddRequest is the add-to-queue payload.
type TorrentAddRequest struct {
	Source       string                    `json:"source"`
	Paused       bool                      `json:"paused,omitempty"`
	Selection    []string                  `json:"selection,omitempty"`
	ImportTarget *TorrentImportTargetInput `json:"importTarget,omitempty"`
}

// TorrentImportTargetInput is the import-target payload.
type TorrentImportTargetInput struct {
	Kind   string `json:"kind"`
	Target string `json:"target,omitempty"`
}

// TorrentStatusDTO is the queue/runner summary.
type TorrentStatusDTO struct {
	Runner          string `json:"runner"`
	Active          int    `json:"active"`
	Paused          int    `json:"paused"`
	Completed       int    `json:"completed"`
	BytesDownloaded int64  `json:"bytesDownloaded"`
}

func desiredFor(d torrentqueue.Desired) string {
	switch d {
	case torrentqueue.DesiredRun:
		return "active"
	case torrentqueue.DesiredCancelled:
		return "cancelled"
	default:
		return "paused"
	}
}

func phaseFor(e torrentqueue.Entry) string {
	switch e.Phase {
	case torrentqueue.PhaseQueued:
		return "queued"
	case torrentqueue.PhaseResolving:
		return "metadata"
	case torrentqueue.PhaseRunning:
		return "downloading"
	case torrentqueue.PhaseStopping, torrentqueue.PhasePaused:
		return "paused"
	case torrentqueue.PhaseCompleted:
		if e.SeedPhase == torrentqueue.SeedServing || e.SeedPhase == torrentqueue.SeedVerifying {
			return "seeding"
		}
		return "completed"
	case torrentqueue.PhaseFailed:
		return "failed"
	case torrentqueue.PhaseBlocked:
		return "queued"
	case torrentqueue.PhaseCancelled:
		return "cancelled"
	default:
		return "queued"
	}
}

func torrentName(e torrentqueue.Entry) string {
	if e.Workspace != "" {
		if base := filepath.Base(e.Workspace); base != "" && base != "." && base != string(os.PathSeparator) {
			return base
		}
	}
	if e.InfoHash != "" {
		h := e.InfoHash
		if len(h) > 12 {
			h = h[:12]
		}
		return "torrent-" + h
	}
	if e.Source.Magnet != "" {
		return "magnet"
	}
	return "torrent"
}

func toTorrentEntryDTO(e torrentqueue.Entry) TorrentEntryDTO {
	dto := TorrentEntryDTO{
		ID:      e.ID,
		Name:    torrentName(e),
		Desired: desiredFor(e.Desired),
		Phase:   phaseFor(e),
		AddedAt: formatTimeUTC(e.CreatedAt),
		Error:   e.LastError,
	}
	if e.Import != nil && e.Import.Target.VaultRoot != "" {
		dto.ImportTarget = &TorrentImportTargetDTO{Kind: "vault", Target: e.Import.Target.Collection}
	} else {
		dto.ImportTarget = &TorrentImportTargetDTO{Kind: "none"}
	}
	return dto
}

// InspectTorrent inspects a local .torrent path or magnet URI.
func (s *Service) InspectTorrent(ctx context.Context, source string) (TorrentInspectDTO, error) {
	source = strings.TrimSpace(source)
	if source == "" {
		return TorrentInspectDTO{}, NewError("validation", "a magnet URI or .torrent upload is required")
	}
	mode, err := bittorrent.ParseDiscovery("public")
	if err != nil {
		return TorrentInspectDTO{}, fmt.Errorf("discovery: %w", err)
	}
	info, err := bittorrent.Inspect(ctx, source, bittorrent.InspectConfig{
		Discovery:       mode,
		MetadataTimeout: 30 * time.Second,
	})
	if err != nil {
		return TorrentInspectDTO{}, NewError("validation", "inspect: "+err.Error())
	}
	dto := TorrentInspectDTO{
		InfoHash:  info.InfoHash,
		Name:      info.Name,
		SizeBytes: info.TotalLength,
		IsPrivate: info.Private,
		Files:     []TorrentFileDTO{},
	}
	for _, f := range info.Files {
		dto.Files = append(dto.Files, TorrentFileDTO{Path: f.Path, Bytes: f.Length, Selected: true})
	}
	return dto, nil
}

func noTorrentStore() error {
	return NewError("internal", "torrent queue store unavailable")
}

// ListTorrentQueue lists durable queue entries.
func (s *Service) ListTorrentQueue() (TorrentQueueDTO, error) {
	store := s.torrentStore
	if store == nil {
		return TorrentQueueDTO{}, noTorrentStore()
	}
	entries, err := store.List()
	if err != nil {
		return TorrentQueueDTO{}, fmt.Errorf("list queue: %w", err)
	}
	out := TorrentQueueDTO{Entries: []TorrentEntryDTO{}}
	for _, e := range entries {
		out.Entries = append(out.Entries, toTorrentEntryDTO(e))
	}
	return out, nil
}

// AddTorrent admits one source into the durable queue. duplicate reports a
// conflicting existing entry so the transport can answer 409.
func (s *Service) AddTorrent(ctx context.Context, req TorrentAddRequest) (TorrentEntryDTO, bool, error) {
	_ = ctx
	store := s.torrentStore
	if store == nil {
		return TorrentEntryDTO{}, false, noTorrentStore()
	}
	source := strings.TrimSpace(req.Source)
	if source == "" {
		return TorrentEntryDTO{}, false, NewError("validation", "source is required")
	}
	if !strings.HasPrefix(strings.ToLower(source), "magnet:") {
		if path, _, ok := s.ResolveFilePath(source); ok {
			source = path
		}
	}
	selection := normalizeSelection(req.Selection)
	if len(selection) == 0 {
		return TorrentEntryDTO{}, false, NewError("validation", "selection is required (inspect the source for exact paths)")
	}
	mode, err := bittorrent.ParseDiscovery("public")
	if err != nil {
		return TorrentEntryDTO{}, false, fmt.Errorf("discovery: %w", err)
	}
	var target *torrentqueue.ImportTarget
	if req.ImportTarget != nil {
		target, err = s.importTargetFromInput(req.ImportTarget.Kind, req.ImportTarget.Target)
		if err != nil {
			return TorrentEntryDTO{}, false, err
		}
	}
	admitted, err := torrentqueue.Admit(store, source, mode, nil, selection, target)
	if err != nil {
		return TorrentEntryDTO{}, false, NewError("validation", "add: "+err.Error())
	}
	entry := admitted.Entry
	if !req.Paused {
		entry, err = store.Start(entry.ID)
		if err != nil {
			return TorrentEntryDTO{}, false, NewError("validation", "start: "+err.Error())
		}
	}
	return toTorrentEntryDTO(entry), admitted.Duplicate, nil
}

func (s *Service) importTargetFromInput(kind, target string) (*torrentqueue.ImportTarget, error) {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "none", "":
		return nil, nil
	case "vault":
		coll := torrentDefaultCollection
		if strings.TrimSpace(target) != "" {
			coll = strings.TrimSpace(target)
		}
		return &torrentqueue.ImportTarget{VaultRoot: s.vaultRoot, Collection: coll}, nil
	case "directory":
		return nil, NewError("validation", "directory import targets are not supported yet")
	default:
		return nil, NewError("validation", "kind must be none, vault or directory")
	}
}

func (s *Service) torrentAction(id string, action func(store *torrentqueue.Store, id string) (torrentqueue.Entry, error)) (TorrentEntryDTO, error) {
	store := s.torrentStore
	if store == nil {
		return TorrentEntryDTO{}, noTorrentStore()
	}
	entry, err := action(store, id)
	if err != nil {
		if errors.Is(err, torrentqueue.ErrEntryNotFound) {
			return TorrentEntryDTO{}, NewError("not_found", "no such queue entry")
		}
		return TorrentEntryDTO{}, NewError("validation", err.Error())
	}
	return toTorrentEntryDTO(entry), nil
}

// StartTorrent marks a queue entry runnable.
func (s *Service) StartTorrent(id string) (TorrentEntryDTO, error) {
	return s.torrentAction(id, func(store *torrentqueue.Store, id string) (torrentqueue.Entry, error) { return store.Start(id) })
}

// PauseTorrent pauses a queue entry.
func (s *Service) PauseTorrent(id string) (TorrentEntryDTO, error) {
	return s.torrentAction(id, func(store *torrentqueue.Store, id string) (torrentqueue.Entry, error) { return store.Pause(id) })
}

// RetryTorrent retries a queue entry.
func (s *Service) RetryTorrent(id string) (TorrentEntryDTO, error) {
	return s.torrentAction(id, func(store *torrentqueue.Store, id string) (torrentqueue.Entry, error) { return store.Retry(id) })
}

// CancelTorrent cancels a queue entry.
func (s *Service) CancelTorrent(id string) (TorrentEntryDTO, error) {
	return s.torrentAction(id, func(store *torrentqueue.Store, id string) (torrentqueue.Entry, error) { return store.Cancel(id) })
}

// SetTorrentImportTarget updates a queue entry's import target.
func (s *Service) SetTorrentImportTarget(id string, in TorrentImportTargetInput) (TorrentEntryDTO, error) {
	store := s.torrentStore
	if store == nil {
		return TorrentEntryDTO{}, noTorrentStore()
	}
	target, err := s.importTargetFromInput(in.Kind, in.Target)
	if err != nil {
		return TorrentEntryDTO{}, err
	}
	var tq torrentqueue.ImportTarget
	if target != nil {
		tq = *target
	}
	entry, err := store.SetImportTarget(id, tq)
	if err != nil {
		if errors.Is(err, torrentqueue.ErrEntryNotFound) {
			return TorrentEntryDTO{}, NewError("not_found", "no such queue entry")
		}
		return TorrentEntryDTO{}, NewError("validation", err.Error())
	}
	return toTorrentEntryDTO(entry), nil
}

// TorrentStatus summarizes the queue and runner ownership.
func (s *Service) TorrentStatus() (TorrentStatusDTO, error) {
	store := s.torrentStore
	if store == nil {
		return TorrentStatusDTO{}, noTorrentStore()
	}
	out := TorrentStatusDTO{Runner: "none"}
	entries, err := store.List()
	if err != nil {
		return TorrentStatusDTO{}, fmt.Errorf("status: %w", err)
	}
	held := torrentqueue.RunnerHeld(store.Root())
	switch {
	case s.torrentRunnerOwned && held:
		out.Runner = "owned"
	case held:
		out.Runner = "external"
	default:
		out.Runner = "none"
	}
	for _, e := range entries {
		switch e.Desired {
		case torrentqueue.DesiredRun:
			if e.Phase != torrentqueue.PhaseCompleted && e.Phase != torrentqueue.PhaseCancelled {
				out.Active++
			}
		case torrentqueue.DesiredPaused:
			out.Paused++
		}
		if e.Phase == torrentqueue.PhaseCompleted {
			out.Completed++
		}
	}
	return out, nil
}

// RunTorrentRunner drives the queue loop until ctx is cancelled, or returns
// immediately when another runner already holds the queue lock.
func (s *Service) RunTorrentRunner(ctx context.Context) {
	store := s.torrentStore
	if store == nil {
		return
	}
	if torrentqueue.RunnerHeld(store.Root()) {
		s.logger.Info("torrent runner held externally; serve is view-only for the queue")
		return
	}
	runner := torrentqueue.NewRunner(store, torrentqueue.Adapter{}, torrentqueue.Options{
		MaxActive: 1,
		Watch:     true,
		Log:       io.Discard,
	})
	s.torrentRunnerOwned = true
	defer func() { s.torrentRunnerOwned = false }()
	if _, err := runner.Run(ctx); err != nil && ctx.Err() == nil {
		s.logger.Warn("torrent runner stopped", "err", err)
	}
}

func normalizeSelection(raw []string) []string {
	var out []string
	for _, v := range raw {
		for _, part := range strings.Split(v, ",") {
			if p := strings.TrimSpace(part); p != "" {
				out = append(out, p)
			}
		}
	}
	return out
}
