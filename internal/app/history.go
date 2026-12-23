package app

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/sk3y04/provenance-engine/internal/history"
)

// HistoryRunDTO is one run summary in the history list.
type HistoryRunDTO struct {
	ID        string `json:"id"`
	URL       string `json:"url"`
	At        string `json:"at"`
	Site      string `json:"site,omitempty"`
	ItemCount int    `json:"itemCount,omitempty"`
	OutputDir string `json:"outputDir,omitempty"`
	Status    string `json:"status,omitempty"`
}

// HistoryListDTO is the history list response.
type HistoryListDTO struct {
	Runs []HistoryRunDTO `json:"runs"`
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	return u.Hostname()
}

func toHistoryRunDTO(run history.Run, rootDir string) HistoryRunDTO {
	dto := HistoryRunDTO{ID: run.ID}
	if len(run.URLs) > 0 {
		dto.URL = run.URLs[0]
		dto.Site = hostOf(run.URLs[0])
	} else if run.Title != "" {
		dto.URL = run.Title
		dto.Site = run.Title
	}
	if !run.StartedAt.IsZero() {
		dto.At = formatTimeUTC(run.StartedAt)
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

// ListHistory lists recorded runs, with output paths relative to the root.
func (s *Service) ListHistory() (HistoryListDTO, error) {
	runs, err := history.List()
	if err != nil {
		return HistoryListDTO{}, fmt.Errorf("list history: %w", err)
	}
	out := HistoryListDTO{Runs: []HistoryRunDTO{}}
	root := s.captureRoot
	if strings.TrimSpace(root) == "" {
		root = s.cfg.SessionConfig.OutputDir
	}
	for _, run := range runs {
		out.Runs = append(out.Runs, toHistoryRunDTO(run, root))
	}
	return out, nil
}

// DeleteHistory deletes one run by id.
func (s *Service) DeleteHistory(id string) error {
	if _, err := history.Get(id); err != nil {
		return NewError("not_found", "no such history entry")
	}
	if err := history.Delete(id); err != nil {
		return fmt.Errorf("delete history: %w", err)
	}
	return nil
}

// ClearHistory deletes all recorded runs.
func (s *Service) ClearHistory() error {
	if err := history.Clear(); err != nil {
		return fmt.Errorf("clear history: %w", err)
	}
	return nil
}
