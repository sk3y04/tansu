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

	"github.com/sk3y04/provenance-engine/engine"
	"github.com/sk3y04/provenance-engine/internal/session"
)

// newJobID builds an opaque job identifier: timestamp prefix for sortability
// plus random suffix for uniqueness across restarts.
func newJobID() string {
	buf := make([]byte, 8)
	_, _ = rand.Read(buf)
	return "job-" + time.Now().UTC().Format("20060102-150405") + "-" + hex.EncodeToString(buf)
}

// newSessionName derives a session name for a job without an explicit one.
func newSessionName(urls []string) string {
	base := "web"
	if len(urls) > 0 {
		if h := hostOf(urls[0]); h != "" {
			base = h
		}
	}
	return base + "-" + time.Now().UTC().Format("20060102-150405")
}

// handleCreateJob starts a download job: it opens (or creates) the session,
// queues the URLs, and runs the job in the background. The response is a 202
// JobRef; progress arrives over SSE.
func (s *Server) handleCreateJob(w http.ResponseWriter, r *http.Request) {
	if s.engine == nil {
		writeError(w, &APIError{Code: CodeInternal, Message: "no engine configured", Status: http.StatusServiceUnavailable})
		return
	}
	if !s.runnerLockHeld {
		// View-only: another process owns the runner. Reads work; creating a
		// job would race it, so refuse with the stated reason.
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

	// Resolve the session: an explicit name, or a derived one.
	sessName := strings.TrimSpace(req.Session)
	if sessName == "" {
		sessName = newSessionName(req.URLs)
	}
	sessCfg := s.cfg.SessionConfig
	if req.Quality != "" {
		sessCfg.Quality = req.Quality
	}
	if req.AudioOnly {
		sessCfg.AudioOnly = true
	}
	if req.MaxItems > 0 {
		sessCfg.PostLimit = req.MaxItems
	}
	sess, err := session.OpenOrCreate(sessName, sessCfg)
	if err != nil {
		writeError(w, &APIError{Code: CodeValidation, Message: "session: " + err.Error(), Status: http.StatusBadRequest})
		return
	}
	if _, err := sess.AddURLs(req.URLs, "web"); err != nil {
		writeError(w, &APIError{Code: CodeValidation, Message: "queue: " + err.Error(), Status: http.StatusBadRequest})
		return
	}

	// Engine config for this job: server defaults plus per-request overrides.
	engCfg := engineConfigFromSession(sessCfg)
	j := newJob(newJobID(), sessName, req.URLs, engCfg)
	s.jobs.put(j)
	go s.runJob(j)

	writeJSON(w, http.StatusAccepted, jobRefDTO{JobID: j.ID, Status: j.currentStatus()})
}

type createJobRequest struct {
	URLs      []string `json:"urls"`
	Session   string   `json:"session,omitempty"`
	Quality   string   `json:"quality,omitempty"`
	AudioOnly bool     `json:"audioOnly,omitempty"`
	Archive   bool     `json:"archive,omitempty"`
	MaxItems  int      `json:"maxItems,omitempty"`
}

type jobRefDTO struct {
	JobID  string    `json:"jobId"`
	Status JobStatus `json:"status"`
}

type jobListDTO struct {
	Jobs []JobDTO `json:"jobs"`
}

func (s *Server) handleListJobs(w http.ResponseWriter, r *http.Request) {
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

// handleCancelJob cancels a running job. Cancelling a terminal job is a 409:
// the CAS-protected terminal status is never overwritten.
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
	if j.cancel != nil {
		j.cancel()
	}
	writeJSON(w, http.StatusAccepted, j.snapshot())
}

// handleConfirmCookie grants cookie consent to a job waiting on an
// authentication_required failure. The consent is persisted per job and the
// blocked URL retries with the granted cookie file.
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
	// The body is optional; an empty or absent body means "grant with the
	// server's existing cookie configuration".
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

// decodeOptionalBody decodes a JSON body that may be absent or empty: an
// empty/whitespace body yields the zero value without error. Unknown fields
// are still rejected.
func decodeOptionalBody[T any](r *http.Request, out *T) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, defaultBodyLimit))
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		if errors.Is(err, io.EOF) {
			// Empty body: leave the zero value in place.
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

// handleResolve runs a scan preview without downloading.
func (s *Server) handleResolve(w http.ResponseWriter, r *http.Request) {
	if s.engine == nil {
		writeError(w, &APIError{Code: CodeInternal, Message: "no engine configured", Status: http.StatusServiceUnavailable})
		return
	}
	req, err := decodeJSON[resolveRequestDTO](r, defaultBodyLimit)
	if err != nil {
		writeError(w, err)
		return
	}
	if strings.TrimSpace(req.URL) == "" {
		writeError(w, &APIError{Code: CodeValidation, Message: "url is required", Status: http.StatusBadRequest})
		return
	}
	limit := req.Limit
	if limit <= 0 {
		limit = engine.DefaultMaxItems
	}
	src, err := s.engine.Resolve(r.Context(), engine.ResolveRequest{URL: req.URL, Limit: limit}, engine.NopSink())
	if err != nil {
		writeError(w, newAPIError(err))
		return
	}
	items := make([]map[string]any, 0, len(src.Items))
	for _, it := range src.Items {
		entry := map[string]any{}
		if it.URL != "" {
			entry["url"] = it.URL
		}
		if it.Title != "" {
			entry["title"] = it.Title
		}
		if it.Author != "" {
			entry["author"] = it.Author
		}
		if it.ExternalID != "" {
			entry["externalId"] = it.ExternalID
		}
		if len(it.Media) > 0 {
			entry["mediaCount"] = len(it.Media)
		}
		items = append(items, entry)
	}
	writeJSON(w, http.StatusOK, resolvedSourceDTO{
		URL:       src.URL,
		Kind:      string(src.Kind),
		Title:     src.Title,
		Extractor: src.Extractor,
		ItemCount: len(src.Items),
		Items:     items,
	})
}

type resolveRequestDTO struct {
	URL   string `json:"url"`
	Limit int    `json:"limit,omitempty"`
}

type resolvedSourceDTO struct {
	URL       string           `json:"url"`
	Kind      string           `json:"kind"`
	Title     string           `json:"title,omitempty"`
	Extractor string           `json:"extractor,omitempty"`
	ItemCount int              `json:"itemCount"`
	Items     []map[string]any `json:"items"`
}
