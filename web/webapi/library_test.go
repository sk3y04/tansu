package webapi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sk3y04/provenance-engine/engine"
	"github.com/sk3y04/provenance-engine/internal/archive"
	"github.com/sk3y04/provenance-engine/internal/catalog"
	"github.com/sk3y04/provenance-engine/internal/collection"
	"github.com/sk3y04/provenance-engine/internal/config"
	"github.com/sk3y04/provenance-engine/internal/extractor"
	"github.com/sk3y04/provenance-engine/internal/manifest"
	"github.com/sk3y04/provenance-engine/internal/watch"
)

// TestMain ensures the tools the library E2E suite downloads through the real
// yt-dlp dispatcher path are present, then refreshes the shared default Deps so
// its probe — taken at package init, before any install — sees them. A failure
// here is logged, not fatal: only the tool-dependent tests need the tools, and
// they fail honestly if a tool is truly missing (no skips).
func TestMain(m *testing.M) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if err := extractor.EnsureInstalled(ctx); err != nil {
		fmt.Fprintf(os.Stderr, "webapi TestMain: ensure tools: %v\n", err)
	}
	extractor.Default().Probe("")
	os.Exit(m.Run())
}

// newLibTestServer builds a server with isolated collection/watch/session/
// history stores plus a temp vault and output dir, and returns it with the
// capture root and vault root.
func newLibTestServer(t *testing.T) (*Server, string, string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("PROVENANCE_COLLECTION_FILE", filepath.Join(dir, "collections.json"))
	t.Setenv("PROVENANCE_WATCH_FILE", filepath.Join(dir, "watch.json"))
	t.Setenv("PROVENANCE_SESSION_DIR", filepath.Join(dir, "sessions"))
	t.Setenv("PROVENANCE_HISTORY_FILE", filepath.Join(dir, "history.json"))
	outDir := filepath.Join(dir, "downloads")
	vaultRoot := filepath.Join(dir, "vault")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	fe := &fakeEngine{}
	s := New(Config{
		Token:                "test-token",
		Engine:               fe,
		NewEngine:            func(cfg engine.Config) (Engine, error) { return fe, nil },
		SessionConfig:        config.Config{OutputDir: outDir, Quality: "best", Concurrency: 2},
		VaultRoot:            vaultRoot,
		ArchiveCollection:    "default",
		SoulseekSettingsPath: filepath.Join(dir, "soulseek-settings.json"),
		StateDir:             filepath.Join(dir, "state"),
		StartedAt:            time.Now(),
	})
	return s, outDir, vaultRoot
}

// startMediaServer serves junk .mp4 bytes over HTTP. yt-dlp's generic extractor
// downloads any bytes named .mp4, so no real media encoding is required and the
// suite stays hermetic (loopback only).
func startMediaServer(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	srv := httptest.NewServer(http.FileServer(http.Dir(dir)))
	t.Cleanup(srv.Close)
	return srv.URL
}

// recordTestCapture writes one artifact and records a capture manifest for it,
// returning the run manifest path. It mirrors what a real download+record does,
// without needing yt-dlp.
func recordTestCapture(t *testing.T, s *Server, url, filename, content string) string {
	t.Helper()
	outDir := s.captureRoot
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outDir, filename), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := s.libraryConfig()
	item := manifest.Item{URL: url, Filename: filename, Title: "fixture", Kind: "video", Source: "generic", ID: "fx1"}
	runPath, _, err := collection.RecordCaptures(outDir, url, "generic", cfg, "test-session", map[string]manifest.Item{url: item})
	if err != nil {
		t.Fatalf("record capture: %v", err)
	}
	return runPath
}

// ingestTestCapture records a capture and ingests it into the vault, producing a
// durable revision + blobs.
func ingestTestCapture(t *testing.T, s *Server, url, filename, content string) string {
	t.Helper()
	runPath := recordTestCapture(t, s, url, filename, content)
	if err := s.ingestRuns(context.Background(), s.captureRoot, []string{runPath}, archive.Source{URL: url, Kind: archive.SourceURL, Reference: url}); err != nil {
		t.Fatalf("ingest: %v", err)
	}
	return runPath
}

// ---------------------------------------------------------------------------
// Collections
// ---------------------------------------------------------------------------

