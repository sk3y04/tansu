package webapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/sk3y04/provenance-engine/engine"
	"github.com/sk3y04/provenance-engine/internal/session"
)

// Engine is the slice of the engine facade the web job runner drives. Keeping
// it an interface lets the httptest E2E suite inject a fake extractor with no
// network, while production wires the real *engine.Engine.
type Engine interface {
	Download(ctx context.Context, req engine.DownloadRequest, sink engine.EventSink) (engine.Result, error)
	Resolve(ctx context.Context, req engine.ResolveRequest, sink engine.EventSink) (engine.Source, error)
	Capabilities(ctx context.Context) []engine.ToolStatus
}

// JobStatus is the ADR-004 house spelling (completed/cancelled, double-l).
type JobStatus string

const (
	JobQueued    JobStatus = "queued"
	JobRunning   JobStatus = "running"
	JobCompleted JobStatus = "completed"
	JobFailed    JobStatus = "failed"
	JobCancelled JobStatus = "cancelled"
)

func (s JobStatus) terminal() bool {
	return s == JobCompleted || s == JobFailed || s == JobCancelled
}

// stageFor maps an engine Stage onto the contract's timeline vocabulary
// (Resolve → Collect → Process → Package → Complete).
func stageFor(st engine.Stage) string {
	switch st {
	case engine.StageResolving:
		return "resolve"
	case engine.StageDownloading:
		return "collect"
	case engine.StageProcessing:
		return "process"
	case engine.StageUploading:
		return "package"
	case engine.StageDone:
		return "complete"
	default:
		return ""
	}
}

// Artifact is the contract's artifact DTO: a file name relative to the output
// directory (never an absolute server path), its SHA-256 and byte size.
type Artifact struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
	Kind   string `json:"kind,omitempty"`
}

// jobCounts mirrors the contract's counts object.
type jobCounts struct {
	Total   int `json:"total"`
	Done    int `json:"done"`
	Failed  int `json:"failed"`
	Skipped int `json:"skipped"`
}

// cookieConsentDTO mirrors the contract's cookieConsent object.
type cookieConsentDTO struct {
	Required bool     `json:"required"`
	Domains  []string `json:"domains,omitempty"`
}

// JobDTO is the wire shape of a job (contract: Job).
type JobDTO struct {
	JobID         string            `json:"jobId"`
	Status        JobStatus         `json:"status"`
	Session       string            `json:"session,omitempty"`
	URLs          []string          `json:"urls"`
	Stage         string            `json:"stage,omitempty"`
	CreatedAt     time.Time         `json:"createdAt"`
	FinishedAt    *time.Time        `json:"finishedAt,omitempty"`
	Counts        jobCounts         `json:"counts"`
	BytesWritten  int64             `json:"bytesWritten"`
	Artifacts     []Artifact        `json:"artifacts,omitempty"`
	Warnings      []string          `json:"warnings,omitempty"`
	Error         *jobErrorDTO      `json:"error,omitempty"`
	CookieConsent *cookieConsentDTO `json:"cookieConsent,omitempty"`
}

type jobErrorDTO struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Job is a server-owned download job. It is the in-process runner's handle;
// the durable per-URL state lives in the session store. Terminal-status
// transitions are CAS-protected so a cancelled job can never be overwritten
// by a late completion.
type Job struct {
	ID      string
	Session string
	URLs    []string

	mu         sync.Mutex
	status     JobStatus
	stage      string
	createdAt  time.Time
	finishedAt *time.Time
	done       int
	failed     int
	skipped    int
	bytes      int64
	// perItem tracks the high-water Written per URL so cumulative progress
	// events are not summed into the job total.
	perItem    map[string]int64
	artifacts  []Artifact
	warnings   []string
	errCode    string
	errMessage string
	// consentRequired is set when a URL failed with authentication_required
	// and the job is waiting for the operator to grant cookie consent.
	consentRequired bool
	consentDomains  []string
	// consentCh is closed (once) when confirm-cookie grants consent.
	consentCh   chan struct{}
	consentOnce sync.Once
	// cookiesFile, when set by confirm-cookie, overrides the engine's cookie
	// file for URLs retried after consent.
	cookiesFile string

	cancel    context.CancelFunc
	engineCfg engine.Config
}

func newJob(id, sessName string, urls []string, cfg engine.Config) *Job {
	return &Job{
		ID:        id,
		Session:   sessName,
		URLs:      urls,
		status:    JobQueued,
		createdAt: time.Now(),
		consentCh: make(chan struct{}),
		engineCfg: cfg,
		perItem:   map[string]int64{},
	}
}

// setStatus CAS-transitions to a terminal status. It reports false when the
// job already reached a terminal state, so a late completion can never
// overwrite a cancellation (and vice versa).
func (j *Job) setStatus(next JobStatus) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.status.terminal() {
		return false
	}
	j.status = next
	if next.terminal() {
		now := time.Now()
		j.finishedAt = &now
	}
	return true
}

