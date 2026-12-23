package webapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"time"

	"github.com/sk3y04/provenance-engine/engine"
	"github.com/sk3y04/provenance-engine/internal/app"
	"github.com/sk3y04/provenance-engine/internal/archive"
	"github.com/sk3y04/provenance-engine/internal/config"
	"github.com/sk3y04/provenance-engine/internal/event"
)

// Collection sync, watch run, archive-url and archive-import are long-running
// library operations, not download jobs. They run in goroutines and stream
// progress onto the SSE hub under a synthetic task id; the route answers 202
// with a JobRef and the UI follows the stream to its terminal summary.

// taskEmitter bridges the engine-internal event.Sink onto the SSE hub. The
// contract's JobEvent.kind enum has no "info" kind, so those events are
// dropped rather than sent with an unrepresentable kind.
type taskEmitter struct {
	hub *Hub
	id  string
}

func (t taskEmitter) Emit(_ context.Context, e event.Event) {
	if e.Kind == event.KindInfo {
		return
	}
	_ = t.hub.PublishEngine(t.id, engineEventFromInternal(e), false)
}

func engineEventFromInternal(e event.Event) engine.Event {
	out := engine.Event{
		Kind:    engine.EventKind(e.Kind),
		Stage:   engine.Stage(e.Stage),
		URL:     e.URL,
		ItemRef: e.ItemRef,
		Written: e.Written,
		Total:   e.Total,
		Attempt: e.Attempt,
		Reason:  e.Reason,
		Detail:  e.Detail,
		Err:     e.Err,
		At:      e.At,
	}
	if e.Summary != nil {
		out.Summary = &engine.Counts{
			Discovered: e.Summary.Discovered,
			Succeeded:  e.Summary.Succeeded,
			Failed:     e.Summary.Failed,
			Skipped:    e.Summary.Skipped,
		}
	}
	return out
}

func newLibraryTaskID(kind string) string {
	buf := make([]byte, 6)
	_, _ = rand.Read(buf)
	return "lib-" + kind + "-" + time.Now().UTC().Format("20060102-150405") + "-" + hex.EncodeToString(buf)
}

func (s *Server) startLibraryTask(kind string, fn func(ctx context.Context, emit taskEmitter) (*summaryDTO, error)) string {
	id := newLibraryTaskID(kind)
	emit := taskEmitter{hub: s.hub, id: id}
	ctx, cancel := context.WithCancel(s.lifecycleCtx)
	s.goTask(func() {
		defer cancel()
		summary, err := fn(ctx, emit)
		payload := map[string]any{"kind": "summary", "state": "completed"}
		if err != nil {
			apiErr := newAPIError(err)
			payload["state"] = "failed"
			payload["error"] = map[string]any{"code": apiErr.Code, "message": apiErr.Message}
			s.cfg.Logger.Warn("library task failed", "task", id, "kind", kind, "err", err)
		}
		if summary != nil {
			payload["summary"] = summary
		}
		_ = s.hub.Publish(id, "summary", payload, true)
	})
	return id
}

// libraryConfig preserves the helper used by tests; domain config lives in app.
func (s *Server) libraryConfig() config.Config { return s.app.LibraryConfig() }

// ingestRuns delegates vault ingest to the application service.
func (s *Server) ingestRuns(ctx context.Context, outputDir string, runs []string, src archive.Source) error {
	return s.app.IngestRuns(ctx, outputDir, runs, src)
}

// Type aliases keep the transport DTO vocabulary aligned with internal/app
// while existing in-package tests decode the same shapes.
type collectionDTO = app.CollectionDTO
type collectionListDTO = app.CollectionListDTO
type collectionInput = app.CollectionInput
type watchDTO = app.WatchDTO
type watchListDTO = app.WatchListDTO
type watchInput = app.WatchInput
type archiveURLInput = app.ArchiveURLInput
type archiveImportInput = app.ArchiveImportInput
type vaultOverviewDTO = app.VaultOverviewDTO
type vaultSearchDTO = app.VaultSearchDTO
type vaultCollectionsDTO = app.VaultCollectionsDTO
type captureManifestDTO = app.CaptureManifestDTO
type vaultVerifyDTO = app.VaultVerifyDTO
type vaultBackupDTO = app.VaultBackupDTO
type vaultBackupListDTO = app.VaultBackupListDTO