func TestCollectionCRUD(t *testing.T) {
	s, _, _ := newLibTestServer(t)

	w := post(s, "/v1/collections", `{"name":"feed","url":"https://example.com/feed"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("add: got %d body=%s", w.Code, w.Body.String())
	}
	dto := decode[collectionDTO](t, w)
	if dto.Name != "feed" || dto.URL != "https://example.com/feed" {
		t.Errorf("created = %+v", dto)
	}
	// site was classified from the URL (example.com → generic/host).
	w = get(s, "/v1/collections")
	list := decode[collectionListDTO](t, w)
	if len(list.Collections) != 1 || list.Collections[0].Name != "feed" {
		t.Fatalf("list = %+v", list.Collections)
	}
	// validation: missing fields.
	w = post(s, "/v1/collections", `{"name":"x"}`)
	if w.Code != http.StatusBadRequest {
		t.Errorf("missing url: got %d want 400", w.Code)
	}
	// delete → 204, then 404.
	w = del(s, "/v1/collections/feed")
	if w.Code != http.StatusNoContent {
		t.Errorf("delete: got %d", w.Code)
	}
	w = del(s, "/v1/collections/feed")
	if w.Code != http.StatusNotFound {
		t.Errorf("delete missing: got %d want 404", w.Code)
	}
	w = get(s, "/v1/collections")
	list = decode[collectionListDTO](t, w)
	if len(list.Collections) != 0 {
		t.Errorf("list after delete = %+v", list.Collections)
	}
}

func TestCollectionSyncE2E(t *testing.T) {
	s, _, _ := newLibTestServer(t)
	base := startMediaServer(t, map[string]string{"clip.mp4": "hermetic-bytes"})
	url := base + "/clip.mp4"

	if w := post(s, "/v1/collections", `{"name":"feed","url":"`+url+`"}`); w.Code != http.StatusCreated {
		t.Fatalf("add: got %d body=%s", w.Code, w.Body.String())
	}
	// First sync downloads the single item.
	w := post(s, "/v1/collections/feed/sync", "")
	if w.Code != http.StatusAccepted {
		t.Fatalf("sync: got %d body=%s", w.Code, w.Body.String())
	}
	ref := decode[jobRefDTO](t, w)
	if !strings.HasPrefix(ref.JobID, "lib-sync-") {
		t.Errorf("task id = %q, want lib-sync- prefix", ref.JobID)
	}
	waitFor(t, 60*time.Second, func() bool {
		c, err := collection.Get("feed")
		return err == nil && c.LastResult != nil && c.LastResult.New == 1
	})
	c, _ := collection.Get("feed")
	if c.LastResult == nil || c.LastResult.New != 1 || c.LastResult.Failed != 0 {
		t.Fatalf("first sync = %+v, want 1 new / 0 failed", c.LastResult)
	}
	if len(c.SeenIDs) != 1 {
		t.Errorf("seen ids = %v, want 1 persisted", c.SeenIDs)
	}
	// The artifact landed under the capture root and a run manifest was recorded.
	if _, err := os.Stat(filepath.Join(s.captureRoot, "clip.mp4")); err != nil {
		t.Errorf("artifact not recorded: %v", err)
	}
	runs, err := manifest.ListRunManifests(s.captureRoot)
	if err != nil || len(runs) != 1 {
		t.Errorf("run manifests = %v err=%v", runs, err)
	}

	// Second sync: the item is already seen → nothing new. A no-op sync returns
	// early without rewriting LastResult, so the proof is the task's own terminal
	// summary (0 done / 1 skipped) plus the unchanged seen ids.
	w = post(s, "/v1/collections/feed/sync", "")
	if w.Code != http.StatusAccepted {
		t.Fatalf("second sync: got %d", w.Code)
	}
	ref2 := decode[jobRefDTO](t, w)
	body2 := get(s, "/v1/jobs/"+ref2.JobID+"/events").Body.String()
	if !strings.Contains(body2, `"done":0`) || !strings.Contains(body2, `"skipped":1`) {
		t.Errorf("second sync summary = %s", body2)
	}
	c, _ = collection.Get("feed")
	if len(c.SeenIDs) != 1 {
		t.Errorf("seen ids after second sync = %v, want still 1", c.SeenIDs)
	}

	// The first task streamed progress and a terminal summary.
	w = get(s, "/v1/jobs/"+ref.JobID+"/events")
	if w.Code != http.StatusOK {
		t.Fatalf("sse: got %d", w.Code)
	}
	body := w.Body.String()
	if !strings.Contains(body, "stage_changed") {
		t.Errorf("task stream missing stage_changed: %s", body)
	}
	if !strings.Contains(body, `"state":"completed"`) && !strings.Contains(body, "completed") {
		t.Errorf("task stream missing terminal state: %s", body)
	}
}

func TestCollectionSyncUnknownIs404(t *testing.T) {
	s, _, _ := newLibTestServer(t)
	w := post(s, "/v1/collections/nope/sync", "")
	if w.Code != http.StatusNotFound {
		t.Errorf("sync unknown: got %d want 404", w.Code)
	}
}

// ---------------------------------------------------------------------------
// Watches
// ---------------------------------------------------------------------------

func TestWatchCRUD(t *testing.T) {
	s, _, _ := newLibTestServer(t)
	w := post(s, "/v1/watches", `{"name":"w","url":"https://example.com/w"}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("add: got %d body=%s", w.Code, w.Body.String())
	}
	dto := decode[watchDTO](t, w)
	if dto.Name != "w" || dto.URL != "https://example.com/w" {
		t.Errorf("created = %+v", dto)
	}
	w = get(s, "/v1/watches")
	list := decode[watchListDTO](t, w)
	if len(list.Watches) != 1 {
		t.Fatalf("list = %+v", list.Watches)
	}
	w = del(s, "/v1/watches/w")
	if w.Code != http.StatusNoContent {
		t.Errorf("delete: got %d", w.Code)
	}
	w = del(s, "/v1/watches/w")
	if w.Code != http.StatusNotFound {
		t.Errorf("delete missing: got %d want 404", w.Code)
	}
}

