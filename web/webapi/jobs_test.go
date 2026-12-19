package webapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sk3y04/provenance-engine/engine"
	"github.com/sk3y04/provenance-engine/internal/config"
	"github.com/sk3y04/provenance-engine/internal/history"
)

// fakeEngine is a no-network Engine implementation for the E2E suite. It
// emits a fixed event sequence per URL and can be told to fail with a given
// kind (for a bounded number of attempts) or to block until released (for
// cancel/consent tests).
type fakeEngine struct {
	mu sync.Mutex
	// failPlan maps URL substrings to a failure kind and the number of
	// attempts that fail (times <= 0 means every attempt fails).
	failPlan map[string]fakeFail
	// attempts counts downloads per URL, including the current one.
	attempts map[string]int
	// artifacts, when set, are returned for every successful URL.
	artifacts []engine.Artifact
	// gate, when non-nil, blocks each Download until closed.
	gate chan struct{}
	// downloads records the URLs seen.
	downloads []string
	// events emits these on every Download before returning.
	emitProgress bool
}

type fakeFail struct {
	kind  engine.ErrorKind
	times int
}

func (f *fakeEngine) Download(_ context.Context, req engine.DownloadRequest, sink engine.EventSink) (engine.Result, error) {
	f.mu.Lock()
	if f.attempts == nil {
		f.attempts = map[string]int{}
	}
	f.downloads = append(f.downloads, req.URL)
	f.attempts[req.URL]++
	n := f.attempts[req.URL]
	gate := f.gate
	kind := engine.ErrorKind("")
	for substr, plan := range f.failPlan {
		if strings.Contains(req.URL, substr) && (plan.times <= 0 || n <= plan.times) {
			kind = plan.kind
			break
		}
	}
	artifacts := f.artifacts
	f.mu.Unlock()

	if f.emitProgress {
		sink.Emit(context.Background(), engine.Event{Kind: engine.EventStageChanged, Stage: engine.StageResolving, URL: req.URL})
		sink.Emit(context.Background(), engine.Event{Kind: engine.EventStageChanged, Stage: engine.StageDownloading, URL: req.URL})
		sink.Emit(context.Background(), engine.Event{Kind: engine.EventProgress, Stage: engine.StageDownloading, URL: req.URL, Written: 1024, Total: 2048})
		sink.Emit(context.Background(), engine.Event{Kind: engine.EventItemDone, Stage: engine.StageProcessing, URL: req.URL, ItemRef: "item-1"})
		sink.Emit(context.Background(), engine.Event{Kind: engine.EventStageChanged, Stage: engine.StageDone, URL: req.URL})
	}
	if gate != nil {
		<-gate
	}
	if kind != "" {
		return engine.Result{}, &engine.Error{Kind: kind, Op: "download", URL: req.URL, Err: errFake(kind)}
	}
	return engine.Result{
		Artifacts: artifacts,
		Counts:    engine.Counts{Discovered: 1, Succeeded: 1},
	}, nil
}

func errFake(kind engine.ErrorKind) error {
	switch kind {
	case engine.ErrorAuthRequired:
		return errAuth
	case engine.ErrorValidation:
		return errValid
	default:
		return errGeneric
	}
}

var (
	errAuth    = fakeErr{"authentication_required", "needs cookies"}
	errValid   = fakeErr{"validation", "bad url"}
	errGeneric = fakeErr{"permanent", "nope"}
)

type fakeErr struct {
	kind string
	msg  string
}

func (e fakeErr) Error() string { return e.msg }

func (f *fakeEngine) Resolve(_ context.Context, req engine.ResolveRequest, _ engine.EventSink) (engine.Source, error) {
	if strings.Contains(req.URL, "bad") {
		return engine.Source{}, &engine.Error{Kind: engine.ErrorValidation, Op: "resolve", URL: req.URL, Err: errValid}
	}
	return engine.Source{
		URL:       req.URL,
		Kind:      engine.SourceKind("yt-dlp"),
		Extractor: "YouTube",
		Title:     "Fake title",
		Items: []engine.Item{
			{ExternalID: "abc", URL: req.URL + "/watch", Title: "Item one"},
			{ExternalID: "def", URL: req.URL + "/shorts", Title: "Item two"},
		},
	}, nil
}

