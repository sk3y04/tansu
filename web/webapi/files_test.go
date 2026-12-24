package webapi

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sk3y04/tansu/engine"
	"github.com/sk3y04/tansu/internal/config"
)

type engineFactory struct {
	mu    sync.Mutex
	cfgs  []engine.Config
	inner *fakeEngine
}

func (f *engineFactory) New(cfg engine.Config) (Engine, error) {
	f.mu.Lock()
	f.cfgs = append(f.cfgs, cfg)
	f.mu.Unlock()
	return f.inner, nil
}

func (f *engineFactory) configs() []engine.Config {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]engine.Config(nil), f.cfgs...)
}

func newFolderTestServer(t *testing.T) (*Server, *engineFactory, string) {
	t.Helper()
	return newFolderTestServerWithRoots(t, nil)
}

func newFolderTestServerWithRoots(t *testing.T, roots map[string]string) (*Server, *engineFactory, string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("TANSU_SESSION_DIR", filepath.Join(dir, "sessions"))
	t.Setenv("TANSU_HISTORY_FILE", filepath.Join(dir, "history.json"))
	outDir := filepath.Join(dir, "downloads")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	fe := &fakeEngine{}
	factory := &engineFactory{inner: fe}
	s := New(Config{
		Token:         "test-token",
		Engine:        fe,
		NewEngine:     factory.New,
		SessionConfig: config.Config{OutputDir: outDir, Quality: "best", Concurrency: 2},
		DownloadRoots: roots,
		StateDir:      filepath.Join(dir, "state"),
		StartedAt:     time.Now(),
	})
	t.Cleanup(func() { _ = s.Close() })
	return s, factory, outDir
}