func (s *Server) handleListCollections(w http.ResponseWriter, _ *http.Request) {
	out, err := s.app.ListCollections()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleAddCollection(w http.ResponseWriter, r *http.Request) {
	req, err := decodeJSON[collectionInput](r, defaultBodyLimit)
	if err != nil {
		writeError(w, err)
		return
	}
	out, err := s.app.AddCollection(*req)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func (s *Server) handleDeleteCollection(w http.ResponseWriter, r *http.Request) {
	if err := s.app.DeleteCollection(r.PathValue("name")); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleSyncCollection(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := s.app.EnsureCollection(name); err != nil {
		writeError(w, err)
		return
	}
	taskID := s.startLibraryTask("sync", func(ctx context.Context, emit taskEmitter) (*summaryDTO, error) {
		res, err := s.app.SyncCollection(ctx, name, emit)
		if res == nil {
			return nil, err
		}
		summary := &summaryDTO{
			Total:   int64(res.Total),
			Done:    int64(res.New),
			Failed:  int64(res.Failed),
			Skipped: int64(res.Skipped),
		}
		return summary, err
	})
	writeJSON(w, http.StatusAccepted, jobRefDTO{JobID: taskID, Status: JobRunning})
}

func (s *Server) handleListWatches(w http.ResponseWriter, _ *http.Request) {
	out, err := s.app.ListWatches()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleAddWatch(w http.ResponseWriter, r *http.Request) {
	req, err := decodeJSON[watchInput](r, defaultBodyLimit)
	if err != nil {
		writeError(w, err)
		return
	}
	out, err := s.app.AddWatch(*req)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func (s *Server) handleDeleteWatch(w http.ResponseWriter, r *http.Request) {
	if err := s.app.DeleteWatch(r.PathValue("name")); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRunWatch(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := s.app.EnsureWatch(name); err != nil {
		writeError(w, err)
		return
	}
	taskID := s.startLibraryTask("watchrun", func(ctx context.Context, emit taskEmitter) (*summaryDTO, error) {
		done, failed, err := s.app.RunWatch(ctx, name, emit)
		summary := &summaryDTO{Total: int64(done + failed), Done: int64(done), Failed: int64(failed)}
		return summary, err
	})
	writeJSON(w, http.StatusAccepted, jobRefDTO{JobID: taskID, Status: JobRunning})
}

func (s *Server) handleArchiveURL(w http.ResponseWriter, r *http.Request) {
	req, err := decodeJSON[archiveURLInput](r, defaultBodyLimit)
	if err != nil {
		writeError(w, err)
		return
	}
	validated, err := s.app.ValidateArchiveURL(*req)
	if err != nil {
		writeError(w, err)
		return
	}
	taskID := s.startLibraryTask("archiveurl", func(ctx context.Context, emit taskEmitter) (*summaryDTO, error) {
		n, err := s.app.RunArchiveURL(ctx, validated, emit)
		if err != nil {
			return nil, err
		}
		return &summaryDTO{Total: int64(n), Done: int64(n)}, nil
	})
	writeJSON(w, http.StatusAccepted, jobRefDTO{JobID: taskID, Status: JobRunning})
}

func (s *Server) handleArchiveImport(w http.ResponseWriter, r *http.Request) {
	req, err := decodeJSON[archiveImportInput](r, defaultBodyLimit)
	if err != nil {
		writeError(w, err)
		return
	}
	plan, err := s.app.ValidateArchiveImport(*req)
	if err != nil {
		writeError(w, err)
		return
	}
	taskID := s.startLibraryTask("import", func(ctx context.Context, emit taskEmitter) (*summaryDTO, error) {
		n, err := s.app.RunArchiveImport(ctx, plan, emit)
		if err != nil {
			return nil, err
		}
		return &summaryDTO{Total: int64(n), Done: int64(n)}, nil
	})
	writeJSON(w, http.StatusAccepted, jobRefDTO{JobID: taskID, Status: JobRunning})
}

func (s *Server) handleBrowseVault(w http.ResponseWriter, r *http.Request) {
	limit, err := vaultLimitParam(r)
	if err != nil {
		writeError(w, err)
		return
	}
	out, err := s.app.BrowseVault(limit)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleSearchVault(w http.ResponseWriter, r *http.Request) {
	limit, err := vaultLimitParam(r)
	if err != nil {
		writeError(w, err)
		return
	}
	out, err := s.app.SearchVault(r.Context(), r.URL.Query().Get("q"), limit)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleListVaultCollections(w http.ResponseWriter, _ *http.Request) {
	out, err := s.app.ListVaultCollections()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleGetCaptureManifest(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.GetCaptureManifest(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleVerifyVault(w http.ResponseWriter, _ *http.Request) {
	out, err := s.app.VerifyVault()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleBackupVault(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.BackupVault(r.Context())
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, out)
}

func (s *Server) handleListVaultBackups(w http.ResponseWriter, _ *http.Request) {
	out, err := s.app.ListVaultBackups()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// vaultLimitParam parses the shared limit query param (default 50, max 500).
func vaultLimitParam(r *http.Request) (int, error) {
	raw := r.URL.Query().Get("limit")
	if raw == "" {
		return 50, nil
	}
	limit := 0
	if _, err := fmt.Sscanf(raw, "%d", &limit); err != nil {
		return 0, &APIError{Code: CodeValidation, Message: "limit must be an integer", Status: http.StatusBadRequest}
	}
	if limit <= 0 {
		return 50, nil
	}
	if limit > 500 {
		return 0, &APIError{Code: CodeValidation, Message: "limit exceeds maximum of 500", Status: http.StatusBadRequest}
	}
	return limit, nil
}
