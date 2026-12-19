package webapi

import (
	"net/http"

	"github.com/sk3y04/provenance-engine/engine"
	"github.com/sk3y04/provenance-engine/internal/config"
	"github.com/sk3y04/provenance-engine/internal/session"
)

// sessionDTO maps the durable session store onto the contract's Session DTO.
// The store's spelling (succeeded) is preserved here per the contract: the
// Job DTO is where succeeded maps to completed.
type sessionDTO struct {
	Name      string         `json:"name"`
	CreatedAt string         `json:"createdAt,omitempty"`
	UpdatedAt string         `json:"updatedAt,omitempty"`
	Entries   []sessionEntry `json:"entries"`
}

type sessionEntry struct {
	URL       string `json:"url"`
	Status    string `json:"status"`
	Attempts  int    `json:"attempts,omitempty"`
	LastError string `json:"lastError,omitempty"`
}

func toSessionDTO(s *session.Session) sessionDTO {
	dto := sessionDTO{Name: s.Name}
	if !s.CreatedAt.IsZero() {
		dto.CreatedAt = s.CreatedAt.UTC().Format("2006-01-02T15:04:05Z07:00")
	}
	if !s.UpdatedAt.IsZero() {
		dto.UpdatedAt = s.UpdatedAt.UTC().Format("2006-01-02T15:04:05Z07:00")
	}
	entries := s.EntriesByStatus(
		session.StatusPending, session.StatusRunning, session.StatusSucceeded,
		session.StatusFailed, session.StatusSkipped,
	)
	dto.Entries = make([]sessionEntry, 0, len(entries))
	for _, e := range entries {
		dto.Entries = append(dto.Entries, sessionEntry{
			URL:       e.URL,
			Status:    string(e.Status),
			Attempts:  e.Attempts,
			LastError: e.LastError,
		})
	}
	return dto
}

type sessionListDTO struct {
	Sessions []sessionDTO `json:"sessions"`
}

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request) {
	infos, err := session.List()
	if err != nil {
		writeError(w, &APIError{Code: CodeInternal, Message: "list sessions: " + err.Error(), Status: http.StatusInternalServerError})
		return
	}
	out := sessionListDTO{Sessions: []sessionDTO{}}
	for _, info := range infos {
		sess, err := session.Load(info.Name)
		if err != nil {
			// A session that cannot be loaded still appears, without entries.
			out.Sessions = append(out.Sessions, sessionDTO{Name: info.Name})
			continue
		}
		out.Sessions = append(out.Sessions, toSessionDTO(sess))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleGetSession(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	sess, err := session.Load(name)
	if err != nil {
		writeError(w, &APIError{Code: CodeNotFound, Message: "no such session", Status: http.StatusNotFound})
		return
	}
	writeJSON(w, http.StatusOK, toSessionDTO(sess))
}

func (s *Server) handleDeleteSession(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if _, err := session.Load(name); err != nil {
		writeError(w, &APIError{Code: CodeNotFound, Message: "no such session", Status: http.StatusNotFound})
		return
	}
	if err := session.Delete(name); err != nil {
		writeError(w, &APIError{Code: CodeInternal, Message: "delete session: " + err.Error(), Status: http.StatusInternalServerError})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleResumeSession starts a job for the session's pending+failed entries.
func (s *Server) handleResumeSession(w http.ResponseWriter, r *http.Request) {
	s.startSessionJob(w, r, false)
}

// handleRetryFailedSession resets failed entries to pending semantics by
// re-running exactly the failed URLs (the store keeps attempts history).
func (s *Server) handleRetryFailedSession(w http.ResponseWriter, r *http.Request) {
	s.startSessionJob(w, r, true)
}

func (s *Server) startSessionJob(w http.ResponseWriter, r *http.Request, failedOnly bool) {
	if s.engine == nil {
		writeError(w, &APIError{Code: CodeInternal, Message: "no engine configured", Status: http.StatusServiceUnavailable})
		return
	}
	if !s.runnerLockHeld {
		writeError(w, &APIError{Code: CodeConflict, Message: "view-only: " + s.runnerLockReason, Status: http.StatusConflict})
		return
	}
	name := r.PathValue("name")
	sess, err := session.Load(name)
	if err != nil {
		writeError(w, &APIError{Code: CodeNotFound, Message: "no such session", Status: http.StatusNotFound})
		return
	}
	var urls []string
	if failedOnly {
		urls = sess.URLsByStatus(session.StatusFailed)
	} else {
		urls = sess.URLsByStatus(session.StatusPending, session.StatusFailed)
	}
	if len(urls) == 0 {
		what := "pending or failed URLs"
		if failedOnly {
			what = "failed URLs"
		}
		writeError(w, &APIError{Code: CodeConflict, Message: "session has no " + what + " to run", Status: http.StatusConflict})
		return
	}
	engCfg := engineConfigFromSession(sess.Options)
	j := newJob(newJobID(), sess.Name, urls, engCfg)
	s.jobs.put(j)
	go s.runJob(j)
	writeJSON(w, http.StatusAccepted, jobRefDTO{JobID: j.ID, Status: j.currentStatus()})
}

// engineConfigFromSession maps a persisted session config onto the engine
// facade config, mirroring the CLI's engineConfigFromOptions.
func engineConfigFromSession(c config.Config) engine.Config {
	maxItems := 0
	if c.PostLimit > 0 {
		maxItems = c.PostLimit
	}
	return engine.Config{
		WorkDir:            c.OutputDir,
		CookiesFile:        c.CookiesFile,
		CookiesFromBrowser: c.CookiesFromBrowser,
		Quality:            c.Quality,
		AudioOnly:          c.AudioOnly,
		Concurrency:        c.Concurrency,
		SpeedLimit:         c.SpeedLimit,
		MaxItems:           maxItems,
		NoArchive:          c.NoArchive,
		OutputLayout:       c.OutputLayout,
		ChromePath:         c.ChromePath,
		ProxyURL:           c.ProxyURL,
		WriteSubs:          c.WriteSubs,
		SubLangs:           c.SubLangs,
		RetryAttempts:      c.RetryAttempts,
		AutoInstall:        false,
		IsolatedWorkspace:  true,
		DisableHistory:     true,
	}
}
