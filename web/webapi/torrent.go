package webapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sk3y04/provenance-engine/internal/torrentqueue"
	"github.com/sk3y04/provenance-engine/internal/transfer/bittorrent"
)

// Torrent queue (M4). The queue store lives under the download root, so torrent
// payloads land in the same tree the file browser serves. serve owns the queue
// run loop when no external runner holds the runner lock; otherwise the API is
// view-only and reports runner=external.
//
// Two contract mappings are deliberate:
//   - Entry carries no resolved torrent name (the identity hash and workspace do
//     the work), so the DTO name derives from the workspace base or the infohash.
//   - desired (store intent) and phase (last observation) are separate fields per
//     the contract; the internal Desired/Phase enums are mapped onto the contract
//     vocabulary below.

const torrentDefaultCollection = "torrent"

type torrentFileDTO struct {
	Path     string `json:"path"`
	Bytes    int64  `json:"bytes"`
	Selected bool   `json:"selected"`
}

type torrentInspectDTO struct {
	InfoHash  string           `json:"infoHash"`
	Name      string           `json:"name"`
	SizeBytes int64            `json:"sizeBytes"`
	IsPrivate bool             `json:"isPrivate,omitempty"`
	Files     []torrentFileDTO `json:"files"`
}

type torrentImportTargetDTO struct {
	Kind   string `json:"kind"`
	Target string `json:"target,omitempty"`
}

type torrentEntryDTO struct {
	ID           string                  `json:"id"`
	Name         string                  `json:"name"`
	Desired      string                  `json:"desired"`
	Phase        string                  `json:"phase"`
	ImportTarget *torrentImportTargetDTO `json:"importTarget,omitempty"`
	AddedAt      string                  `json:"addedAt,omitempty"`
	Error        string                  `json:"error,omitempty"`
}

type torrentQueueDTO struct {
	Entries []torrentEntryDTO `json:"entries"`
}

type torrentAddRequest struct {
	Source       string                    `json:"source"`
	Paused       bool                      `json:"paused,omitempty"`
	Selection    []string                  `json:"selection,omitempty"`
	ImportTarget *torrentImportTargetInput `json:"importTarget,omitempty"`
}

type torrentImportTargetInput struct {
	Kind   string `json:"kind"`
	Target string `json:"target,omitempty"`
}

type torrentStatusDTO struct {
	Runner          string `json:"runner"`
	Active          int    `json:"active"`
	Paused          int    `json:"paused"`
	Completed       int    `json:"completed"`
	BytesDownloaded int64  `json:"bytesDownloaded"`
}

// desiredFor maps the store's user intent onto the contract vocabulary.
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

