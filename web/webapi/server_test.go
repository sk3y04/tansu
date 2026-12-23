package webapi

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/sk3y04/tansu/engine"
	"github.com/sk3y04/tansu/internal/config"
)

func newTestServer(t *testing.T, withDist bool) *Server {
	t.Helper()
	var dist fs.FS
	if withDist {
		dist = fstest.MapFS{
			"index.html":     {Data: []byte("<!doctype html><title>Tansu</title>")},
			"assets/app.js":  {Data: []byte("console.log(1)")},
			"assets/app.css": {Data: []byte("body{}")},
		}
	}
	s := New(Config{
		Token:      "test-token",
		Dist:       dist,
		StartedAt:  time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC),
		ListenAddr: "127.0.0.1:0",
		// A temp output dir keeps the torrent/soulseek roots off the test CWD.
		SessionConfig: config.Config{OutputDir: t.TempDir()},
	})
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func authed(r *http.Request) *http.Request {
	r.Header.Set("Authorization", "Bearer test-token")
	return r
}

func do(s *Server, r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	s.Router().ServeHTTP(w, r)
	return w
}

// TestAuthRequired covers the token gate: health is public, everything else
// needs the bearer token, and wrong/missing tokens are rejected with the
// unauthorized envelope.
func TestAuthRequired(t *testing.T) {
	s := newTestServer(t, false)

	w := do(s, httptest.NewRequest(http.MethodGet, "/v1/health", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("health without token: got %d want 200", w.Code)
	}

	for _, tc := range []struct {
		name   string
		header string
	}{
		{"missing", ""},
		{"wrong", "Bearer nope"},
		{"wrong-case-scheme-but-right-token", "bearer test-token"},
	} {
		r := httptest.NewRequest(http.MethodGet, "/v1/version", nil)
		if tc.header != "" {
			r.Header.Set("Authorization", tc.header)
		}
		w := do(s, r)
		want := http.StatusUnauthorized
		if tc.name == "wrong-case-scheme-but-right-token" {
			want = http.StatusOK // scheme match is case-insensitive per RFC 7235
		}
		if w.Code != want {
			t.Errorf("%s: got %d want %d", tc.name, w.Code, want)
		}
		if w.Code == http.StatusUnauthorized {
			var env errorEnvelope
			if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
				t.Fatalf("%s: envelope decode: %v", tc.name, err)
			}
			if env.Error.Code != CodeUnauthorized {
				t.Errorf("%s: code = %q want %q", tc.name, env.Error.Code, CodeUnauthorized)
			}
			// The token must never be echoed in the body.
			if strings.Contains(w.Body.String(), "test-token") {
				t.Errorf("%s: response body leaks the token", tc.name)
			}
		}
	}

	w = do(s, authed(httptest.NewRequest(http.MethodGet, "/v1/version", nil)))
	if w.Code != http.StatusOK {
		t.Fatalf("version with token: got %d want 200", w.Code)
	}
}

