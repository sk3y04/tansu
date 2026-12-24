package webapi

import (
	"net/http"

	"github.com/sk3y04/tansu/internal/app"
)

// Session routes adapt HTTP onto the application service. The store's
// spelling (succeeded) is preserved per the contract.

type sessionDTO = app.SessionDTO
type sessionListDTO = app.SessionListDTO

func (s *Server) handleListSessions(w http.ResponseWriter, _ *http.Request) {
	out, err := s.app.ListSessions()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleGetSession(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.GetSession(r.PathValue("name"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleDeleteSession(w http.ResponseWriter, r *http.Request) {
	if err := s.app.DeleteSession(r.PathValue("name")); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleResumeSession starts a job for the session's pending+failed entries.
func (s *Server) handleResumeSession(w http.ResponseWriter, r *http.Request) {
	s.startSessionJob(w, r, false)
}

// handleRetryFailedSession retries exactly the failed URLs of a session.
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
	plan, err := s.app.PlanSessionRun(r.PathValue("name"), failedOnly)
	if err != nil {
		writeError(w, err)
		return
	}
	j := newJob(newJobID(), plan.Session, plan.URLs, plan.Engine, jobCaptureOptions{
		IncludePosts:    plan.Options.IncludePosts,
		IncludeComments: plan.Options.IncludeComments,
		CommentLimit:    plan.Options.CommentLimit,
	})
	s.jobs.put(j)
	s.goTask(func() { s.runJob(j) })
	writeJSON(w, http.StatusAccepted, jobRefDTO{JobID: j.ID, Status: j.currentStatus()})
}
