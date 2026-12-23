package webapi

import (
	"net/http"
	"path/filepath"

	"github.com/sk3y04/provenance-engine/internal/history"
)

// historyRunDTO maps a durable history Run onto the contract's HistoryRun DTO.
// The output directory is reported relative to the configured root, never as
// an absolute server path.
type historyRunDTO struct {
	ID        string `json:"id"`
	URL       string `json:"url"`
	At        string `json:"at"`
	Site      string `json:"site,omitempty"`
	ItemCount int    `json:"itemCount,omitempty"`
	OutputDir string `json:"outputDir,omitempty"`
	Status    string `json:"status,omitempty"`
}

type historyListDTO struct {
	Runs []historyRunDTO `json:"runs"`
}

func toHistoryRunDTO(run history.Run, rootDir string) historyRunDTO {
	dto := historyRunDTO{ID: run.ID}
	if len(run.URLs) > 0 {
		dto.URL = run.URLs[0]
		dto.Site = hostOf(run.URLs[0])
	} else if run.Title != "" {
		dto.URL = run.Title
		dto.Site = run.Title
	}
	if !run.StartedAt.IsZero() {
		dto.At = run.StartedAt.UTC().Format("2006-01-02T15:04:05Z07:00")
	}
	dto.ItemCount = run.Succeeded + run.Failed + run.Skipped
	if run.Options.OutputDir != "" {
		rel := run.Options.OutputDir
		if rootDir != "" {
			if r, err := filepath.Rel(rootDir, rel); err == nil {
				rel = r
			}
		}
		dto.OutputDir = filepath.ToSlash(rel)
	}
	switch {
	case run.Error != "":
		dto.Status = "failed"
	case run.Failed > 0:
		dto.Status = "partial"
	default:
		dto.Status = "completed"
	}
	return dto
}

func (s *Server) handleListHistory(w http.ResponseWriter, _ *http.Request) {
	runs, err := history.List()
	if err != nil {
		writeError(w, &APIError{Code: CodeInternal, Message: "list history: " + err.Error(), Status: http.StatusInternalServerError})
		return
	}
	out := historyListDTO{Runs: []historyRunDTO{}}
	root := s.cfg.SessionConfig.OutputDir
	for _, run := range runs {
		out.Runs = append(out.Runs, toHistoryRunDTO(run, root))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleDeleteHistory(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	// history.Delete is idempotent; probe first so a missing entry 404s
	// instead of silently succeeding.
	if _, err := history.Get(id); err != nil {
		writeError(w, &APIError{Code: CodeNotFound, Message: "no such history entry", Status: http.StatusNotFound})
		return
	}
	if err := history.Delete(id); err != nil {
		writeError(w, &APIError{Code: CodeInternal, Message: "delete history: " + err.Error(), Status: http.StatusInternalServerError})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleClearHistory(w http.ResponseWriter, _ *http.Request) {
	if err := history.Clear(); err != nil {
		writeError(w, &APIError{Code: CodeInternal, Message: "clear history: " + err.Error(), Status: http.StatusInternalServerError})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