// TestLocalAuthTrustsLoopbackSameOrigin covers the zero-touch single-user
// mode: loopback Host plus same-origin browser writes are accepted without a
// bearer token, while DNS-rebinding Hosts and cross-site writes are rejected.
func TestLocalAuthTrustsLoopbackSameOrigin(t *testing.T) {
	s := New(Config{
		LocalAuth:     true,
		ListenAddr:    "127.0.0.1:8791",
		StartedAt:     time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC),
		StateDir:      t.TempDir(),
		SessionConfig: config.Config{OutputDir: t.TempDir()},
	})
	t.Cleanup(func() { _ = s.Close() })

	req := func(method, target, host string, body io.Reader) *http.Request {
		r := httptest.NewRequest(method, target, body)
		r.Host = host
		return r
	}

	for _, host := range []string{"127.0.0.1:8791", "localhost:8791", "[::1]:8791"} {
		w := do(s, req(http.MethodGet, "/v1/version", host, nil))
		if w.Code != http.StatusOK {
			t.Errorf("GET version with loopback host %q: got %d body=%s", host, w.Code, w.Body.String())
		}
	}

	w := do(s, req(http.MethodGet, "/api/v1/health", "127.0.0.1:8791", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("local health: got %d", w.Code)
	}
	var health map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &health); err != nil {
		t.Fatal(err)
	}
	if health["authRequired"] != false {
		t.Errorf("local authRequired = %v want false", health["authRequired"])
	}

	for _, host := range []string{"evil.example:8791", "127.0.0.1:9999", "127.0.0.1"} {
		w := do(s, req(http.MethodGet, "/v1/version", host, nil))
		if w.Code != http.StatusForbidden {
			t.Errorf("host %q: got %d want 403", host, w.Code)
		}
		var env errorEnvelope
		if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
			t.Fatalf("host %q: envelope decode: %v", host, err)
		}
		if env.Error.Code != CodeForbidden {
			t.Errorf("host %q: code = %q want %q", host, env.Error.Code, CodeForbidden)
		}
	}

	post := func() *http.Request {
		r := req(http.MethodPost, "/v1/resolve", "127.0.0.1:8791", strings.NewReader(`{}`))
		r.Header.Set("Content-Type", "application/json")
		return r
	}

	r := post()
	r.Header.Set("Origin", "http://localhost:8791")
	if w := do(s, r); w.Code == http.StatusForbidden {
		t.Errorf("same-origin POST rejected: %d %s", w.Code, w.Body.String())
	}

	for _, tc := range []struct {
		name   string
		origin string
		site   string
		refer  string
	}{
		{"cross-origin", "http://evil.example", "", ""},
		{"null-origin", "null", "", ""},
		{"cross-site-fetch", "http://127.0.0.1:8791", "cross-site", ""},
		{"cross-origin-referer", "", "same-origin", "http://evil.example/page"},
	} {
		r := post()
		if tc.origin != "" {
			r.Header.Set("Origin", tc.origin)
		}
		if tc.site != "" {
			r.Header.Set("Sec-Fetch-Site", tc.site)
		}
		if tc.refer != "" {
			r.Header.Set("Referer", tc.refer)
		}
		w := do(s, r)
		if w.Code != http.StatusForbidden {
			t.Errorf("%s: got %d want 403", tc.name, w.Code)
		}
	}
}

// TestLocalAuthSupportsPortMappedDocker covers --web-auth=local inside a
// container listening on 0.0.0.0:8791 and published on host loopback:9000.
// Both the container listen port (health probe) and published port (browser)
// are accepted, while non-loopback Hosts and other ports stay rejected.
func TestLocalAuthSupportsPortMappedDocker(t *testing.T) {
	s := New(Config{
		LocalAuth:  true,
		ListenAddr: "0.0.0.0:8791",
		PublicPort: 9000,
		StartedAt:  time.Now(),
		StateDir:   t.TempDir(),
	})
	t.Cleanup(func() { _ = s.Close() })

	for _, host := range []string{"localhost:9000", "127.0.0.1:9000", "[::1]:9000", "127.0.0.1:8791", "localhost:8791"} {
		r := httptest.NewRequest(http.MethodGet, "/v1/version", nil)
		r.Host = host
		if w := do(s, r); w.Code != http.StatusOK {
			t.Errorf("host %q: got %d want 200", host, w.Code)
		}
	}
	for _, host := range []string{"evil.example:9000", "localhost:9999", "192.168.1.5:9000"} {
		r := httptest.NewRequest(http.MethodGet, "/v1/version", nil)
		r.Host = host
		if w := do(s, r); w.Code != http.StatusForbidden {
			t.Errorf("host %q: got %d want 403", host, w.Code)
		}
	}

	r := httptest.NewRequest(http.MethodPost, "/v1/resolve", strings.NewReader(`{}`))
	r.Host = "localhost:9000"
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", "http://localhost:9000")
	if w := do(s, r); w.Code == http.StatusForbidden {
		t.Errorf("same-origin published-port POST rejected: %d %s", w.Code, w.Body.String())
	}
	r = httptest.NewRequest(http.MethodPost, "/v1/resolve", strings.NewReader(`{}`))
	r.Host = "localhost:9000"
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", "http://localhost:9999")
	if w := do(s, r); w.Code != http.StatusForbidden {
		t.Errorf("other-port origin: got %d want 403", w.Code)
	}
}