func (f *fakeEngine) Capabilities(_ context.Context) []engine.ToolStatus {
	return []engine.ToolStatus{{Name: "yt-dlp", Required: true, Available: true}}
}

// newTestServerWithEngine builds a server with a fake engine and isolated
// state: session dir, state dir and output dir all in t.TempDir().
func newTestServerWithEngine(t *testing.T, fe *fakeEngine) *Server {
	t.Helper()
	t.Setenv("PROVENANCE_SESSION_DIR", t.TempDir())
	t.Setenv("PROVENANCE_HISTORY_FILE", t.TempDir()+"/history.json")
	s := New(Config{
		Token:         "test-token",
		Engine:        fe,
		NewEngine:     func(cfg engine.Config) (Engine, error) { return fe, nil },
		SessionConfig: testSessionConfig(t),
		StateDir:      t.TempDir(),
		StartedAt:     time.Now(),
	})
	return s
}

func testSessionConfig(t *testing.T) config.Config {
	t.Helper()
	return config.Config{OutputDir: t.TempDir(), Quality: "best", Concurrency: 2}
}

// seedHistoryRun writes one history run through the store so the history
// routes have data without a real download.
func seedHistoryRun(t *testing.T) {
	t.Helper()
	_, err := history.Add(history.Run{
		Title:       "seed",
		URLs:        []string{"https://example.com/seeded"},
		StartedAt:   time.Now().Add(-time.Minute),
		CompletedAt: time.Now(),
		Succeeded:   1,
	})
	if err != nil {
		t.Fatalf("seed history: %v", err)
	}
}

func post(s *Server, path, body string) *httptest.ResponseRecorder {
	var r *http.Request
	if body == "" {
		r = httptest.NewRequest(http.MethodPost, path, nil)
	} else {
		r = httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	}
	r.Header.Set("Authorization", "Bearer test-token")
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.Router().ServeHTTP(w, r)
	return w
}

func get(s *Server, path string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.Header.Set("Authorization", "Bearer test-token")
	w := httptest.NewRecorder()
	s.Router().ServeHTTP(w, r)
	return w
}

func del(s *Server, path string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodDelete, path, nil)
	r.Header.Set("Authorization", "Bearer test-token")
	w := httptest.NewRecorder()
	s.Router().ServeHTTP(w, r)
	return w
}

func decode[T any](t *testing.T, w *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode response: %v (body=%s)", err, w.Body.String())
	}
	return out
}

// waitFor polls until cond is true or the deadline passes.
func waitFor(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("condition not met within %s", timeout)
}