func TestWatchRunE2E(t *testing.T) {
	s, _, _ := newLibTestServer(t)
	base := startMediaServer(t, map[string]string{"clip.mp4": "hermetic-bytes"})
	url := base + "/clip.mp4"
	if w := post(s, "/v1/watches", `{"name":"w","url":"`+url+`"}`); w.Code != http.StatusCreated {
		t.Fatalf("add: got %d", w.Code)
	}
	w := post(s, "/v1/watches/w/run", "")
	if w.Code != http.StatusAccepted {
		t.Fatalf("run: got %d body=%s", w.Code, w.Body.String())
	}
	ref := decode[jobRefDTO](t, w)
	if !strings.HasPrefix(ref.JobID, "lib-watchrun-") {
		t.Errorf("task id = %q", ref.JobID)
	}
	waitFor(t, 60*time.Second, func() bool {
		sub, err := watch.Get("w")
		return err == nil && sub.LastRunStatus == "success"
	})
	sub, _ := watch.Get("w")
	if sub.LastRunStatus != "success" {
		t.Errorf("watch status = %q", sub.LastRunStatus)
	}
	if sub.LastRunDuration < 0 {
		t.Errorf("duration = %d", sub.LastRunDuration)
	}
	// The watch streamed a terminal summary.
	w = get(s, "/v1/jobs/"+ref.JobID+"/events")
	if !strings.Contains(w.Body.String(), "summary") {
		t.Errorf("watch stream missing summary: %s", w.Body.String())
	}
}

func TestWatchRunUnknownIs404(t *testing.T) {
	s, _, _ := newLibTestServer(t)
	w := post(s, "/v1/watches/nope/run", "")
	if w.Code != http.StatusNotFound {
		t.Errorf("run unknown: got %d want 404", w.Code)
	}
}

// ---------------------------------------------------------------------------
// Archive
// ---------------------------------------------------------------------------

func TestArchiveURLValidation(t *testing.T) {
	s, _, _ := newLibTestServer(t)
	w := post(s, "/v1/archive/url", `{"url":""}`)
	if w.Code != http.StatusBadRequest {
		t.Errorf("empty url: got %d want 400", w.Code)
	}
	w = post(s, "/v1/archive/url", `{"url":"https://example.com/v","quality":"4k"}`)
	if w.Code != http.StatusBadRequest {
		t.Errorf("bad quality: got %d want 400", w.Code)
	}
	w = post(s, "/v1/archive/url", `{"url":"https://example.com/v","typo":1}`)
	if w.Code != http.StatusBadRequest {
		t.Errorf("unknown field: got %d want 400", w.Code)
	}
}