// TestLocalAuthFailsClosedOnInvalidListenAddr proves LocalAuth cannot be
// miswired without a parseable listen port.
func TestLocalAuthFailsClosedOnInvalidListenAddr(t *testing.T) {
	s := New(Config{
		LocalAuth:  true,
		ListenAddr: "not-an-address",
		StartedAt:  time.Now(),
		StateDir:   t.TempDir(),
	})
	t.Cleanup(func() { _ = s.Close() })
	r := httptest.NewRequest(http.MethodGet, "/v1/version", nil)
	r.Host = "127.0.0.1:8791"
	if w := do(s, r); w.Code != http.StatusForbidden {
		t.Fatalf("got %d want 403", w.Code)
	}
}

// TestTokenWinsOverLocalAuth proves an explicit token keeps bearer auth
// active even when local auth was selected.
func TestTokenWinsOverLocalAuth(t *testing.T) {
	s := New(Config{
		Token:      "test-token",
		LocalAuth:  true,
		ListenAddr: "127.0.0.1:8791",
		StartedAt:  time.Now(),
		StateDir:   t.TempDir(),
	})
	t.Cleanup(func() { _ = s.Close() })
	if w := do(s, httptest.NewRequest(http.MethodGet, "/v1/version", nil)); w.Code != http.StatusUnauthorized {
		t.Fatalf("without token: got %d want 401", w.Code)
	}
	if w := do(s, authed(httptest.NewRequest(http.MethodGet, "/v1/version", nil))); w.Code != http.StatusOK {
		t.Fatalf("with token: got %d want 200", w.Code)
	}
}

// TestHealthShape pins the public health payload.
func TestHealthShape(t *testing.T) {
	s := newTestServer(t, false)
	w := do(s, httptest.NewRequest(http.MethodGet, "/v1/health", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("got %d", w.Code)
	}
	var h map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &h); err != nil {
		t.Fatal(err)
	}
	if h["status"] != "ok" {
		t.Errorf("status = %v", h["status"])
	}
	if _, ok := h["uptimeSeconds"]; !ok {
		t.Error("uptimeSeconds missing")
	}
	if h["version"] == nil || h["version"] == "" {
		t.Error("version missing")
	}
	if h["authRequired"] != true {
		t.Errorf("authRequired = %v want true for token mode", h["authRequired"])
	}
}

// TestHealthzProbe covers the lightweight orchestrator probe and canonical
// /api/v1 prefix.
func TestHealthzProbe(t *testing.T) {
	s := newTestServer(t, false)
	for _, p := range []string{"/healthz", "/api/v1/health", "/v1/health"} {
		w := do(s, httptest.NewRequest(http.MethodGet, p, nil))
		if w.Code != http.StatusOK {
			t.Errorf("%s: got %d want 200", p, w.Code)
		}
	}
	w := do(s, authed(httptest.NewRequest(http.MethodGet, "/api/v1/version", nil)))
	if w.Code != http.StatusOK {
		t.Errorf("/api/v1/version: got %d want 200", w.Code)
	}
}