// TestJobE2E is the milestone's headline gate: POST /v1/jobs → live SSE
// progress → completed with artifacts + SHA-256 in the DTO.
func TestJobE2E(t *testing.T) {
	fe := &fakeEngine{
		emitProgress: true,
		artifacts: []engine.Artifact{{
			Path:     "/tmp/out/video.mp4",
			Filename: "video.mp4",
			Size:     2048,
			SHA256:   strings.Repeat("a", 64),
			MIMEType: "video/mp4",
		}},
	}
	s := newTestServerWithEngine(t, fe)

	w := post(s, "/v1/jobs", `{"urls":["https://example.com/v"],"session":"e2e-session"}`)
	if w.Code != http.StatusAccepted {
		t.Fatalf("create job: got %d body=%s", w.Code, w.Body.String())
	}
	ref := decode[jobRefDTO](t, w)
	if ref.JobID == "" || ref.Status != JobQueued && ref.Status != JobRunning {
		t.Fatalf("job ref = %+v", ref)
	}

	// Poll the job until terminal.
	var job JobDTO
	waitFor(t, 5*time.Second, func() bool {
		w := get(s, "/v1/jobs/"+ref.JobID)
		if w.Code != http.StatusOK {
			return false
		}
		job = decode[JobDTO](t, w)
		return job.Status == JobCompleted || job.Status == JobFailed
	})
	if job.Status != JobCompleted {
		t.Fatalf("job status = %s (error=%+v)", job.Status, job.Error)
	}
	if job.Stage != "complete" {
		t.Errorf("stage = %q want complete", job.Stage)
	}
	if job.Counts.Total != 1 || job.Counts.Done != 1 {
		t.Errorf("counts = %+v", job.Counts)
	}
	if len(job.Artifacts) != 1 {
		t.Fatalf("artifacts = %+v", job.Artifacts)
	}
	a := job.Artifacts[0]
	if a.Name != "video.mp4" || a.SHA256 != strings.Repeat("a", 64) || a.Bytes != 2048 {
		t.Errorf("artifact = %+v", a)
	}
	if strings.Contains(a.Name, "/") {
		t.Errorf("artifact name must be relative, got %q", a.Name)
	}
	if a.Kind != "video" {
		t.Errorf("artifact kind = %q", a.Kind)
	}

	// The SSE stream for the job replays the engine events and ends with the
	// terminal summary.
	w = get(s, "/v1/jobs/"+ref.JobID+"/events")
	if w.Code != http.StatusOK {
		t.Fatalf("sse: got %d", w.Code)
	}
	body := w.Body.String()
	for _, want := range []string{"stage_changed", "progress", "item_done", "summary"} {
		if !strings.Contains(body, want) {
			t.Errorf("SSE stream missing %q", want)
		}
	}
	if !strings.Contains(body, `"state":"completed"`) && !strings.Contains(body, "completed") {
		t.Errorf("SSE stream missing terminal state: %s", body)
	}

	// The session store recorded the URL as succeeded.
	w = get(s, "/v1/sessions/e2e-session")
	if w.Code != http.StatusOK {
		t.Fatalf("session: got %d", w.Code)
	}
	sess := decode[sessionDTO](t, w)
	if len(sess.Entries) != 1 || sess.Entries[0].Status != "succeeded" {
		t.Errorf("session entries = %+v", sess.Entries)
	}
}

// TestJobCancelCAS proves a cancelled job reaches cancelled and a late
// completion can never overwrite it (CAS terminal-state protection).
func TestJobCancelCAS(t *testing.T) {
	fe := &fakeEngine{gate: make(chan struct{})}
	s := newTestServerWithEngine(t, fe)

	w := post(s, "/v1/jobs", `{"urls":["https://example.com/slow"],"session":"cancel-session"}`)
	ref := decode[jobRefDTO](t, w)

	// Let the job start, then cancel while the engine is gated.
	waitFor(t, 2*time.Second, func() bool {
		j, ok := s.jobs.get(ref.JobID)
		return ok && j.currentStatus() == JobRunning
	})
	w = post(s, "/v1/jobs/"+ref.JobID+"/cancel", "")
	if w.Code != http.StatusAccepted {
		t.Fatalf("cancel: got %d", w.Code)
	}
	close(fe.gate)

	waitFor(t, 5*time.Second, func() bool {
		j, _ := s.jobs.get(ref.JobID)
		return j != nil && j.currentStatus().terminal()
	})
	j, _ := s.jobs.get(ref.JobID)
	if got := j.currentStatus(); got != JobCancelled {
		t.Fatalf("status = %s want cancelled", got)
	}
	// A second cancel is a 409 and cannot change the terminal state.
	w = post(s, "/v1/jobs/"+ref.JobID+"/cancel", "")
	if w.Code != http.StatusConflict {
		t.Errorf("second cancel: got %d want 409", w.Code)
	}
	if got := j.currentStatus(); got != JobCancelled {
		t.Errorf("status after second cancel = %s", got)
	}
}