func TestArchiveURLE2E(t *testing.T) {
	s, _, vaultRoot := newLibTestServer(t)
	base := startMediaServer(t, map[string]string{"clip.mp4": "hermetic-bytes"})
	url := base + "/clip.mp4"

	w := post(s, "/v1/archive/url", `{"url":"`+url+`"}`)
	if w.Code != http.StatusAccepted {
		t.Fatalf("archive: got %d body=%s", w.Code, w.Body.String())
	}
	ref := decode[jobRefDTO](t, w)
	if !strings.HasPrefix(ref.JobID, "lib-archiveurl-") {
		t.Errorf("task id = %q", ref.JobID)
	}
	// The capture lands in the vault browse and a revision is ingested. Both
	// happen in the same task but at different instants (RecordCaptures writes
	// the manifest, ingestRuns writes the revision), so wait for both.
	waitFor(t, 60*time.Second, func() bool {
		w := get(s, "/v1/vault")
		if w.Code != http.StatusOK {
			return false
		}
		if len(decode[vaultOverviewDTO](t, w).Captures) < 1 {
			return false
		}
		revs, rerr := catalogListRevisions(vaultRoot)
		return rerr == nil && len(revs) >= 1
	})
	ov := decode[vaultOverviewDTO](t, get(s, "/v1/vault"))
	if len(ov.Captures) != 1 || ov.TotalBytes <= 0 {
		t.Errorf("vault overview = %+v", ov)
	}
	// A revision was ingested into the vault.
	revs, err := catalogListRevisions(vaultRoot)
	if err != nil || len(revs) == 0 {
		t.Errorf("revisions = %v err=%v", revs, err)
	}
	// The task streamed a terminal summary.
	w = get(s, "/v1/jobs/"+ref.JobID+"/events")
	if !strings.Contains(w.Body.String(), "summary") {
		t.Errorf("archive stream missing summary: %s", w.Body.String())
	}
}

func TestArchiveImport(t *testing.T) {
	s, outDir, vaultRoot := newLibTestServer(t)
	url := "https://example.com/imported"
	recordTestCapture(t, s, url, "clip.mp4", "imported-bytes")

	// Import by the registered root name.
	w := post(s, "/v1/archive/import", `{"source":"downloads"}`)
	if w.Code != http.StatusAccepted {
		t.Fatalf("import: got %d body=%s", w.Code, w.Body.String())
	}
	ref := decode[jobRefDTO](t, w)
	if !strings.HasPrefix(ref.JobID, "lib-import-") {
		t.Errorf("task id = %q", ref.JobID)
	}
	waitFor(t, 30*time.Second, func() bool {
		revs, err := catalogListRevisions(vaultRoot)
		return err == nil && len(revs) >= 1
	})
	revs, _ := catalogListRevisions(vaultRoot)
	if len(revs) == 0 {
		t.Errorf("no revisions after import")
	}
	_ = outDir

	// Unknown source → 404.
	w = post(s, "/v1/archive/import", `{"source":"nope"}`)
	if w.Code != http.StatusNotFound {
		t.Errorf("import unknown: got %d want 404", w.Code)
	}
	// Missing source → 400.
	w = post(s, "/v1/archive/import", `{"verify":true}`)
	if w.Code != http.StatusBadRequest {
		t.Errorf("import missing source: got %d want 400", w.Code)
	}
}

// ---------------------------------------------------------------------------
// Vault browse / search / manifest / citations / verify / backup
// ---------------------------------------------------------------------------