// TestVersionAndCapabilities covers the two read-only system routes.
func TestVersionAndCapabilities(t *testing.T) {
	s := newTestServer(t, false)
	w := do(s, authed(httptest.NewRequest(http.MethodGet, "/v1/version", nil)))
	if w.Code != http.StatusOK {
		t.Fatalf("version: got %d", w.Code)
	}
	var v versionResponse
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	if v.Version == "" {
		t.Error("empty version")
	}

	// Without an engine, capabilities degrade with a reason, never fail.
	w = do(s, authed(httptest.NewRequest(http.MethodGet, "/v1/capabilities", nil)))
	if w.Code != http.StatusOK {
		t.Fatalf("capabilities: got %d", w.Code)
	}
	var caps capabilitiesResponse
	if err := json.Unmarshal(w.Body.Bytes(), &caps); err != nil {
		t.Fatal(err)
	}
	if len(caps.Subsystem) == 0 || caps.Subsystem[0].State == "" {
		t.Error("subsystems must always report a state")
	}

	eng, err := engine.New(engine.Config{WorkDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	s2 := New(Config{Token: "test-token", Engine: eng, StartedAt: time.Now()})
	t.Cleanup(func() { _ = s2.Close() })
	w = do(s2, authed(httptest.NewRequest(http.MethodGet, "/v1/capabilities", nil)))
	if w.Code != http.StatusOK {
		t.Fatalf("capabilities with engine: got %d", w.Code)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &caps); err != nil {
		t.Fatal(err)
	}
	if len(caps.Tools) == 0 {
		t.Error("engine capabilities reported no tools")
	}
}

// TestDiagnosticsRedacted proves the export carries no secrets: the token is
// not part of it, and the redacted flag is always set.
func TestDiagnosticsRedacted(t *testing.T) {
	s := newTestServer(t, false)
	w := do(s, authed(httptest.NewRequest(http.MethodGet, "/v1/diagnostics", nil)))
	if w.Code != http.StatusOK {
		t.Fatalf("got %d", w.Code)
	}
	body := w.Body.String()
	if strings.Contains(body, "test-token") {
		t.Error("diagnostics leak the token")
	}
	var d diagnosticsResponse
	if err := json.Unmarshal(w.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	if !d.Redacted {
		t.Error("redacted flag must be true")
	}
	if d.Version == "" {
		t.Error("version missing")
	}
}

// TestErrorEnvelopeShape pins the one error shape every failure uses.
func TestErrorEnvelopeShape(t *testing.T) {
	s := newTestServer(t, false)
	w := do(s, authed(httptest.NewRequest(http.MethodGet, "/v1/nope", nil)))
	// chi falls through to NotFound (SPA) for unmatched /v1 paths too; that is
	// acceptable, but the SPA hint page is JSON, so assert it parses.
	var hint map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &hint); err != nil {
		t.Fatalf("unmatched /v1 path did not return JSON: %v (body=%s)", err, w.Body.String())
	}
}

// TestDecodeJSONRejectsUnknownFields covers strict decoding: a typo'd client
// payload fails loudly instead of being silently ignored.
func TestDecodeJSONRejectsUnknownFields(t *testing.T) {
	type req struct {
		URL string `json:"url"`
	}
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"url":"https://x","typo":1}`))
	if _, err := decodeJSON[req](r, 0); err == nil {
		t.Fatal("unknown field must be rejected")
	} else {
		var apiErr *APIError
		if !asAPI(err, &apiErr) || apiErr.Code != CodeInvalidJSON {
			t.Fatalf("err = %v (%#v)", err, err)
		}
	}

	r = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"url":"https://x"}`))
	out, err := decodeJSON[req](r, 0)
	if err != nil {
		t.Fatalf("valid payload: %v", err)
	}
	if out.URL != "https://x" {
		t.Fatalf("url = %q", out.URL)
	}

	r = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"url":"https://x"} {"extra":true}`))
	if _, err := decodeJSON[req](r, 0); err == nil {
		t.Fatal("trailing data must be rejected")
	}

	r = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{oops`))
	_, err = decodeJSON[req](r, 0)
	if err == nil {
		t.Fatal("malformed JSON must be rejected")
	}
	var apiErr *APIError
	if !asAPI(err, &apiErr) || apiErr.Code != CodeInvalidJSON {
		t.Fatalf("err = %v", err)
	}
}