// phaseFor maps the runner's last observation onto the contract vocabulary.
// Seeding is a seeding phase on a completed entry; blocked reads as queued
// (waiting, retryable); stopping reads as paused (the intent that caused it).
func phaseFor(e torrentqueue.Entry) string {
	switch e.Phase {
	case torrentqueue.PhaseQueued:
		return "queued"
	case torrentqueue.PhaseResolving:
		return "metadata"
	case torrentqueue.PhaseRunning:
		return "downloading"
	case torrentqueue.PhaseStopping:
		return "paused"
	case torrentqueue.PhasePaused:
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

// torrentName derives a display name: the workspace base (the sanitized torrent
// name) once resolved, else the infohash, else a placeholder.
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

func toTorrentEntryDTO(e torrentqueue.Entry) torrentEntryDTO {
	dto := torrentEntryDTO{
		ID:      e.ID,
		Name:    torrentName(e),
		Desired: desiredFor(e.Desired),
		Phase:   phaseFor(e),
		AddedAt: formatTimeUTC(e.CreatedAt),
		Error:   e.LastError,
	}
	if e.Import != nil && e.Import.Target.VaultRoot != "" {
		kind := "vault"
		target := e.Import.Target.Collection
		dto.ImportTarget = &torrentImportTargetDTO{Kind: kind, Target: target}
	} else {
		dto.ImportTarget = &torrentImportTargetDTO{Kind: "none"}
	}
	return dto
}

// handleInspectTorrent inspects a multipart .torrent upload or a JSON magnet.
// Read-only: it never takes the runner lock.
func (s *Server) handleInspectTorrent(w http.ResponseWriter, r *http.Request) {
	source := strings.TrimSpace(r.URL.Query().Get("source"))
	if ct := r.Header.Get("Content-Type"); strings.HasPrefix(ct, "multipart/form-data") {
		// G120: the multipart body is bounded at 8 MiB, matching the contract's
		// upload cap; anything larger fails closed with 413.
		//nolint:gosec // G120: upload size is bounded by the contract cap.
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			writeError(w, &APIError{Code: CodePayloadTooLarge, Message: "torrent upload too large", Status: http.StatusRequestEntityTooLarge})
			return
		}
		fh, _, err := r.FormFile("torrent")
		if err != nil {
			writeError(w, &APIError{Code: CodeValidation, Message: "a .torrent file field is required", Status: http.StatusBadRequest})
			return
		}
		defer func() { _ = fh.Close() }()
		tmp, err := os.CreateTemp("", "provenance-inspect-*.torrent")
		if err != nil {
			writeError(w, internalErr("create temp: "+err.Error()))
			return
		}
		defer func() { _ = os.Remove(tmp.Name()) }()
		if _, err := io.Copy(tmp, fh); err != nil {
			writeError(w, internalErr("read torrent: "+err.Error()))
			return
		}
		_ = tmp.Close()
		source = tmp.Name()
	} else if source == "" {
		req, err := decodeJSON[struct {
			Magnet string `json:"magnet"`
		}](r, defaultBodyLimit)
		if err != nil {
			writeError(w, err)
			return
		}
		source = strings.TrimSpace(req.Magnet)
	}
	if source == "" {
		writeError(w, &APIError{Code: CodeValidation, Message: "a magnet URI or .torrent upload is required", Status: http.StatusBadRequest})
		return
	}
	mode, err := bittorrent.ParseDiscovery("public")
	if err != nil {
		writeError(w, internalErr("discovery: "+err.Error()))
		return
	}
	info, err := bittorrent.Inspect(r.Context(), source, bittorrent.InspectConfig{
		Discovery:       mode,
		MetadataTimeout: 30 * time.Second,
	})
	if err != nil {
		writeError(w, &APIError{Code: CodeValidation, Message: "inspect: " + err.Error(), Status: http.StatusBadRequest})
		return
	}
	dto := torrentInspectDTO{
		InfoHash:  info.InfoHash,
		Name:      info.Name,
		SizeBytes: info.TotalLength,
		IsPrivate: info.Private,
		Files:     []torrentFileDTO{},
	}
	for _, f := range info.Files {
		dto.Files = append(dto.Files, torrentFileDTO{Path: f.Path, Bytes: f.Length, Selected: true})
	}
	writeJSON(w, http.StatusOK, dto)
}

func (s *Server) handleListTorrentQueue(w http.ResponseWriter, _ *http.Request) {
	store := s.torrentStore
	if store == nil {
		writeError(w, noTorrentStore)
		return
	}
	entries, err := store.List()
	if err != nil {
		writeError(w, internalErr("list queue: "+err.Error()))
		return
	}
	out := torrentQueueDTO{Entries: []torrentEntryDTO{}}
	for _, e := range entries {
		out.Entries = append(out.Entries, toTorrentEntryDTO(e))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleAddTorrent(w http.ResponseWriter, r *http.Request) {
	store := s.torrentStore
	if store == nil {
		writeError(w, noTorrentStore)
		return
	}
	req, err := decodeJSON[torrentAddRequest](r, defaultBodyLimit)
	if err != nil {
		writeError(w, err)
		return
	}
	source := strings.TrimSpace(req.Source)
	if source == "" {
		writeError(w, &APIError{Code: CodeValidation, Message: "source is required", Status: http.StatusBadRequest})
		return
	}
	// An uploaded .torrent arrives as an opaque file id; resolve it to a path.
	if !strings.HasPrefix(strings.ToLower(source), "magnet:") {
		if path, _, ok := s.resolveFilePath(source); ok {
			source = path
		}
	}
	selection := normalizeSelection(req.Selection)
	if len(selection) == 0 {
		writeError(w, &APIError{Code: CodeValidation, Message: "selection is required (inspect the source for exact paths)", Status: http.StatusBadRequest})
		return
	}
	mode, err := bittorrent.ParseDiscovery("public")
	if err != nil {
		writeError(w, internalErr("discovery: "+err.Error()))
		return
	}
	var target *torrentqueue.ImportTarget
	if req.ImportTarget != nil {
		target, err = s.importTargetFromInput(req.ImportTarget.Kind, req.ImportTarget.Target)
		if err != nil {
			writeError(w, err)
			return
		}
	}
	admitted, err := torrentqueue.Admit(store, source, mode, nil, selection, target)
	if err != nil {
		writeError(w, &APIError{Code: CodeValidation, Message: "add: " + err.Error(), Status: http.StatusBadRequest})
		return
	}
	entry := admitted.Entry
	// paused:false means "the runner picks it up"; Admit always records the
	// entry paused, so start it unless the caller asked to keep it paused.
	if !req.Paused {
		entry, err = store.Start(entry.ID)
		if err != nil {
			writeError(w, &APIError{Code: CodeValidation, Message: "start: " + err.Error(), Status: http.StatusBadRequest})
			return
		}
	}
	status := http.StatusCreated
	if admitted.Duplicate {
		status = http.StatusConflict
	}
	writeJSON(w, status, toTorrentEntryDTO(entry))
}

// importTargetFromInput maps a contract import target onto the store's vault
// handoff. Only the vault kind is representable in the durable record; a
// directory kind is refused until the store carries one.
func (s *Server) importTargetFromInput(kind, target string) (*torrentqueue.ImportTarget, error) {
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
		return nil, &APIError{Code: CodeValidation, Message: "directory import targets are not supported yet", Status: http.StatusBadRequest}
	default:
		return nil, &APIError{Code: CodeValidation, Message: "kind must be none, vault or directory", Status: http.StatusBadRequest}
	}
}

func (s *Server) torrentAction(w http.ResponseWriter, r *http.Request, action func(id string) (torrentqueue.Entry, error)) {
	store := s.torrentStore
	if store == nil {
		writeError(w, noTorrentStore)
		return
	}
	id := r.PathValue("id")
	entry, err := action(id)
	if err != nil {
		if errors.Is(err, torrentqueue.ErrEntryNotFound) {
			writeError(w, &APIError{Code: CodeNotFound, Message: "no such queue entry", Status: http.StatusNotFound})
			return
		}
		writeError(w, &APIError{Code: CodeValidation, Message: err.Error(), Status: http.StatusBadRequest})
		return
	}
	writeJSON(w, http.StatusOK, toTorrentEntryDTO(entry))
}

func (s *Server) handleStartTorrent(w http.ResponseWriter, r *http.Request) {
	s.torrentAction(w, r, func(id string) (torrentqueue.Entry, error) { return s.torrentStore.Start(id) })
}
func (s *Server) handlePauseTorrent(w http.ResponseWriter, r *http.Request) {
	s.torrentAction(w, r, func(id string) (torrentqueue.Entry, error) { return s.torrentStore.Pause(id) })
}
func (s *Server) handleRetryTorrent(w http.ResponseWriter, r *http.Request) {
	s.torrentAction(w, r, func(id string) (torrentqueue.Entry, error) { return s.torrentStore.Retry(id) })
}
func (s *Server) handleCancelTorrent(w http.ResponseWriter, r *http.Request) {
	s.torrentAction(w, r, func(id string) (torrentqueue.Entry, error) { return s.torrentStore.Cancel(id) })
}

func (s *Server) handleSetTorrentImportTarget(w http.ResponseWriter, r *http.Request) {
	store := s.torrentStore
	if store == nil {
		writeError(w, noTorrentStore)
		return
	}
	in, err := decodeJSON[torrentImportTargetInput](r, defaultBodyLimit)
	if err != nil {
		writeError(w, err)
		return
	}
	target, err := s.importTargetFromInput(in.Kind, in.Target)
	if err != nil {
		writeError(w, err)
		return
	}
	id := r.PathValue("id")
	var tq torrentqueue.ImportTarget
	if target != nil {
		tq = *target
	}
	entry, err := store.SetImportTarget(id, tq)
	if err != nil {
		if errors.Is(err, torrentqueue.ErrEntryNotFound) {
			writeError(w, &APIError{Code: CodeNotFound, Message: "no such queue entry", Status: http.StatusNotFound})
			return
		}
		writeError(w, &APIError{Code: CodeValidation, Message: err.Error(), Status: http.StatusBadRequest})
		return
	}
	writeJSON(w, http.StatusOK, toTorrentEntryDTO(entry))
}

func (s *Server) handleTorrentStatus(w http.ResponseWriter, _ *http.Request) {
	store := s.torrentStore
	if store == nil {
		writeError(w, noTorrentStore)
		return
	}
	out := torrentStatusDTO{Runner: "none"}
	entries, err := store.List()
	if err != nil {
		writeError(w, internalErr("status: "+err.Error()))
		return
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
	writeJSON(w, http.StatusOK, out)
}

// startTorrentRunner owns the queue run loop when no external runner holds the
// lock. It runs in watch mode so entries added later are picked up without a
// restart. Returns whether this server owns the runner.
func (s *Server) startTorrentRunner(ctx context.Context) <-chan struct{} {
	done := make(chan struct{})
	store := s.torrentStore
	if store == nil {
		close(done)
		return done
	}
	if torrentqueue.RunnerHeld(store.Root()) {
		s.cfg.Logger.Info("torrent runner held externally; serve is view-only for the queue")
		close(done)
		return done
	}
	runner := torrentqueue.NewRunner(store, torrentqueue.Adapter{}, torrentqueue.Options{
		MaxActive: 1,
		Watch:     true,
		Log:       io.Discard,
	})
	go func() {
		defer close(done)
		if _, err := runner.Run(ctx); err != nil && ctx.Err() == nil {
			s.cfg.Logger.Warn("torrent runner stopped", "err", err)
		}
	}()
	s.torrentRunnerOwned = true
	return done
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

func internalErr(msg string) *APIError {
	return &APIError{Code: CodeInternal, Message: msg, Status: http.StatusInternalServerError}
}

var noTorrentStore = &APIError{Code: CodeInternal, Message: "torrent queue store unavailable", Status: http.StatusServiceUnavailable}