func TestVaultBrowseSearch(t *testing.T) {
	s, _, _ := newLibTestServer(t)
	ingestTestCapture(t, s, "https://example.com/big-buck-bunny", "bbb.mp4", "fixture-bytes")

	w := get(s, "/v1/vault")
	if w.Code != http.StatusOK {
		t.Fatalf("browse: got %d", w.Code)
	}
	ov := decode[vaultOverviewDTO](t, w)
	if len(ov.Captures) != 1 {
		t.Fatalf("captures = %+v", ov.Captures)
	}
	cap0 := ov.Captures[0]
	if cap0.ID == "" || cap0.URL != "https://example.com/big-buck-bunny" || cap0.Bytes <= 0 || cap0.ItemCount != 1 {
		t.Errorf("capture = %+v", cap0)
	}
	if strings.Contains(cap0.ID, "/") {
		t.Errorf("capture id must be opaque, got %q", cap0.ID)
	}

	// Search (manifest fallback — no store) finds it by URL substring.
	w = get(s, "/v1/vault/search?q=buck")
	if w.Code != http.StatusOK {
		t.Fatalf("search: got %d", w.Code)
	}
	sr := decode[vaultSearchDTO](t, w)
	if sr.SearchBackend != "manifest_fallback" {
		t.Errorf("backend = %q", sr.SearchBackend)
	}
	if len(sr.Results) != 1 || sr.Results[0].ID != cap0.ID {
		t.Errorf("search results = %+v", sr.Results)
	}
	// Missing q → 400.
	w = get(s, "/v1/vault/search")
	if w.Code != http.StatusBadRequest {
		t.Errorf("search missing q: got %d want 400", w.Code)
	}
	// A miss returns an empty list, not an error.
	w = get(s, "/v1/vault/search?q=nothing-matches-this")
	sr = decode[vaultSearchDTO](t, w)
	if len(sr.Results) != 0 {
		t.Errorf("miss results = %+v", sr.Results)
	}
}

func TestCaptureManifestAndCitations(t *testing.T) {
	s, _, _ := newLibTestServer(t)
	url := "https://example.com/cited"
	runPath := ingestTestCapture(t, s, url, "clip.mp4", "cited-bytes")

	// Resolve the capture id from the browse listing.
	ov := decode[vaultOverviewDTO](t, get(s, "/v1/vault"))
	if len(ov.Captures) != 1 {
		t.Fatalf("captures = %+v", ov.Captures)
	}
	id := ov.Captures[0].ID

	w := get(s, "/v1/vault/captures/"+id+"/manifest")
	if w.Code != http.StatusOK {
		t.Fatalf("manifest: got %d", w.Code)
	}
	cm := decode[captureManifestDTO](t, w)
	if cm.ID != id || cm.URL != url {
		t.Errorf("manifest = %+v", cm)
	}
	if len(cm.Items) != 1 || cm.Items[0].DownloadedPath != "clip.mp4" {
		t.Errorf("items = %+v", cm.Items)
	}
	if cm.Checksums["clip.mp4"] == "" {
		t.Errorf("checksums = %+v", cm.Checksums)
	}
	// The ingested revision produces an offline citation.
	if len(cm.Citations) == 0 {
		t.Errorf("expected a citation for the ingested capture")
	} else {
		cit := cm.Citations[0]
		if cit.Reference == "" || cit.RevisionID == "" || cit.EntityID == "" {
			t.Errorf("citation = %+v", cit)
		}
	}
	_ = runPath

	// Unknown id → 404.
	w = get(s, "/v1/vault/captures/@@not-a-real-id@@/manifest")
	if w.Code != http.StatusNotFound {
		t.Errorf("manifest unknown: got %d want 404", w.Code)
	}
}

func TestVaultCollectionsList(t *testing.T) {
	s, _, vaultRoot := newLibTestServer(t)
	ingestTestCapture(t, s, "https://example.com/x", "clip.mp4", "bytes")

	w := get(s, "/v1/vault/collections")
	if w.Code != http.StatusOK {
		t.Fatalf("collections: got %d", w.Code)
	}
	_vc := decode[vaultCollectionsDTO](t, w)
	if len(_vc.Revisions) == 0 {
		t.Errorf("revisions = %+v", _vc.Revisions)
	}
	found := false
	for _, c := range _vc.Collections {
		if c.Name == "default" {
			found = true
		}
	}
	if !found {
		t.Errorf("collections = %+v", _vc.Collections)
	}
	_ = vaultRoot
}

func TestVaultVerifyHealthy(t *testing.T) {
	s, _, _ := newLibTestServer(t)
	ingestTestCapture(t, s, "https://example.com/verify", "clip.mp4", "verify-bytes")

	w := post(s, "/v1/vault/verify", "")
	if w.Code != http.StatusOK {
		t.Fatalf("verify: got %d", w.Code)
	}
	vr := decode[vaultVerifyDTO](t, w)
	if vr.Verified < 1 {
		t.Errorf("verified = %d, want >= 1", vr.Verified)
	}
	if len(vr.Failed) != 0 {
		t.Errorf("failed = %+v", vr.Failed)
	}
	if len(vr.Missing) != 0 {
		t.Errorf("missing = %+v", vr.Missing)
	}
}