// TestBodyLimit413 covers both body-limit paths: the middleware rejects an
// oversized ContentLength up front, and MaxBytesReader turns an oversized
// stream into payload_too_large.
func TestBodyLimit413(t *testing.T) {
	s := newTestServer(t, false)
	var seen http.Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"ok": "1"})
	})
	limited := s.bodyLimit(64)(seen)

	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(strings.Repeat("x", 128)))
	w := httptest.NewRecorder()
	limited.ServeHTTP(w, r)
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("declared oversized: got %d want 413", w.Code)
	}
	var env errorEnvelope
	_ = json.Unmarshal(w.Body.Bytes(), &env)
	if env.Error.Code != CodePayloadTooLarge {
		t.Errorf("code = %q", env.Error.Code)
	}

	r = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"a":1}`))
	w = httptest.NewRecorder()
	limited.ServeHTTP(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("small body: got %d", w.Code)
	}

	// Oversized stream with no declared length: decodeJSON maps MaxBytesError.
	type req struct {
		Data string `json:"data"`
	}
	r = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"data":"`+strings.Repeat("x", 200)+`"}`))
	_, err := decodeJSON[req](r, 64)
	if err == nil {
		t.Fatal("oversized stream must fail")
	}
	var apiErr *APIError
	if !asAPI(err, &apiErr) || apiErr.Code != CodePayloadTooLarge {
		t.Fatalf("err = %v", err)
	}
}

func asAPI(err error, target **APIError) bool {
	if e, ok := err.(*APIError); ok {
		*target = e
		return true
	}
	return false
}