func TestNamedDownloadRootsEndpoint(t *testing.T) {
	extra := filepath.Join(t.TempDir(), "movies")
	s, factory, outDir := newFolderTestServerWithRoots(t, map[string]string{"media": extra})

	w := get(s, "/v1/files/roots")
	if w.Code != http.StatusOK {
		t.Fatalf("roots: got %d body=%s", w.Code, w.Body.String())
	}
	roots := decode[fileRootListDTO](t, w)
	if len(roots.Roots) != 2 || roots.Roots[0].ID != fileRootDownloads || !roots.Roots[0].Default || roots.Roots[1].ID != "media" {
		t.Fatalf("roots = %+v", roots.Roots)
	}
	if strings.Contains(w.Body.String(), extra) || strings.Contains(w.Body.String(), outDir) {
		t.Errorf("roots response leaks raw path: %s", w.Body.String())
	}

	w = get(s, "/v1/files?root=media")
	if w.Code != http.StatusOK {
		t.Fatalf("list media root: got %d body=%s", w.Code, w.Body.String())
	}
	listing := decode[fileListingDTO](t, w)
	if listing.Root != "media" || len(listing.Entries) != 0 {
		t.Fatalf("media listing = %+v", listing)
	}
	if w := get(s, "/v1/files?root=missing"); w.Code != http.StatusNotFound {
		t.Errorf("unknown root: got %d want 404", w.Code)
	}

	w = post(s, "/v1/files/folders", `{"parent":"media","name":"clips"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("create in media: got %d body=%s", w.Code, w.Body.String())
	}
	clips := decode[fileEntryDTO](t, w)
	if _, err := os.Stat(filepath.Join(extra, "clips")); err != nil {
		t.Fatalf("clips not created under named root: %v", err)
	}
	listing = decode[fileListingDTO](t, get(s, "/v1/files?root=media"))
	if len(listing.Entries) != 1 || listing.Entries[0].ID != clips.ID || !listing.Entries[0].IsDir {
		t.Fatalf("media listing after create = %+v", listing.Entries)
	}

	w = post(s, "/v1/jobs", `{"urls":["https://example.com/v"],"session":"media-session","folderId":"media"}`)
	if w.Code != http.StatusAccepted {
		t.Fatalf("media job: got %d body=%s", w.Code, w.Body.String())
	}
	ref := decode[jobRefDTO](t, w)
	waitFor(t, 5*time.Second, func() bool {
		j, ok := s.jobs.get(ref.JobID)
		return ok && j.currentStatus().terminal()
	})
	cfgs := factory.configs()
	if len(cfgs) != 1 || cfgs[0].WorkDir != extra {
		t.Fatalf("engine configs = %+v, want WorkDir %q", cfgs, extra)
	}
}

func TestCreateFolderEndpoint(t *testing.T) {
	s, _, outDir := newFolderTestServer(t)

	w := post(s, "/v1/files/folders", `{"name":"movies"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("create folder: got %d body=%s", w.Code, w.Body.String())
	}
	movies := decode[fileEntryDTO](t, w)
	if movies.Name != "movies" || !movies.IsDir || movies.ID == "" {
		t.Fatalf("folder = %+v", movies)
	}
	if strings.Contains(w.Body.String(), outDir) {
		t.Errorf("response leaks raw path: %s", w.Body.String())
	}
	if _, err := os.Stat(filepath.Join(outDir, "movies")); err != nil {
		t.Fatalf("folder not created under root: %v", err)
	}

	w = post(s, "/v1/files/folders", `{"parent":"`+movies.ID+`","name":"clips"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("create child: got %d body=%s", w.Code, w.Body.String())
	}
	clips := decode[fileEntryDTO](t, w)
	if clips.Name != "clips" || !clips.IsDir {
		t.Fatalf("child = %+v", clips)
	}
	if _, err := os.Stat(filepath.Join(outDir, "movies", "clips")); err != nil {
		t.Fatalf("child not created: %v", err)
	}

	if w := post(s, "/v1/files/folders", `{"name":"movies"}`); w.Code != http.StatusConflict {
		t.Errorf("duplicate folder: got %d want 409 body=%s", w.Code, w.Body.String())
	}
	for _, body := range []string{
		`{"name":""}`,
		`{"name":"../escape"}`,
		`{"name":"a/b"}`,
		`{"name":".hidden"}`,
		`{"parent":"bogus","name":"x"}`,
		`{"name":"x","typo":1}`,
	} {
		if w := post(s, "/v1/files/folders", body); w.Code != http.StatusBadRequest {
			t.Errorf("body %s: got %d want 400", body, w.Code)
		}
	}
}

func TestJobUsesSelectedFolder(t *testing.T) {
	s, factory, outDir := newFolderTestServer(t)

	w := post(s, "/v1/files/folders", `{"name":"movies"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("create folder: got %d body=%s", w.Code, w.Body.String())
	}
	movies := decode[fileEntryDTO](t, w)

	// A job without a folderId keeps using the shared root engine.
	w = post(s, "/v1/jobs", `{"urls":["https://example.com/root"],"session":"root-session"}`)
	if w.Code != http.StatusAccepted {
		t.Fatalf("root job: got %d body=%s", w.Code, w.Body.String())
	}
	rootRef := decode[jobRefDTO](t, w)
	waitFor(t, 5*time.Second, func() bool {
		j, ok := s.jobs.get(rootRef.JobID)
		return ok && j.currentStatus().terminal()
	})
	if cfgs := factory.configs(); len(cfgs) != 0 {
		t.Errorf("root job built per-job engines: %+v", cfgs)
	}

	w = post(s, "/v1/jobs", `{"urls":["https://example.com/v"],"session":"folder-session","folderId":"`+movies.ID+`"}`)
	if w.Code != http.StatusAccepted {
		t.Fatalf("folder job: got %d body=%s", w.Code, w.Body.String())
	}
	ref := decode[jobRefDTO](t, w)
	waitFor(t, 5*time.Second, func() bool {
		j, ok := s.jobs.get(ref.JobID)
		return ok && j.currentStatus().terminal()
	})
	job := decode[JobDTO](t, get(s, "/v1/jobs/"+ref.JobID))
	if job.Status != JobCompleted {
		t.Fatalf("job status = %s (%+v)", job.Status, job.Error)
	}
	cfgs := factory.configs()
	if len(cfgs) != 1 {
		t.Fatalf("per-job engines = %d, want 1", len(cfgs))
	}
	wantDir := filepath.Join(outDir, "movies")
	if cfgs[0].WorkDir != wantDir {
		t.Errorf("engine WorkDir = %q, want %q", cfgs[0].WorkDir, wantDir)
	}
	if cfgs[0].IsolatedWorkspace {
		t.Error("per-job engine must write directly into the selected folder")
	}

	// Invalid folder ids fail synchronously without creating a job.
	filePath := filepath.Join(outDir, "file.txt")
	if err := os.WriteFile(filePath, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	listing := decode[fileListingDTO](t, get(s, "/v1/files"))
	var fileID string
	for _, entry := range listing.Entries {
		if entry.Name == "file.txt" {
			fileID = entry.ID
		}
	}
	for _, folderID := range []string{"not-a-folder", fileID, "downloads:"} {
		body := `{"urls":["https://example.com/x"],"session":"bad-session","folderId":"` + folderID + `"}`
		if w := post(s, "/v1/jobs", body); w.Code != http.StatusBadRequest {
			t.Errorf("folderId %q: got %d want 400 body=%s", folderID, w.Code, w.Body.String())
		}
	}
}