// TestJobFailureAndResume exercises the failed path and resume/retry-failed
// against the seeded session store.
func TestJobFailureAndResume(t *testing.T) {
	fe := &fakeEngine{failPlan: map[string]fakeFail{"fail": {kind: engine.ErrorPermanent, times: 0}}}
	s := newTestServerWithEngine(t, fe)

	w := post(s, "/v1/jobs", `{"urls":["https://example.com/ok","https://example.com/fail"],"session":"resume-session"}`)
	ref := decode[jobRefDTO](t, w)
	waitFor(t, 5*time.Second, func() bool {
		j, _ := s.jobs.get(ref.JobID)
		return j != nil && j.currentStatus().terminal()
	})
	job := decode[JobDTO](t, get(s, "/v1/jobs/"+ref.JobID))
	if job.Status != JobFailed {
		t.Fatalf("status = %s", job.Status)
	}
	if job.Counts.Done != 1 || job.Counts.Failed != 1 {
		t.Errorf("counts = %+v", job.Counts)
	}
	if job.Error == nil || job.Error.Code != "permanent" {
		t.Errorf("error = %+v", job.Error)
	}

	// retry-failed re-runs only the failed URL; make it succeed this time.
	fe.mu.Lock()
	fe.failPlan = nil
	fe.mu.Unlock()
	w = post(s, "/v1/sessions/resume-session/retry-failed", "")
	if w.Code != http.StatusAccepted {
		t.Fatalf("retry-failed: got %d body=%s", w.Code, w.Body.String())
	}
	ref2 := decode[jobRefDTO](t, w)
	waitFor(t, 5*time.Second, func() bool {
		j, _ := s.jobs.get(ref2.JobID)
		return j != nil && j.currentStatus().terminal()
	})
	job2 := decode[JobDTO](t, get(s, "/v1/jobs/"+ref2.JobID))
	if job2.Status != JobCompleted {
		t.Fatalf("retry status = %s (err=%+v)", job2.Status, job2.Error)
	}
	if len(job2.URLs) != 1 || !strings.Contains(job2.URLs[0], "fail") {
		t.Errorf("retry urls = %+v", job2.URLs)
	}

	// resume with nothing pending/failed is a 409.
	w = post(s, "/v1/sessions/resume-session/resume", "")
	if w.Code != http.StatusConflict {
		t.Errorf("resume with nothing to do: got %d want 409", w.Code)
	}
	// Unknown session is 404.
	w = post(s, "/v1/sessions/nope/resume", "")
	if w.Code != http.StatusNotFound {
		t.Errorf("resume unknown: got %d want 404", w.Code)
	}
}