func (j *Job) snapshot() JobDTO {
	j.mu.Lock()
	defer j.mu.Unlock()
	dto := JobDTO{
		JobID:        j.ID,
		Status:       j.status,
		Session:      j.Session,
		URLs:         append([]string(nil), j.URLs...),
		Stage:        j.stage,
		CreatedAt:    j.createdAt,
		FinishedAt:   j.finishedAt,
		Counts:       jobCounts{Total: len(j.URLs), Done: j.done, Failed: j.failed, Skipped: j.skipped},
		BytesWritten: j.bytes,
	}
	if len(j.artifacts) > 0 {
		dto.Artifacts = append([]Artifact(nil), j.artifacts...)
	}
	if len(j.warnings) > 0 {
		dto.Warnings = append([]string(nil), j.warnings...)
	}
	if j.errCode != "" {
		dto.Error = &jobErrorDTO{Code: j.errCode, Message: j.errMessage}
	}
	if j.consentRequired {
		dto.CookieConsent = &cookieConsentDTO{Required: true, Domains: append([]string(nil), j.consentDomains...)}
	}
	return dto
}

// jobSink bridges engine events into the SSE hub and updates the job's
// aggregate counters. It never blocks the engine for long: hub publishes are
// non-blocking, and counter updates are mutex-guarded.
type jobSink struct {
	job *Job
	hub *Hub
}

func (s *jobSink) Emit(_ context.Context, e engine.Event) {
	if st := stageFor(e.Stage); st != "" {
		s.job.mu.Lock()
		s.job.stage = st
		s.job.mu.Unlock()
	}
	if e.Kind == engine.EventProgress {
		// Written is cumulative per item/stream: track the high-water mark per
		// URL instead of summing every event, or the job total double-counts.
		s.job.mu.Lock()
		if e.Written > s.job.perItem[e.URL] {
			s.job.bytes += e.Written - s.job.perItem[e.URL]
			s.job.perItem[e.URL] = e.Written
		}
		s.job.mu.Unlock()
	}
	// Per-item failures ride along in the published event (PublishEngine maps
	// e.Err into the error payload); the URL loop decides the job's final
	// status, so nothing extra is recorded here.
	_ = s.hub.PublishEngine(s.job.ID, e, false)
}

// jobRegistry holds the server's in-memory jobs. Sessions are the durable
// layer; the registry is the live runner view.
type jobRegistry struct {
	mu    sync.Mutex
	jobs  map[string]*Job
	order []string
}

func newJobRegistry() *jobRegistry {
	return &jobRegistry{jobs: map[string]*Job{}}
}

func (r *jobRegistry) put(j *Job) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.jobs[j.ID]; !ok {
		r.order = append(r.order, j.ID)
	}
	r.jobs[j.ID] = j
}

func (r *jobRegistry) get(id string) (*Job, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	j, ok := r.jobs[id]
	return j, ok
}

func (r *jobRegistry) list() []*Job {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]*Job, 0, len(r.order))
	for _, id := range r.order {
		if j, ok := r.jobs[id]; ok {
			out = append(out, j)
		}
	}
	return out
}

// runJob drives one job to a terminal state. It runs each URL through the
// engine in sequence, updating the session store and the SSE hub, and
// pausing for cookie consent when a URL needs credentials.
func (s *Server) runJob(j *Job) {
	ctx, cancel := context.WithCancel(context.Background())
	j.cancel = cancel
	defer cancel()

	if !j.setStatus(JobRunning) {
		return
	}

	sess, err := session.Load(j.Session)
	if err != nil {
		j.finishFailed("validation", "session "+j.Session+": "+err.Error())
		return
	}

	for _, url := range j.URLs {
		if ctx.Err() != nil {
			break
		}
		s.runJobURL(ctx, j, sess, url)
	}

	// Terminal status: cancelled if the context was cancelled, else completed
	// when nothing failed, else failed. CAS-protected. No final sess.Save():
	// every transition already persisted, and a redundant save here would
	// resurrect a session deleted while the job was running.
	switch {
	case ctx.Err() != nil:
		j.setStatus(JobCancelled)
	case j.failedCount() > 0:
		j.setStatus(JobFailed)
	default:
		// The engine's last stage event lands before the artifact scan; a
		// clean finish means the timeline reached Complete.
		j.mu.Lock()
		j.stage = "complete"
		j.mu.Unlock()
		j.setStatus(JobCompleted)
	}

	// Emit a terminal summary event so SSE subscribers see the close.
	summary := map[string]any{"kind": "summary", "state": string(j.currentStatus())}
	_ = s.hub.Publish(j.ID, "summary", summary, true)
}

func (j *Job) failedCount() int {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.failed
}

func (j *Job) currentStatus() JobStatus {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.status
}

func (j *Job) finishFailed(code, message string) {
	j.mu.Lock()
	j.errCode = code
	j.errMessage = message
	j.mu.Unlock()
	j.setStatus(JobFailed)
}