func TestVaultBackupRoundTrip(t *testing.T) {
	s, _, vaultRoot := newLibTestServer(t)
	ingestTestCapture(t, s, "https://example.com/backup", "clip.mp4", "backup-bytes")

	// No backups yet.
	w := get(s, "/v1/vault/backups")
	list := decode[vaultBackupListDTO](t, w)
	if len(list.Backups) != 0 {
		t.Errorf("backups before = %+v", list.Backups)
	}

	w = post(s, "/v1/vault/backup", "")
	if w.Code != http.StatusCreated {
		t.Fatalf("backup: got %d body=%s", w.Code, w.Body.String())
	}
	b := decode[vaultBackupDTO](t, w)
	if b.Name == "" || b.SHA256 == "" || b.Bytes <= 0 || b.CreatedAt == "" {
		t.Errorf("backup = %+v", b)
	}
	// The archive exists on disk next to the vault, not inside it.
	backupDir := filepath.Join(filepath.Dir(vaultRoot), filepath.Base(vaultRoot)+"-backups")
	if _, err := os.Stat(filepath.Join(backupDir, b.Name)); err != nil {
		t.Errorf("backup file missing: %v", err)
	}
	if strings.HasPrefix(backupDir, vaultRoot+string(os.PathSeparator)) {
		t.Errorf("backups dir must live outside the vault root")
	}

	// It is listed, newest first.
	w = get(s, "/v1/vault/backups")
	list = decode[vaultBackupListDTO](t, w)
	if len(list.Backups) != 1 || list.Backups[0].Name != b.Name {
		t.Errorf("backups after = %+v", list.Backups)
	}
}

// ---------------------------------------------------------------------------
// File browser
// ---------------------------------------------------------------------------

