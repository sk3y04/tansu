package webapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sk3y04/provenance-engine/engine"
	"github.com/sk3y04/provenance-engine/internal/config"
	"github.com/sk3y04/provenance-engine/internal/encode"
	"github.com/sk3y04/provenance-engine/internal/version"
)

func patch(s *Server, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPatch, path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer test-token")
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.Router().ServeHTTP(w, r)
	return w
}

func TestEncodeBackends(t *testing.T) {
	s, _, _ := newLibTestServer(t)
	w := get(s, "/v1/encode/backends")
	if w.Code != http.StatusOK {
		t.Fatalf("backends: got %d", w.Code)
	}
	var body struct {
		Backends []encodeBackendDTO `json:"backends"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Backends) != 4 {
		t.Fatalf("backends = %+v", body.Backends)
	}
	names := map[string]bool{}
	for _, b := range body.Backends {
		names[b.Name] = true
	}
	for _, want := range []string{"qsv", "amf", "nvenc", "x264"} {
		if !names[want] {
			t.Errorf("missing backend %q", want)
		}
	}
}

func TestEncodeDryRun(t *testing.T) {
	s, outDir, _ := newLibTestServer(t)
	if err := os.WriteFile(filepath.Join(outDir, "clip.mp4"), []byte("vid"), 0o644); err != nil {
		t.Fatal(err)
	}
	l := decode[fileListingDTO](t, get(s, "/v1/files"))
	var id string
	for _, e := range l.Entries {
		if e.Name == "clip.mp4" {
			id = e.ID
		}
	}
	if id == "" {
		t.Fatal("clip.mp4 not listed")
	}
	caps, err := encode.ProbeCapabilities(context.Background())
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	body := fmt.Sprintf(`{"source":%q,"encoder":"auto","dryRun":true}`, id)
	w := post(s, "/v1/encode/jobs", body)
	if len(caps.Encoders) > 0 {
		if w.Code != http.StatusAccepted {
			t.Fatalf("dry-run: got %d body=%s", w.Code, w.Body.String())
		}
		ref := decode[encodeJobRefDTO](t, w)
		if !ref.DryRun {
			t.Errorf("dryRun = false")
		}
		if len(ref.Commands) == 0 {
			t.Errorf("dry-run returned no commands")
		}
		// A dry run never registers a job.
		list := decode[encodeJobListDTO](t, get(s, "/v1/encode/jobs"))
		if len(list.Jobs) != 0 {
			t.Errorf("dry-run registered a job: %+v", list.Jobs)
		}
	} else {
		// No hardware AV1 encoder: the dry run surfaces the resolver error.
		if w.Code != http.StatusBadRequest {
			t.Errorf("no-encoder dry-run: got %d want 400", w.Code)
		}
	}
}

func TestSettingsPatch(t *testing.T) {
	s, _, _ := newLibTestServer(t)
	// unknown key -> validation (not invalid_json).
	w := patch(s, "/v1/settings", `{"quality":"best","bogus":1}`)
	if w.Code != http.StatusBadRequest {
		t.Errorf("unknown key: got %d want 400", w.Code)
	} else if !strings.Contains(w.Body.String(), "validation") {
		t.Errorf("unknown key code = %s", w.Body.String())
	}
	// invalid value -> 422.
	w = patch(s, "/v1/settings", `{"quality":"ultra"}`)
	if w.Code != http.StatusUnprocessableEntity {
		t.Errorf("bad quality: got %d want 422", w.Code)
	}
	w = patch(s, "/v1/settings", `{"concurrency":0}`)
	if w.Code != http.StatusUnprocessableEntity {
		t.Errorf("bad concurrency: got %d want 422", w.Code)
	}
	// valid patch -> 200 + applied.
	w = patch(s, "/v1/settings", `{"quality":"720","concurrency":4,"writeSubs":true}`)
	if w.Code != http.StatusOK {
		t.Fatalf("valid patch: got %d body=%s", w.Code, w.Body.String())
	}
	dto := decode[settingsDTO](t, w)
	if dto.Quality != "720" || dto.Concurrency != 4 || !dto.WriteSubs {
		t.Errorf("patched = %+v", dto)
	}
	// GET reflects the patch.
	got := decode[settingsDTO](t, get(s, "/v1/settings"))
	if got.Quality != "720" {
		t.Errorf("GET after patch quality = %q", got.Quality)
	}
	// malformed JSON -> invalid_json.
	w = patch(s, "/v1/settings", `{not json}`)
	if w.Code != http.StatusBadRequest {
		t.Errorf("malformed: got %d want 400", w.Code)
	}
}

func TestCookieCRUD(t *testing.T) {
	s, _, _ := newLibTestServer(t)
	cookiePath := filepath.Join(t.TempDir(), "cookies.txt")
	s.cfg.SessionConfig.CookiesFile = cookiePath

	// empty jar.
	jar := decode[cookieJarDTO](t, get(s, "/v1/cookies"))
	if jar.Total != 0 || len(jar.Domains) != 0 {
		t.Errorf("empty jar = %+v", jar)
	}
	// set a cookie.
	w := post(s, "/v1/cookies", fmt.Sprintf(`{"domain":".youtube.com","name":"SID","value":%q,"path":"/","expires":"2030-01-01T00:00:00Z"}`, "cv123"))
	if w.Code != http.StatusCreated {
		t.Fatalf("set cookie: got %d body=%s", w.Code, w.Body.String())
	}
	jar = decode[cookieJarDTO](t, w)
	if jar.Total != 1 {
		t.Errorf("jar after set = %+v", jar)
	}
	// the value is write-only: never in any GET response.
	body := get(s, "/v1/cookies").Body.String()
	if strings.Contains(body, "cv123") {
		t.Errorf("cookie value leaked: %s", body)
	}
	if !strings.Contains(body, "SID") || !strings.Contains(body, ".youtube.com") {
		t.Errorf("cookie names/domain missing: %s", body)
	}
	// the file holds the value (Netscape format).
	onDisk, err := os.ReadFile(cookiePath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(onDisk), "cv123") {
		t.Errorf("cookie file missing the value: %s", onDisk)
	}
	// delete one cookie.
	w = del(s, "/v1/cookies?domain=.youtube.com&name=SID")
	if w.Code != http.StatusOK {
		t.Errorf("delete cookie: got %d", w.Code)
	}
	jar = decode[cookieJarDTO](t, w)
	if jar.Total != 0 {
		t.Errorf("jar after delete = %+v", jar)
	}
	// delete a missing cookie -> 404.
	w = del(s, "/v1/cookies?domain=.example.com&name=nope")
	if w.Code != http.StatusNotFound {
		t.Errorf("delete missing: got %d want 404", w.Code)
	}
}

func TestDoctor(t *testing.T) {
	s, _, _ := newLibTestServer(t)
	w := post(s, "/v1/doctor", "")
	if w.Code != http.StatusOK {
		t.Fatalf("doctor: got %d body=%s", w.Code, w.Body.String())
	}
	rep := decode[doctorReportDTO](t, w)
	if len(rep.Checks) == 0 {
		t.Fatal("doctor returned no checks")
	}
	for _, c := range rep.Checks {
		if c.Name == "" {
			t.Errorf("check without a name: %+v", c)
		}
		switch c.Status {
		case "ok", "warning", "fail", "skipped":
		default:
			t.Errorf("check %q has non-contract status %q", c.Name, c.Status)
		}
	}
}

func TestUpdateCheck(t *testing.T) {
	s, _, _ := newLibTestServer(t)
	current := strings.TrimPrefix(version.Version, "v")

	// A newer release.
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"tag_name":"v99.0.0"}`))
	}))
	defer fake.Close()
	s.updateCheckEndpoint = fake.URL
	dto := decode[updateCheckDTO](t, post(s, "/v1/update-check", ""))
	if dto.State != "update_available" || dto.Latest != "99.0.0" || dto.Current != current {
		t.Errorf("update_available = %+v", dto)
	}

	// Up to date.
	fake2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"tag_name":"v%s"}`, current)
	}))
	defer fake2.Close()
	s.updateCheckEndpoint = fake2.URL
	dto = decode[updateCheckDTO](t, post(s, "/v1/update-check", ""))
	if dto.State != "up_to_date" {
		t.Errorf("up_to_date = %+v", dto)
	}

	// A failed lookup is check_failed, never a 5xx.
	s.updateCheckEndpoint = "http://127.0.0.1:1/nope"
	dto = decode[updateCheckDTO](t, post(s, "/v1/update-check", ""))
	if dto.State != "check_failed" {
		t.Errorf("check_failed = %+v", dto)
	}
}

// capsCountingEngine wraps fakeEngine and counts Capabilities calls so a test
// can prove handleInstall re-probed the SERVER engine — the instance job paths
// read — and not only extractor.Default().
type capsCountingEngine struct {
	*fakeEngine
	caps int
}

func (c *capsCountingEngine) Capabilities(ctx context.Context) []engine.ToolStatus {
	c.caps++
	return c.fakeEngine.Capabilities(ctx)
}

// TestInstallReprobesServerEngine covers the serve regression where
// /v1/install re-probed extractor.Default() — a Deps instance the serve
// engine never consults — so the engine stayed on its process-start report
// and every Resolve after a successful install failed with a stale
// "yt-dlp is not available". The handler must re-probe the engine it serves.
func TestInstallReprobesServerEngine(t *testing.T) {
	dir := t.TempDir()
	outDir := filepath.Join(dir, "downloads")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cce := &capsCountingEngine{fakeEngine: &fakeEngine{}}
	s := New(Config{
		Token:         "test-token",
		Engine:        cce,
		NewEngine:     func(cfg engine.Config) (Engine, error) { return cce, nil },
		SessionConfig: config.Config{OutputDir: outDir, Quality: "best"},
		VaultRoot:     filepath.Join(dir, "vault"),
		StartedAt:     time.Now(),
	})

	w := post(s, "/v1/install", "")
	if w.Code != http.StatusOK {
		t.Fatalf("install: got %d: %s", w.Code, w.Body.String())
	}
	if cce.caps < 1 {
		t.Fatal("handleInstall did not re-probe the server engine")
	}
	body := w.Body.String()
	for _, want := range []string{"event: output", "yt-dlp", "ffmpeg"} {
		if !strings.Contains(body, want) {
			t.Errorf("install stream missing %q:\n%s", want, body)
		}
	}
	// The stream always ends with exactly one terminal event; which one
	// depends on whether EnsureInstalled could reach the network.
	if !strings.Contains(body, "event: done") && !strings.Contains(body, "event: error") {
		t.Errorf("install stream missing terminal event:\n%s", body)
	}
}