// runJobURL downloads one URL, updating the session and counters. On
// authentication_required it records the consent requirement and waits for
// confirm-cookie (or cancellation) before giving up on the URL.
func (s *Server) runJobURL(ctx context.Context, j *Job, sess *session.Session, url string) {
	sess.Start(url)

	req := engine.DownloadRequest{URL: url, Limit: j.engineCfg.MaxItems}
	sink := &jobSink{job: j, hub: s.hub}

	res, err := s.engineForRequest(j).Download(ctx, req, sink)
	if err == nil {
		sess.Success(url)
		j.mu.Lock()
		j.done++
		for _, a := range res.Artifacts {
			j.artifacts = append(j.artifacts, Artifact{Name: baseName(a.Path), SHA256: a.SHA256, Bytes: a.Size, Kind: kindOfMIME(a.MIMEType)})
		}
		j.warnings = append(j.warnings, res.Warnings...)
		j.mu.Unlock()
		return
	}

	// Cancellation is not a failure: leave the URL pending for resume.
	if ctx.Err() != nil {
		return
	}

	kind := engine.ErrorKindOf(err)
	if kind == engine.ErrorAuthRequired {
		// Flag the requirement BEFORE parking so the UI can show the consent
		// dialog while the job waits, then retry once consent is granted.
		j.mu.Lock()
		j.consentRequired = true
		j.consentDomains = appendUnique(j.consentDomains, hostOf(url))
		j.mu.Unlock()
		_ = s.hub.Publish(j.ID, "cookie_consent", map[string]any{
			"kind":    "cookie_consent",
			"url":     url,
			"domains": j.consentDomains,
		}, false)
		if j.awaitConsent(ctx) {
			j.mu.Lock()
			j.consentRequired = false
			j.mu.Unlock()
			// Consent granted: retry with the operator's cookie file.
			res, err = s.engineForRequest(j).Download(ctx, req, sink)
		}
	}
	if err != nil {
		if engine.ErrorKindOf(err) == engine.ErrorAuthRequired {
			// Still failing after the consent window: the URL is failed but
			// the consent requirement stays visible for resume.
			sess.Failure(url, err)
			j.mu.Lock()
			j.failed++
			j.errCode = string(kind)
			j.errMessage = err.Error()
			j.mu.Unlock()
			return
		}
		sess.Failure(url, err)
		j.mu.Lock()
		j.failed++
		j.errCode = string(kind)
		j.errMessage = err.Error()
		j.mu.Unlock()
		return
	}

	sess.Success(url)
	j.mu.Lock()
	j.done++
	for _, a := range res.Artifacts {
		j.artifacts = append(j.artifacts, Artifact{Name: baseName(a.Path), SHA256: a.SHA256, Bytes: a.Size, Kind: kindOfMIME(a.MIMEType)})
	}
	j.warnings = append(j.warnings, res.Warnings...)
	j.mu.Unlock()
}

// engineForRequest returns an engine honoring any cookie file granted through
// confirm-cookie. The server's shared engine is used when no override exists.
func (s *Server) engineForRequest(j *Job) Engine {
	j.mu.Lock()
	cookies := j.cookiesFile
	j.mu.Unlock()
	if cookies == "" || cookies == j.engineCfg.CookiesFile {
		return s.engine
	}
	cfg := j.engineCfg
	cfg.CookiesFile = cookies
	eng, err := s.newEngine(cfg)
	if err != nil {
		return s.engine
	}
	return eng
}

// awaitConsent blocks until confirm-cookie grants consent or the context is
// cancelled. It reports true when consent was granted.
func (j *Job) awaitConsent(ctx context.Context) bool {
	select {
	case <-j.consentCh:
		return true
	case <-ctx.Done():
		return false
	}
}

// Server-side helpers used by the job runner. The engine field is wired in
// jobs_wiring.go to keep this file focused on job semantics.
func appendUnique(s []string, v string) []string {
	for _, x := range s {
		if x == v {
			return s
		}
	}
	return append(s, v)
}

func baseName(p string) string {
	if i := strings.LastIndexAny(p, "/\\"); i >= 0 {
		return p[i+1:]
	}
	return p
}

func kindOfMIME(mime string) string {
	switch {
	case strings.HasPrefix(mime, "video/"):
		return "video"
	case strings.HasPrefix(mime, "audio/"):
		return "audio"
	case strings.HasPrefix(mime, "image/"):
		return "image"
	case strings.Contains(mime, "json") || strings.Contains(mime, "text"):
		return "text"
	case strings.Contains(mime, "zip") || strings.Contains(mime, "tar") || strings.Contains(mime, "gzip"):
		return "archive"
	default:
		return "other"
	}
}

func hostOf(raw string) string {
	// Minimal host extraction without pulling net/url into every call site:
	// sufficient for grouping cookie domains in the consent DTO.
	s := raw
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	if i := strings.Index(s, "@"); i >= 0 {
		s = s[i+1:]
	}
	if i := strings.Index(s, ":"); i >= 0 {
		s = s[:i]
	}
	return s
}

var _ = json.Marshal
var _ = http.StatusOK
