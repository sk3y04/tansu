package webapi

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/sk3y04/tansu/internal/app"
)

func newJobID() string {
	buf := make([]byte, 8)
	_, _ = rand.Read(buf)
	return "job-" + time.Now().UTC().Format("20060102-150405") + "-" + hex.EncodeToString(buf)
}

func newSessionName(urls []string) string {
	base := "web"
	if len(urls) > 0 {
		if h := hostOf(urls[0]); h != "" {
			base = h
		}
	}
	return base + "-" + time.Now().UTC().Format("20060102-150405")
}

// handleCreateJob starts a download job: the application service opens the
// session and queues the URLs; the transport owns the background runner and
// SSE stream.
func (s *Server) handleCreateJob(w http.ResponseWriter, r *http.Request) {
	if s.engine == nil {
		writeError(w, &APIError{Code: CodeInternal, Message: "no engine configured", Status: http.StatusServiceUnavailable})
		return
	}
	if !s.runnerLockHeld {
		writeError(w, &APIError{Code: CodeConflict, Message: "view-only: " + s.runnerLockReason, Status: http.StatusConflict})
		return
	}
	req, err := decodeJSON[createJobRequest](r, defaultBodyLimit)
	if err != nil {
		writeError(w, err)
		return
	}
	if len(req.URLs) == 0 {
		writeError(w, &APIError{Code: CodeValidation, Message: "urls must not be empty", Status: http.StatusBadRequest})
		return
	}
	if req.MaxItems < 0 {
		writeError(w, &APIError{Code: CodeValidation, Message: "maxItems must not be negative", Status: http.StatusBadRequest})
		return
	}
	extractorID, err := app.NormalizeExtractor(req.Extractor)
	if err != nil {
		writeError(w, err)
		return
	}
	for _, u := range req.URLs {
		if err := app.ValidateExtractorURL(extractorID, u); err != nil {
			writeError(w, err)
			return
		}
	}

	sessName := strings.TrimSpace(req.Session)
	if sessName == "" {
		sessName = newSessionName(req.URLs)
	}
	sessCfg := s.cfg.SessionConfig
	sessCfg.OutputDir = s.app.CaptureRoot()
	sessCfg.Extractor = extractorID
	if req.FolderID != "" {
		folder, err := s.app.ResolveDownloadFolder(req.FolderID)
		if err != nil {
			writeError(w, err)
			return
		}
		sessCfg.OutputDir = folder
	}
	if req.Quality != "" {
		sessCfg.Quality = req.Quality
	}
	if req.AudioOnly {
		sessCfg.AudioOnly = true
	}
	if req.MaxItems > 0 {
		sessCfg.PostLimit = req.MaxItems
	}
	if req.IncludePosts {
		sessCfg.IncludePosts = true
	}
	engCfg, err := s.app.PrepareJobSession(sessName, req.URLs, sessCfg)
	if err != nil {
		writeError(w, err)
		return
	}

	j := newJob(newJobID(), sessName, req.URLs, engCfg, jobCaptureOptions{
		IncludePosts:    sessCfg.IncludePosts,
		IncludeComments: sessCfg.IncludeComments,
		CommentLimit:    sessCfg.CommentLimit,
	})
	s.jobs.put(j)
	s.goTask(func() { s.runJob(j) })

	writeJSON(w, http.StatusAccepted, jobRefDTO{JobID: j.ID, Status: j.currentStatus()})
}

type createJobRequest struct {
	URLs         []string `json:"urls"`
	Session      string   `json:"session,omitempty"`
	Quality      string   `json:"quality,omitempty"`
	AudioOnly    bool     `json:"audioOnly,omitempty"`
	Archive      bool     `json:"archive,omitempty"`
	MaxItems     int      `json:"maxItems,omitempty"`
	Extractor    string   `json:"extractor,omitempty"`
	IncludePosts bool     `json:"includePosts,omitempty"`
	FolderID     string   `json:"folderId,omitempty"`
}

type jobRefDTO struct {
	JobID  string    `json:"jobId"`
	Status JobStatus `json:"status"`
}

type jobListDTO struct {
	Jobs []JobDTO `json:"jobs"`
}

func (s *Server) handleListJobs(w http.ResponseWriter, _ *http.Request) {
	out := jobListDTO{Jobs: []JobDTO{}}
	for _, j := range s.jobs.list() {
		out.Jobs = append(out.Jobs, j.snapshot())
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleGetJob(w http.ResponseWriter, r *http.Request) {
	j, ok := s.jobs.get(r.PathValue("id"))
	if !ok {
		writeError(w, &APIError{Code: CodeNotFound, Message: "no such job", Status: http.StatusNotFound})
		return
	}
	writeJSON(w, http.StatusOK, j.snapshot())
}

func (s *Server) handleCancelJob(w http.ResponseWriter, r *http.Request) {
	j, ok := s.jobs.get(r.PathValue("id"))
	if !ok {
		writeError(w, &APIError{Code: CodeNotFound, Message: "no such job", Status: http.StatusNotFound})
		return
	}
	if j.currentStatus().terminal() {
		writeError(w, &APIError{Code: CodeConflict, Message: "job already " + string(j.currentStatus()), Status: http.StatusConflict})
		return
	}
	j.mu.Lock()
	cancel := j.cancel
	j.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	writeJSON(w, http.StatusAccepted, j.snapshot())
}

func (s *Server) handleConfirmCookie(w http.ResponseWriter, r *http.Request) {
	j, ok := s.jobs.get(r.PathValue("id"))
	if !ok {
		writeError(w, &APIError{Code: CodeNotFound, Message: "no such job", Status: http.StatusNotFound})
		return
	}
	if j.currentStatus().terminal() {
		writeError(w, &APIError{Code: CodeConflict, Message: "job already " + string(j.currentStatus()), Status: http.StatusConflict})
		return
	}
	var body struct {
		CookiesFile string   `json:"cookiesFile,omitempty"`
		CookieNames []string `json:"cookieNames,omitempty"`
	}
	if r.ContentLength != 0 {
		if err := decodeOptionalBody(r, &body); err != nil {
			writeError(w, err)
			return
		}
	}
	j.mu.Lock()
	if body.CookiesFile != "" {
		j.cookiesFile = body.CookiesFile
	}
	j.consentRequired = false
	j.mu.Unlock()
	j.consentOnce.Do(func() { close(j.consentCh) })
	writeJSON(w, http.StatusOK, j.snapshot())
}

func decodeOptionalBody[T any](r *http.Request, out *T) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, defaultBodyLimit))
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return &APIError{Code: CodePayloadTooLarge, Message: "request body exceeds limit", Status: http.StatusRequestEntityTooLarge}
		}
		return &APIError{Code: CodeInvalidJSON, Message: "malformed request body", Status: http.StatusBadRequest}
	}
	return nil
}

type resolveRequestDTO = app.ResolveRequestDTO
type resolvedSourceDTO = app.ResolvedSourceDTO

// handleResolve runs a scan preview without downloading.
func (s *Server) handleResolve(w http.ResponseWriter, r *http.Request) {
	req, err := decodeJSON[resolveRequestDTO](r, defaultBodyLimit)
	if err != nil {
		writeError(w, err)
		return
	}
	out, err := s.app.ResolveSource(r.Context(), *req)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// handleListExtractors returns the selectable capture extractors and options.
func (s *Server) handleListExtractors(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, app.ExtractorList())
}