// TestCookieConsentPersistence proves the job waits on auth-required cookies,
// confirm-cookie grants consent, and the URL retries with the granted file.
func TestCookieConsentPersistence(t *testing.T) {
	// The first attempt fails with auth; the post-consent retry (attempt 2)
	// succeeds, proving the consent path actually re-runs the URL.
	fe := &fakeEngine{failPlan: map[string]fakeFail{"instagram": {kind: engine.ErrorAuthRequired, times: 1}}}
	s := newTestServerWithEngine(t, fe)

	w := post(s, "/v1/jobs", `{"urls":["https://www.instagram.com/p/xyz"],"session":"cookie-session"}`)
	ref := decode[jobRefDTO](t, w)

	// The job parks on consent: poll until cookieConsent.required shows up.
	waitFor(t, 5*time.Second, func() bool {
		job := decode[JobDTO](t, get(s, "/v1/jobs/"+ref.JobID))
		return job.CookieConsent != nil && job.CookieConsent.Required
	})
	job := decode[JobDTO](t, get(s, "/v1/jobs/"+ref.JobID))
	if len(job.CookieConsent.Domains) == 0 || job.CookieConsent.Domains[0] != "www.instagram.com" {
		t.Errorf("consent domains = %+v", job.CookieConsent.Domains)
	}

	// Grant consent with a cookies file; the gated retry must succeed.
	cookies := t.TempDir() + "/cookies.txt"
	w = post(s, "/v1/jobs/"+ref.JobID+"/confirm-cookie", `{"cookiesFile":"`+cookies+`"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("confirm-cookie: got %d body=%s", w.Code, w.Body.String())
	}
	waitFor(t, 5*time.Second, func() bool {
		j, _ := s.jobs.get(ref.JobID)
		return j != nil && j.currentStatus().terminal()
	})
	job = decode[JobDTO](t, get(s, "/v1/jobs/"+ref.JobID))
	if job.Status != JobCompleted {
		t.Fatalf("post-consent status = %s (err=%+v)", job.Status, job.Error)
	}
	if job.CookieConsent != nil && job.CookieConsent.Required {
		t.Error("consent flag should clear after granting")
	}
	// The fake engine saw the retry with the same URL.
	fe.mu.Lock()
	n := 0
	for _, u := range fe.downloads {
		if strings.Contains(u, "instagram") {
			n++
		}
	}
	fe.mu.Unlock()
	if n < 2 {
		t.Errorf("instagram downloads = %d, want >= 2 (initial + consent retry)", n)
	}
	// Confirming a terminal job is 409.
	w = post(s, "/v1/jobs/"+ref.JobID+"/confirm-cookie", "")
	if w.Code != http.StatusConflict {
		t.Errorf("confirm on terminal: got %d want 409", w.Code)
	}
}

// TestViewOnlyWhenRunnerLockHeld proves the runner-lock degradation: a second
// server against the same StateDir reports view_only and refuses job creation
// with 409, while reads keep working.
func TestViewOnlyWhenRunnerLockHeld(t *testing.T) {
	stateDir := t.TempDir()
	t.Setenv("PROVENANCE_SESSION_DIR", t.TempDir())

	owner := New(Config{Token: "test-token", Engine: &fakeEngine{}, StateDir: stateDir, StartedAt: time.Now()})
	// The owner holds the lock.
	w := get(owner, "/v1/capabilities")
	caps := decode[capabilitiesResponse](t, w)
	if len(caps.Subsystem) == 0 || caps.Subsystem[0].State != "ready" {
		t.Fatalf("owner subsystems = %+v", caps.Subsystem)
	}

	// A second server on the same StateDir finds the lock held.
	other := New(Config{Token: "test-token", Engine: &fakeEngine{}, StateDir: stateDir, StartedAt: time.Now()})
	w = get(other, "/v1/capabilities")
	caps = decode[capabilitiesResponse](t, w)
	if len(caps.Subsystem) == 0 || caps.Subsystem[0].State != "view_only" {
		t.Fatalf("other subsystems = %+v", caps.Subsystem)
	}
	if !strings.Contains(caps.Subsystem[0].Reason, "runner lock") {
		t.Errorf("reason = %q", caps.Subsystem[0].Reason)
	}
	// Reads work; writes are refused with the stated reason.
	w = get(other, "/v1/sessions")
	if w.Code != http.StatusOK {
		t.Errorf("view-only read: got %d", w.Code)
	}
	w = post(other, "/v1/jobs", `{"urls":["https://example.com/x"]}`)
	if w.Code != http.StatusConflict {
		t.Errorf("view-only create: got %d want 409", w.Code)
	}
	if !strings.Contains(w.Body.String(), "view-only") {
		t.Errorf("view-only body = %s", w.Body.String())
	}
	// The owner can still create jobs; wait for it to finish so no goroutine
	// outlives the test and races the TempDir cleanup.
	w = post(owner, "/v1/jobs", `{"urls":["https://example.com/x"],"session":"owner-session"}`)
	if w.Code != http.StatusAccepted {
		t.Errorf("owner create: got %d", w.Code)
	}
	ownerRef := decode[jobRefDTO](t, w)
	waitFor(t, 5*time.Second, func() bool {
		j, ok := owner.jobs.get(ownerRef.JobID)
		return ok && j.currentStatus().terminal()
	})
}

// TestResolvePreview covers the scan-preview route: contact-sheet items,
// validation errors, and no download side effects.
func TestResolvePreview(t *testing.T) {
	fe := &fakeEngine{}
	s := newTestServerWithEngine(t, fe)

	w := post(s, "/v1/resolve", `{"url":"https://youtube.com/watch?v=x","limit":5}`)
	if w.Code != http.StatusOK {
		t.Fatalf("resolve: got %d body=%s", w.Code, w.Body.String())
	}
	src := decode[resolvedSourceDTO](t, w)
	if src.Kind == "" || src.ItemCount != 2 || len(src.Items) != 2 {
		t.Fatalf("source = %+v", src)
	}
	if src.Items[0]["title"] != "Item one" {
		t.Errorf("items = %+v", src.Items)
	}
	fe.mu.Lock()
	n := len(fe.downloads)
	fe.mu.Unlock()
	if n != 0 {
		t.Errorf("resolve must not download, saw %d", n)
	}

	w = post(s, "/v1/resolve", `{"url":"https://bad"}`)
	if w.Code != http.StatusBadRequest {
		t.Errorf("bad resolve: got %d want 400", w.Code)
	}
	w = post(s, "/v1/resolve", `{"limit":3}`)
	if w.Code != http.StatusBadRequest {
		t.Errorf("missing url: got %d want 400", w.Code)
	}
	w = post(s, "/v1/resolve", `{"url":"x","typo":1}`)
	if w.Code != http.StatusBadRequest {
		t.Errorf("unknown field: got %d want 400", w.Code)
	}
}

// TestJobsListAndNotFound covers listing and 404s.
func TestJobsListAndNotFound(t *testing.T) {
	s := newTestServerWithEngine(t, &fakeEngine{})
	w := get(s, "/v1/jobs")
	if w.Code != http.StatusOK {
		t.Fatalf("list: got %d", w.Code)
	}
	list := decode[jobListDTO](t, w)
	if len(list.Jobs) != 0 {
		t.Errorf("jobs = %+v", list.Jobs)
	}
	w = get(s, "/v1/jobs/missing")
	if w.Code != http.StatusNotFound {
		t.Errorf("get missing: got %d", w.Code)
	}
}

// TestSessionsListDelete covers the session routes.
func TestSessionsListDelete(t *testing.T) {
	s := newTestServerWithEngine(t, &fakeEngine{})
	w := post(s, "/v1/jobs", `{"urls":["https://example.com/a"],"session":"list-session"}`)
	if w.Code != http.StatusAccepted {
		t.Fatalf("create: got %d", w.Code)
	}
	ref := decode[jobRefDTO](t, w)
	// Wait for the job to finish: a still-running job keeps writing session
	// transitions and would resurrect the session after the delete below.
	waitFor(t, 5*time.Second, func() bool {
		j, ok := s.jobs.get(ref.JobID)
		return ok && j.currentStatus().terminal()
	})
	waitFor(t, 5*time.Second, func() bool {
		w := get(s, "/v1/sessions")
		return w.Code == http.StatusOK && strings.Contains(w.Body.String(), "list-session")
	})
	w = get(s, "/v1/sessions")
	list := decode[sessionListDTO](t, w)
	found := false
	for _, sess := range list.Sessions {
		if sess.Name == "list-session" {
			found = true
		}
	}
	if !found {
		t.Errorf("session not listed: %+v", list.Sessions)
	}
	w = del(s, "/v1/sessions/list-session")
	if w.Code != http.StatusNoContent {
		t.Errorf("delete: got %d", w.Code)
	}
	w = get(s, "/v1/sessions/list-session")
	if w.Code != http.StatusNotFound {
		t.Errorf("get deleted: got %d want 404", w.Code)
	}
	w = del(s, "/v1/sessions/ghost")
	if w.Code != http.StatusNotFound {
		t.Errorf("delete missing: got %d want 404", w.Code)
	}
}

// TestHistoryRoutes covers list/delete/clear against the history store.
func TestHistoryRoutes(t *testing.T) {
	s := newTestServerWithEngine(t, &fakeEngine{})
	// Seed a history run through the store directly (app.Download writes it in
	// production; the fake engine bypasses app.Download).
	seedHistoryRun(t)

	w := get(s, "/v1/history")
	if w.Code != http.StatusOK {
		t.Fatalf("history: got %d", w.Code)
	}
	list := decode[historyListDTO](t, w)
	if len(list.Runs) == 0 {
		t.Fatal("history empty after seed")
	}
	run := list.Runs[0]
	if run.ID == "" || run.At == "" {
		t.Errorf("run = %+v", run)
	}
	if strings.HasPrefix(run.OutputDir, "/") {
		t.Errorf("outputDir must be relative, got %q", run.OutputDir)
	}
	w = del(s, "/v1/history/"+run.ID)
	if w.Code != http.StatusNoContent {
		t.Errorf("delete: got %d", w.Code)
	}
	w = del(s, "/v1/history/ghost")
	if w.Code != http.StatusNotFound {
		t.Errorf("delete missing: got %d", w.Code)
	}
	w = del(s, "/v1/history")
	if w.Code != http.StatusNoContent {
		t.Errorf("clear: got %d", w.Code)
	}
}
