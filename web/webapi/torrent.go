package webapi

import (
	"context"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/sk3y04/provenance-engine/internal/app"
)

// Torrent queue domain logic lives in internal/app; this file adapts HTTP
// requests (including multipart .torrent uploads) and maps DTO aliases.

type torrentInspectDTO = app.TorrentInspectDTO
type torrentEntryDTO = app.TorrentEntryDTO
type torrentQueueDTO = app.TorrentQueueDTO
type torrentAddRequest = app.TorrentAddRequest
type torrentImportTargetInput = app.TorrentImportTargetInput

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
			writeError(w, app.NewError(CodeInternal, "create temp: "+err.Error()))
			return
		}
		defer func() { _ = os.Remove(tmp.Name()) }()
		if _, err := io.Copy(tmp, fh); err != nil {
			writeError(w, app.NewError(CodeInternal, "read torrent: "+err.Error()))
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
	out, err := s.app.InspectTorrent(r.Context(), source)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleListTorrentQueue(w http.ResponseWriter, _ *http.Request) {
	out, err := s.app.ListTorrentQueue()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleAddTorrent(w http.ResponseWriter, r *http.Request) {
	req, err := decodeJSON[torrentAddRequest](r, defaultBodyLimit)
	if err != nil {
		writeError(w, err)
		return
	}
	out, duplicate, err := s.app.AddTorrent(r.Context(), *req)
	if err != nil {
		writeError(w, err)
		return
	}
	status := http.StatusCreated
	if duplicate {
		status = http.StatusConflict
	}
	writeJSON(w, status, out)
}

func (s *Server) handleStartTorrent(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.StartTorrent(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handlePauseTorrent(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.PauseTorrent(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleRetryTorrent(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.RetryTorrent(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCancelTorrent(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.CancelTorrent(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleSetTorrentImportTarget(w http.ResponseWriter, r *http.Request) {
	in, err := decodeJSON[torrentImportTargetInput](r, defaultBodyLimit)
	if err != nil {
		writeError(w, err)
		return
	}
	out, err := s.app.SetTorrentImportTarget(r.PathValue("id"), *in)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleTorrentStatus(w http.ResponseWriter, _ *http.Request) {
	out, err := s.app.TorrentStatus()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// startTorrentRunner lets the application service own the queue run loop while
// the server tracks the task for graceful shutdown.
func (s *Server) startTorrentRunner(ctx context.Context) <-chan struct{} {
	done := make(chan struct{})
	if s.app.TorrentStore() == nil {
		close(done)
		return done
	}
	s.goTask(func() {
		defer close(done)
		s.app.RunTorrentRunner(ctx)
	})
	return done
}