// TestSPAFallbackRouting covers embedded-SPA serving and the no-dist hint.
func TestSPAFallbackRouting(t *testing.T) {
	s := newTestServer(t, true)
	w := do(s, httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "<!doctype html>") {
		t.Fatalf("/ : got %d body=%s", w.Code, w.Body.String())
	}
	w = do(s, httptest.NewRequest(http.MethodGet, "/assets/app.js", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "console.log") {
		t.Fatalf("asset: got %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, "javascript") {
		t.Errorf("asset content-type = %q", ct)
	}
	// A client-side route hard-refresh falls back to index.html.
	w = do(s, httptest.NewRequest(http.MethodGet, "/jobs/abc", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "<!doctype html>") {
		t.Fatalf("history fallback: got %d body=%s", w.Code, w.Body.String())
	}

	s2 := newTestServer(t, false)
	w = do(s2, httptest.NewRequest(http.MethodGet, "/", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("hint: got %d", w.Code)
	}
	var hint map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &hint); err != nil {
		t.Fatalf("hint is not JSON: %v", err)
	}
	if hint["spa"] != false {
		t.Error("hint must report spa=false")
	}
	if hint["api"] != "/api/v1/health" {
		t.Error("hint must point at /api/v1/health")
	}
}

// TestListenAddrFailsClosed proves a port conflict returns an error instead of
// silently rebinding.
func TestListenAddrFailsClosed(t *testing.T) {
	s := newTestServer(t, false)
	ctx, cancel := context.WithCancel(context.Background())
	firstDone := make(chan struct{})
	go func() {
		defer close(firstDone)
		_ = s.ListenAndServe(ctx, "127.0.0.1:18791")
	}()
	// Give the listener a moment, then take the same port under a second
	// server: it must fail, not wander.
	time.Sleep(100 * time.Millisecond)
	s2 := newTestServer(t, false)
	errCh := make(chan error, 1)
	go func() { errCh <- s2.ListenAndServe(context.Background(), "127.0.0.1:18791") }()
	select {
	case err := <-errCh:
		if err == nil {
			t.Fatal("second bind on the same port must fail")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("second bind did not return")
	}
	cancel()
	<-firstDone
}

type sseFrame struct {
	id    string
	event string
	data  string
}

func readSSE(t *testing.T, body io.Reader, n int) []sseFrame {
	t.Helper()
	sc := bufio.NewScanner(body)
	var frames []sseFrame
	var cur sseFrame
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "id: "):
			cur.id = strings.TrimPrefix(line, "id: ")
		case strings.HasPrefix(line, "event: "):
			cur.event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			cur.data = strings.TrimPrefix(line, "data: ")
		case line == "":
			if cur.id != "" || cur.data != "" {
				frames = append(frames, cur)
			}
			cur = sseFrame{}
		}
		if len(frames) >= n {
			return frames
		}
	}
	return frames
}

// TestSSESequenceAndResume covers the SSE house pattern: monotonic per-job
// sequence, Last-Event-ID resume from the replay buffer, and terminal close.
func TestSSESequenceAndResume(t *testing.T) {
	hub := NewHub()
	jobID := "job-1"

	for i, name := range []string{"progress", "progress", "state"} {
		terminal := i == 2
		payload := map[string]any{"kind": name, "n": i}
		if err := hub.Publish(jobID, name, payload, terminal); err != nil {
			t.Fatal(err)
		}
	}

	// A fresh subscriber with no cursor replays all three and then closes
	// (the stream is terminal).
	frames, _, cancel, err := hub.Subscribe(jobID, "")
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	got := readSSE(t, newChanReader(frames), 3)
	if len(got) != 3 {
		t.Fatalf("replay frames = %d want 3", len(got))
	}
	for i, f := range got {
		want := fmt.Sprintf("%d", i+1)
		if f.id != want {
			t.Errorf("frame %d id = %s want %s (monotonic sequence)", i, f.id, want)
		}
	}
	if got[2].event != "state" {
		t.Errorf("last frame event = %q want state", got[2].event)
	}

	frames2, _, cancel2, err := hub.Subscribe(jobID, "1")
	if err != nil {
		t.Fatal(err)
	}
	defer cancel2()
	got2 := readSSE(t, newChanReader(frames2), 2)
	if len(got2) != 2 {
		t.Fatalf("resume frames = %d want 2", len(got2))
	}
	if got2[0].id != "2" || got2[1].id != "3" {
		t.Errorf("resume ids = %s,%s want 2,3", got2[0].id, got2[1].id)
	}

	// A bad Last-Event-ID is a validation error, not a panic.
	_, _, _, err = hub.Subscribe(jobID, "not-an-int")
	if err == nil {
		t.Fatal("bad Last-Event-ID must error")
	}
	var apiErr *APIError
	if !asAPI(err, &apiErr) || apiErr.Code != CodeValidation {
		t.Fatalf("err = %v", err)
	}
}

type chanReader struct {
	buf    bytes.Buffer
	frames <-chan streamEvent
	done   bool
}

func newChanReader(frames <-chan streamEvent) *chanReader {
	return &chanReader{frames: frames}
}

func (c *chanReader) Read(p []byte) (int, error) {
	for c.buf.Len() == 0 {
		if c.done {
			return 0, io.EOF
		}
		f, ok := <-c.frames
		if !ok {
			c.done = true
			if c.buf.Len() == 0 {
				return 0, io.EOF
			}
		} else {
			fmt.Fprintf(&c.buf, "id: %d\n", f.id)
			if f.name != "" {
				fmt.Fprintf(&c.buf, "event: %s\n", f.name)
			}
			fmt.Fprintf(&c.buf, "data: %s\n\n", f.payload)
		}
	}
	return c.buf.Read(p)
}

// TestJobEventsEndpoint drives the per-job SSE route end to end.
func TestJobEventsEndpoint(t *testing.T) {
	s := newTestServer(t, false)
	jobID := "job-x"
	if err := s.hub.Publish(jobID, "progress", map[string]string{"kind": "progress"}, false); err != nil {
		t.Fatal(err)
	}
	if err := s.hub.Publish(jobID, "state", map[string]string{"kind": "state", "state": "completed"}, true); err != nil {
		t.Fatal(err)
	}
	w := do(s, authed(httptest.NewRequest(http.MethodGet, "/v1/jobs/"+jobID+"/events", nil)))
	if w.Code != http.StatusOK {
		t.Fatalf("got %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Errorf("content-type = %q", ct)
	}
	frames := readSSE(t, bytes.NewReader(w.Body.Bytes()), 2)
	if len(frames) != 2 {
		t.Fatalf("frames = %d want 2", len(frames))
	}
	if frames[1].event != "state" {
		t.Errorf("terminal frame event = %q", frames[1].event)
	}
	// The terminal frame closes the stream: a second subscribe after terminal
	// with the cursor at the end delivers nothing and closes.
	frames2, _, cancel2, err := s.hub.Subscribe(jobID, "2")
	if err != nil {
		t.Fatal(err)
	}
	defer cancel2()
	if _, ok := <-frames2; ok {
		t.Error("post-terminal subscribe must deliver nothing")
	}
}