func TestFileBrowserListing(t *testing.T) {
	s, outDir, _ := newLibTestServer(t)
	if err := os.WriteFile(filepath.Join(outDir, "movie.mp4"), []byte("vid"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(outDir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "sub", "note.txt"), []byte("txt"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A dotfile must be hidden.
	if err := os.WriteFile(filepath.Join(outDir, ".hidden"), []byte("h"), 0o644); err != nil {
		t.Fatal(err)
	}

	w := get(s, "/v1/files")
	if w.Code != http.StatusOK {
		t.Fatalf("list: got %d", w.Code)
	}
	l := decode[fileListingDTO](t, w)
	if l.Root != fileRootDownloads {
		t.Errorf("root = %q", l.Root)
	}
	names := map[string]fileEntryDTO{}
	for _, e := range l.Entries {
		names[e.Name] = e
	}
	if len(names) != 2 {
		t.Errorf("entries = %+v (want movie.mp4 + sub, dotfile hidden)", l.Entries)
	}
	if mv, ok := names["movie.mp4"]; !ok || mv.IsDir || mv.MediaKind != "video" || mv.Bytes != 3 {
		t.Errorf("movie.mp4 = %+v", mv)
	}
	if sub, ok := names["sub"]; !ok || !sub.IsDir {
		t.Errorf("sub = %+v", sub)
	}

	// Navigate into the subdirectory by opaque id.
	subID := names["sub"].ID
	w = get(s, "/v1/files?dir="+subID)
	l2 := decode[fileListingDTO](t, w)
	if len(l2.Entries) != 1 || l2.Entries[0].Name != "note.txt" || l2.Entries[0].MediaKind != "text" {
		t.Errorf("sub listing = %+v", l2.Entries)
	}
	// Unknown dir id → 404.
	w = get(s, "/v1/files?dir=@@bad@@")
	if w.Code != http.StatusNotFound {
		t.Errorf("bad dir: got %d want 404", w.Code)
	}
}

func TestFileRawRange(t *testing.T) {
	s, outDir, _ := newLibTestServer(t)
	content := "0123456789"
	if err := os.WriteFile(filepath.Join(outDir, "data.bin"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	l := decode[fileListingDTO](t, get(s, "/v1/files"))
	var id string
	for _, e := range l.Entries {
		if e.Name == "data.bin" {
			id = e.ID
		}
	}
	if id == "" {
		t.Fatal("data.bin not listed")
	}

	// Full read.
	w := get(s, "/v1/files/"+id+"/raw")
	if w.Code != http.StatusOK {
		t.Fatalf("raw: got %d", w.Code)
	}
	if w.Body.String() != content {
		t.Errorf("body = %q", w.Body.String())
	}

	// Range request → 206 partial.
	r := httptest.NewRequest(http.MethodGet, "/v1/files/"+id+"/raw", nil)
	r.Header.Set("Authorization", "Bearer test-token")
	r.Header.Set("Range", "bytes=2-5")
	rw := httptest.NewRecorder()
	s.Router().ServeHTTP(rw, r)
	if rw.Code != http.StatusPartialContent {
		t.Errorf("range: got %d want 206", rw.Code)
	}
	if rw.Body.String() != "2345" {
		t.Errorf("range body = %q want 2345", rw.Body.String())
	}

	// Unsatisfiable range → 416.
	r = httptest.NewRequest(http.MethodGet, "/v1/files/"+id+"/raw", nil)
	r.Header.Set("Authorization", "Bearer test-token")
	r.Header.Set("Range", "bytes=99-100")
	rw = httptest.NewRecorder()
	s.Router().ServeHTTP(rw, r)
	if rw.Code != http.StatusRequestedRangeNotSatisfiable {
		t.Errorf("bad range: got %d want 416", rw.Code)
	}

	// Unknown id → 404.
	w = get(s, "/v1/files/@@nope@@/raw")
	if w.Code != http.StatusNotFound {
		t.Errorf("raw unknown: got %d want 404", w.Code)
	}
}

// ---------------------------------------------------------------------------
// Path opacity (golden-style): no library response leaks a raw filesystem path
// or the bearer token.
// ---------------------------------------------------------------------------

func TestLibraryResponsesArePathOpaque(t *testing.T) {
	s, outDir, vaultRoot := newLibTestServer(t)
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outDir, "clip.mp4"), []byte("vid"), 0o644); err != nil {
		t.Fatal(err)
	}
	ingestTestCapture(t, s, "https://example.com/opacity", "clip.mp4", "vid")
	post(s, "/v1/collections", `{"name":"feed","url":"https://example.com/feed"}`)
	post(s, "/v1/watches", `{"name":"w","url":"https://example.com/w"}`)
	post(s, "/v1/vault/backup", "")

	paths := []string{
		"/v1/collections",
		"/v1/watches",
		"/v1/vault",
		"/v1/vault/search?q=opacity",
		"/v1/vault/collections",
		"/v1/vault/backups",
		"/v1/files",
	}
	var bodies []string
	for _, p := range paths {
		w := get(s, p)
		if w.Code != http.StatusOK {
			t.Errorf("%s: got %d", p, w.Code)
			continue
		}
		bodies = append(bodies, w.Body.String())
	}
	// verify is a POST (re-hash action) per the contract.
	wv := post(s, "/v1/vault/verify", "")
	if wv.Code != http.StatusOK {
		t.Errorf("/v1/vault/verify: got %d", wv.Code)
	} else {
		bodies = append(bodies, wv.Body.String())
	}
	// The capture manifest endpoint (needs an id from the browse listing).
	ov := decode[vaultOverviewDTO](t, get(s, "/v1/vault"))
	if len(ov.Captures) > 0 {
		w := get(s, "/v1/vault/captures/"+ov.Captures[0].ID+"/manifest")
		bodies = append(bodies, w.Body.String())
	}
	// A file raw response.
	fl := decode[fileListingDTO](t, get(s, "/v1/files"))
	for _, e := range fl.Entries {
		if !e.IsDir {
			bodies = append(bodies, get(s, "/v1/files/"+e.ID+"/raw").Body.String())
			break
		}
	}

	joined := strings.Join(bodies, "\n")
	for _, leak := range []string{outDir, vaultRoot, "test-token"} {
		if leak == "" {
			continue
		}
		if strings.Contains(joined, leak) {
			t.Errorf("response leaks %q:\n%s", leak, joined)
		}
	}
	// No absolute POSIX path may appear in any JSON body.
	for _, b := range bodies {
		if strings.Contains(b, `":"/`) || strings.Contains(b, `"dir":"/`) {
			t.Errorf("absolute path leaked in body:\n%s", b)
		}
	}
}

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

// catalogListRevisions reads the revision ids from the vault filesystem.
func catalogListRevisions(vaultRoot string) ([]string, error) {
	return catalog.ListRevisions(vaultRoot)
}
