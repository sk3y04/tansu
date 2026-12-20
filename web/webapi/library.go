package webapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/sk3y04/provenance-engine/engine"
	"github.com/sk3y04/provenance-engine/internal/app"
	"github.com/sk3y04/provenance-engine/internal/archive"
	"github.com/sk3y04/provenance-engine/internal/blobstore"
	"github.com/sk3y04/provenance-engine/internal/catalog"
	"github.com/sk3y04/provenance-engine/internal/citation"
	"github.com/sk3y04/provenance-engine/internal/collection"
	"github.com/sk3y04/provenance-engine/internal/config"
	"github.com/sk3y04/provenance-engine/internal/dispatcher"
	"github.com/sk3y04/provenance-engine/internal/event"
	"github.com/sk3y04/provenance-engine/internal/manifest"
	"github.com/sk3y04/provenance-engine/internal/session"
	"github.com/sk3y04/provenance-engine/internal/watch"
)

// ---------------------------------------------------------------------------
// Background library tasks
//
// Collection sync, watch run, archive-url and archive-import are long-running
// library operations, not download jobs. They run in goroutines and stream
// progress onto the SSE hub under a synthetic task id; the route answers 202
// with a JobRef and the UI follows the stream to its terminal summary. They are
// deliberately NOT in the job registry (GET /v1/jobs/{id} 404s for them) — the
// contract only promises a JobRef for these routes.
// ---------------------------------------------------------------------------

// taskEmitter bridges the engine-internal event.Sink (what dispatcher/app
// download paths emit) onto the SSE hub. The contract's JobEvent.kind enum has
// no "info" kind, so those events are dropped rather than sent with an
// unrepresentable kind.
type taskEmitter struct {
	hub *Hub
	id  string
}

func (t taskEmitter) Emit(_ context.Context, e event.Event) {
	if e.Kind == event.KindInfo {
		return
	}
	_ = t.hub.PublishEngine(t.id, engineEventFromInternal(e), false)
}

// engineEventFromInternal converts an internal event.Event into the engine
// facade event shape the hub publishes. The two types carry identical fields;
// only the named string types differ.
func engineEventFromInternal(e event.Event) engine.Event {
	out := engine.Event{
		Kind:    engine.EventKind(e.Kind),
		Stage:   engine.Stage(e.Stage),
		URL:     e.URL,
		ItemRef: e.ItemRef,
		Written: e.Written,
		Total:   e.Total,
		Attempt: e.Attempt,
		Reason:  e.Reason,
		Detail:  e.Detail,
		Err:     e.Err,
		At:      e.At,
	}
	if e.Summary != nil {
		out.Summary = &engine.Counts{
			Discovered: e.Summary.Discovered,
			Succeeded:  e.Summary.Succeeded,
			Failed:     e.Summary.Failed,
			Skipped:    e.Summary.Skipped,
		}
	}
	return out
}

func newLibraryTaskID(kind string) string {
	buf := make([]byte, 6)
	_, _ = rand.Read(buf)
	return "lib-" + kind + "-" + time.Now().UTC().Format("20060102-150405") + "-" + hex.EncodeToString(buf)
}

// startLibraryTask runs fn in the background and returns its task id. fn may
// return a summaryDTO of counts; the terminal summary event carries it plus the
// terminal state and (on failure) the error envelope, then closes the stream.
func (s *Server) startLibraryTask(kind string, fn func(ctx context.Context, emit taskEmitter) (*summaryDTO, error)) string {
	id := newLibraryTaskID(kind)
	emit := taskEmitter{hub: s.hub, id: id}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		defer cancel()
		summary, err := fn(ctx, emit)
		payload := map[string]any{"kind": "summary", "state": "completed"}
		if err != nil {
			apiErr := newAPIError(err)
			payload["state"] = "failed"
			payload["error"] = map[string]any{"code": apiErr.Code, "message": apiErr.Message}
			// The concrete error (which may carry absolute paths) goes to the
			// server log; the SSE summary keeps the redacted envelope message.
			s.cfg.Logger.Warn("library task failed", "task", id, "kind", kind, "err", err)
		}
		if summary != nil {
			payload["summary"] = summary
		}
		_ = s.hub.Publish(id, "summary", payload, true)
	}()
	return id
}

// libraryConfig returns the session config with an absolute OutputDir, so
// downloads, RecordCaptures and the vault browse root all resolve against the
// same directory regardless of how the server was launched.
func (s *Server) libraryConfig() config.Config {
	c := s.cfg.SessionConfig
	c.OutputDir = s.captureRoot
	// Flat layout: library tasks record captures through RecordCaptures, which
	// resolves an item to outputDir/<filename>. The default creator layout nests
	// files under extractor/uploader subdirs that RecordCaptures would not
	// re-derive, so library downloads stay flat under the capture root. Engine
	// jobs (M2) do not record captures and keep their configured layout.
	if strings.TrimSpace(c.OutputLayout) == "" {
		c.OutputLayout = "flat"
	}
	return c
}

// ---------------------------------------------------------------------------
// Collections
// ---------------------------------------------------------------------------

type collectionDTO struct {
	Name           string `json:"name"`
	URL            string `json:"url"`
	Site           string `json:"site,omitempty"`
	AddedAt        string `json:"addedAt,omitempty"`
	LastSyncAt     string `json:"lastSyncAt,omitempty"`
	LastSyncStatus string `json:"lastSyncStatus,omitempty"`
	SeenCount      int    `json:"seenCount,omitempty"`
}

type collectionListDTO struct {
	Collections []collectionDTO `json:"collections"`
}

type collectionInput struct {
	Name string `json:"name"`
	URL  string `json:"url"`
	Site string `json:"site,omitempty"`
}

func toCollectionDTO(c collection.Collection) collectionDTO {
	dto := collectionDTO{Name: c.Name, URL: c.URL, Site: c.Site}
	if !c.CreatedAt.IsZero() {
		dto.AddedAt = formatTimeUTC(c.CreatedAt)
	}
	if !c.LastSync.IsZero() {
		dto.LastSyncAt = formatTimeUTC(c.LastSync)
	}
	if c.LastResult != nil {
		if c.LastResult.Failed > 0 {
			dto.LastSyncStatus = "failed"
		} else {
			dto.LastSyncStatus = "success"
		}
	}
	dto.SeenCount = len(c.SeenIDs)
	return dto
}

func (s *Server) handleListCollections(w http.ResponseWriter, _ *http.Request) {
	cols, err := collection.List()
	if err != nil {
		writeError(w, &APIError{Code: CodeInternal, Message: "list collections: " + err.Error(), Status: http.StatusInternalServerError})
		return
	}
	out := collectionListDTO{Collections: []collectionDTO{}}
	for _, c := range cols {
		out.Collections = append(out.Collections, toCollectionDTO(c))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleAddCollection(w http.ResponseWriter, r *http.Request) {
	req, err := decodeJSON[collectionInput](r, defaultBodyLimit)
	if err != nil {
		writeError(w, err)
		return
	}
	name := strings.TrimSpace(req.Name)
	rawURL := strings.TrimSpace(req.URL)
	if name == "" || rawURL == "" {
		writeError(w, &APIError{Code: CodeValidation, Message: "name and url are required", Status: http.StatusBadRequest})
		return
	}
	site := strings.TrimSpace(req.Site)
	if site == "" {
		if st, cerr := dispatcher.Classify(rawURL); cerr == nil {
			site = st.String()
		}
	}
	// Persist with an absolute OutputDir so a later sync records captures under
	// the same root the vault browse walks.
	cfg := s.libraryConfig()
	if err := collection.Add(name, rawURL, site, cfg); err != nil {
		writeError(w, &APIError{Code: CodeValidation, Message: err.Error(), Status: http.StatusBadRequest})
		return
	}
	c, err := collection.Get(name)
	if err != nil {
		writeError(w, &APIError{Code: CodeInternal, Message: "reload collection: " + err.Error(), Status: http.StatusInternalServerError})
		return
	}
	writeJSON(w, http.StatusCreated, toCollectionDTO(c))
}

func (s *Server) handleDeleteCollection(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	// collection.Remove is idempotent; probe first so a missing collection 404s.
	if _, err := collection.Get(name); err != nil {
		writeError(w, &APIError{Code: CodeNotFound, Message: "no such collection", Status: http.StatusNotFound})
		return
	}
	if err := collection.Remove(name); err != nil {
		writeError(w, &APIError{Code: CodeInternal, Message: "delete collection: " + err.Error(), Status: http.StatusInternalServerError})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleSyncCollection(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if _, err := collection.Get(name); err != nil {
		writeError(w, &APIError{Code: CodeNotFound, Message: "no such collection", Status: http.StatusNotFound})
		return
	}
	taskID := s.startLibraryTask("sync", func(ctx context.Context, emit taskEmitter) (*summaryDTO, error) {
		// Record so a sync feeds the Library contact sheet like archive-url does.
		res, err := collection.Sync(ctx, name, collection.SyncOptions{Record: true, Events: emit})
		if res == nil {
			return nil, err
		}
		summary := &summaryDTO{
			Total:   int64(res.Total),
			Done:    int64(res.New),
			Failed:  int64(res.Failed),
			Skipped: int64(res.Skipped),
		}
		return summary, err
	})
	writeJSON(w, http.StatusAccepted, jobRefDTO{JobID: taskID, Status: JobRunning})
}

// ---------------------------------------------------------------------------
// Watches
// ---------------------------------------------------------------------------

type watchDTO struct {
	Name              string `json:"name"`
	URL               string `json:"url"`
	AddedAt           string `json:"addedAt,omitempty"`
	LastRunAt         string `json:"lastRunAt,omitempty"`
	LastRunStatus     string `json:"lastRunStatus,omitempty"`
	LastRunDurationMs int64  `json:"lastRunDurationMs,omitempty"`
}

type watchListDTO struct {
	Watches []watchDTO `json:"watches"`
}

type watchInput struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

func toWatchDTO(sub watch.Subscription) watchDTO {
	dto := watchDTO{Name: sub.Name, URL: sub.URL, LastRunStatus: sub.LastRunStatus}
	if !sub.CreatedAt.IsZero() {
		dto.AddedAt = formatTimeUTC(sub.CreatedAt)
	}
	if !sub.LastRunAt.IsZero() {
		dto.LastRunAt = formatTimeUTC(sub.LastRunAt)
	}
	dto.LastRunDurationMs = sub.LastRunDuration.Milliseconds()
	return dto
}

func (s *Server) handleListWatches(w http.ResponseWriter, _ *http.Request) {
	subs, err := watch.List()
	if err != nil {
		writeError(w, &APIError{Code: CodeInternal, Message: "list watches: " + err.Error(), Status: http.StatusInternalServerError})
		return
	}
	out := watchListDTO{Watches: []watchDTO{}}
	for _, sub := range subs {
		out.Watches = append(out.Watches, toWatchDTO(sub))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleAddWatch(w http.ResponseWriter, r *http.Request) {
	req, err := decodeJSON[watchInput](r, defaultBodyLimit)
	if err != nil {
		writeError(w, err)
		return
	}
	name := strings.TrimSpace(req.Name)
	rawURL := strings.TrimSpace(req.URL)
	if name == "" || rawURL == "" {
		writeError(w, &APIError{Code: CodeValidation, Message: "name and url are required", Status: http.StatusBadRequest})
		return
	}
	if err := watch.Add(name, rawURL, s.libraryConfig()); err != nil {
		writeError(w, &APIError{Code: CodeValidation, Message: err.Error(), Status: http.StatusBadRequest})
		return
	}
	sub, err := watch.Get(name)
	if err != nil {
		writeError(w, &APIError{Code: CodeInternal, Message: "reload watch: " + err.Error(), Status: http.StatusInternalServerError})
		return
	}
	writeJSON(w, http.StatusCreated, toWatchDTO(sub))
}

func (s *Server) handleDeleteWatch(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if _, err := watch.Get(name); err != nil {
		writeError(w, &APIError{Code: CodeNotFound, Message: "no such watch", Status: http.StatusNotFound})
		return
	}
	if err := watch.Remove(name); err != nil {
		writeError(w, &APIError{Code: CodeInternal, Message: "delete watch: " + err.Error(), Status: http.StatusInternalServerError})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRunWatch(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	sub, err := watch.Get(name)
	if err != nil {
		writeError(w, &APIError{Code: CodeNotFound, Message: "no such watch", Status: http.StatusNotFound})
		return
	}
	taskID := s.startLibraryTask("watchrun", func(ctx context.Context, emit taskEmitter) (*summaryDTO, error) {
		// A previous run that died mid-flight left "running"; record it as
		// interrupted so the new run starts from an honest status history.
		if _, merr := watch.MarkInterruptedIfRunning(name); merr != nil {
			return nil, merr
		}
		sess, serr := session.OpenOrCreate("watch-"+name, sub.Options)
		if serr != nil {
			return nil, fmt.Errorf("create session: %w", serr)
		}
		if merr := watch.MarkRunWithStatus(name, 0, "running"); merr != nil {
			return nil, merr
		}
		opts := dispatcher.Options{Config: sub.Options, Reporter: sess, Events: emit, NoHistory: true}
		started := time.Now()
		dlErr := app.Download(ctx, []string{sub.URL}, "", opts)
		status := "success"
		summary := &summaryDTO{Total: 1, Done: 1}
		if dlErr != nil {
			status = "failed"
			summary = &summaryDTO{Total: 1, Failed: 1}
		}
		if merr := watch.MarkRunWithStatus(name, time.Since(started), status); merr != nil {
			return summary, merr
		}
		return summary, dlErr
	})
	writeJSON(w, http.StatusAccepted, jobRefDTO{JobID: taskID, Status: JobRunning})
}

// ---------------------------------------------------------------------------
// Archive
// ---------------------------------------------------------------------------

type archiveURLInput struct {
	URL       string `json:"url"`
	Quality   string `json:"quality,omitempty"`
	AudioOnly bool   `json:"audioOnly,omitempty"`
}

type archiveImportInput struct {
	Source string `json:"source"`
	Verify *bool  `json:"verify,omitempty"`
}

var archiveQualities = map[string]bool{"best": true, "1080": true, "720": true, "480": true}

func (s *Server) handleArchiveURL(w http.ResponseWriter, r *http.Request) {
	req, err := decodeJSON[archiveURLInput](r, defaultBodyLimit)
	if err != nil {
		writeError(w, err)
		return
	}
	rawURL := strings.TrimSpace(req.URL)
	if rawURL == "" {
		writeError(w, &APIError{Code: CodeValidation, Message: "url is required", Status: http.StatusBadRequest})
		return
	}
	cfg := s.libraryConfig()
	if q := strings.ToLower(strings.TrimSpace(req.Quality)); q != "" {
		if !archiveQualities[q] {
			writeError(w, &APIError{Code: CodeValidation, Message: "quality must be one of best, 1080, 720, 480", Status: http.StatusBadRequest})
			return
		}
		cfg.Quality = q
	}
	if req.AudioOnly {
		cfg.AudioOnly = true
	}
	site, err := dispatcher.Classify(rawURL)
	if err != nil {
		writeError(w, &APIError{Code: CodeValidation, Message: "classify: " + err.Error(), Status: http.StatusBadRequest})
		return
	}
	taskID := s.startLibraryTask("archiveurl", func(ctx context.Context, emit taskEmitter) (*summaryDTO, error) {
		opts := dispatcher.Options{Config: cfg, NoHistory: true, Events: emit}
		m, serr := dispatcher.Scan(ctx, rawURL, opts)
		if serr != nil {
			return nil, fmt.Errorf("scan: %w", serr)
		}
		sessName := fmt.Sprintf("archive-url-%d", time.Now().Unix())
		sess, serr := session.OpenOrCreate(sessName, cfg)
		if serr != nil {
			return nil, fmt.Errorf("create session: %w", serr)
		}
		opts.Reporter = sess
		var urls []string
		urlToItem := make(map[string]manifest.Item, len(m.Items))
		for _, item := range m.Items {
			if item.URL != "" {
				urls = append(urls, item.URL)
				urlToItem[item.URL] = item
			}
		}
		if derr := app.Download(ctx, urls, "", opts); derr != nil {
			return nil, fmt.Errorf("download: %w", derr)
		}
		// app.Download does not write capture manifests; record this download so
		// the vault browse and ingest see exactly this run.
		runPath, _, rerr := collection.RecordCaptures(cfg.OutputDir, rawURL, site.String(), cfg, sessName, urlToItem)
		if rerr != nil {
			return nil, fmt.Errorf("record capture: %w", rerr)
		}
		if ierr := s.ingestRuns(ctx, cfg.OutputDir, []string{runPath}, archive.Source{URL: rawURL, Kind: archive.SourceURL, Reference: rawURL}); ierr != nil {
			return nil, ierr
		}
		return &summaryDTO{Total: int64(len(urls)), Done: int64(len(urls))}, nil
	})
	writeJSON(w, http.StatusAccepted, jobRefDTO{JobID: taskID, Status: JobRunning})
}

func (s *Server) handleArchiveImport(w http.ResponseWriter, r *http.Request) {
	req, err := decodeJSON[archiveImportInput](r, defaultBodyLimit)
	if err != nil {
		writeError(w, err)
		return
	}
	source := strings.TrimSpace(req.Source)
	if source == "" {
		writeError(w, &APIError{Code: CodeValidation, Message: "source is required", Status: http.StatusBadRequest})
		return
	}
	// Resolve the source: a registered capture root name, or an opaque file id
	// that points at a directory.
	dir, ok := s.resolveImportSource(source)
	if !ok {
		writeError(w, &APIError{Code: CodeNotFound, Message: "unknown import source", Status: http.StatusNotFound})
		return
	}
	runs, lerr := manifest.ListRunManifests(dir)
	if lerr != nil {
		writeError(w, &APIError{Code: CodeNotFound, Message: "list runs: " + lerr.Error(), Status: http.StatusNotFound})
		return
	}
	if len(runs) == 0 {
		writeError(w, &APIError{Code: CodeValidation, Message: "no capture manifests found in source", Status: http.StatusBadRequest})
		return
	}
	verify := req.Verify == nil || *req.Verify
	taskID := s.startLibraryTask("import", func(ctx context.Context, emit taskEmitter) (*summaryDTO, error) {
		if verify {
			// Re-hash the captured tree before ingesting; drift becomes a warning
			// rather than a hard failure (the bytes on disk still win at ingest).
			results, verr := manifest.VerifyCaptureDir(dir)
			if verr != nil {
				emitStage(emit, "warning", "verify", "verify: "+verr.Error())
			} else {
				bad := 0
				for _, res := range results {
					if !res.OK && !res.Missing {
						bad++
					}
				}
				if bad > 0 {
					emitStage(emit, "warning", "verify", fmt.Sprintf("%d item(s) failed re-hash", bad))
				}
			}
		}
		if ierr := s.ingestRuns(ctx, dir, runs, archive.Source{URL: dir, Kind: archive.SourceImport, Reference: source}); ierr != nil {
			return nil, ierr
		}
		return &summaryDTO{Total: int64(len(runs)), Done: int64(len(runs))}, nil
	})
	writeJSON(w, http.StatusAccepted, jobRefDTO{JobID: taskID, Status: JobRunning})
}

// resolveImportSource maps an import source to a directory: a registered root
// name ("downloads") or an opaque file id resolving to a directory.
func (s *Server) resolveImportSource(source string) (string, bool) {
	if source == fileRootDownloads {
		if info, err := os.Stat(s.captureRoot); err == nil && info.IsDir() {
			return s.captureRoot, true
		}
		return "", false
	}
	rel, rootID, ok := decodeFileID(source)
	if !ok || rootID != fileRootDownloads {
		return "", false
	}
	path := filepath.Join(s.fileRoots[fileRootDownloads], rel)
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return "", false
	}
	return path, true
}

// ingestRuns archives run capture manifests into the vault, mirroring the CLI's
// ingestRuns. The collection is written to every store first (revisions carry a
// collection_name foreign key in PostgreSQL).
func (s *Server) ingestRuns(ctx context.Context, outputDir string, runs []string, src archive.Source) error {
	vaultRoot := s.vaultRoot
	colName := s.cfg.ArchiveCollection
	bs := blobstore.New(vaultRoot)
	ingestOpts := archive.IngestOptions{
		VaultRoot:      vaultRoot,
		CollectionName: colName,
		Source:         src,
		Tool:           "provenance",
	}
	now := time.Now()
	col := archive.ArchiveCollection{Name: colName, VaultRoot: vaultRoot, CreatedAt: now, UpdatedAt: now}
	if err := catalog.UpsertCollection(vaultRoot, col); err != nil {
		return fmt.Errorf("save collection: %w", err)
	}
	if catalog.HasStore() {
		if err := catalog.Store().UpsertCollection(ctx, col); err != nil {
			s.cfg.Logger.Warn("pg collection write failed", "err", err)
		}
	}
	for _, runPath := range runs {
		cm, err := manifest.ReadCaptureManifest(runPath)
		if err != nil {
			s.cfg.Logger.Warn("skipping run manifest", "err", err)
			continue
		}
		ingestOpts.CaptureDir = outputDir
		rev, err := archive.IngestCaptureManifest(bs, ingestOpts, cm)
		if err != nil {
			return fmt.Errorf("ingest %s: %w", filepath.Base(runPath), err)
		}
		if rev == nil || len(rev.Entities) == 0 {
			continue
		}
		if err := archive.WriteRevision(vaultRoot, rev); err != nil {
			return fmt.Errorf("write revision: %w", err)
		}
		if catalog.HasStore() {
			if err := catalog.Store().InsertRevision(ctx, rev, colName); err != nil {
				s.cfg.Logger.Warn("pg revision write failed", "err", err)
			}
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// Vault browse / search / collections / manifest / verify / backup
//
// Capture enumeration is done here rather than through engine.VaultBrowse:
// that facade returns VaultCapture keyed by OutputDir only, and a single output
// dir accumulates one manifest per sync/archive, so OutputDir cannot identify a
// capture. The contract requires a unique, manifest-resolvable VaultCapture.id,
// so library.go walks the capture root's run manifests directly (mirroring
// engine's walk semantics) and keys each by base64url of its path relative to
// the capture root. engine.VaultSearch's matching semantics are mirrored for
// the manifest-fallback search path.
// ---------------------------------------------------------------------------

type vaultCaptureDTO struct {
	ID         string `json:"id"`
	URL        string `json:"url,omitempty"`
	Site       string `json:"site,omitempty"`
	CapturedAt string `json:"capturedAt,omitempty"`
	Title      string `json:"title,omitempty"`
	Bytes      int64  `json:"bytes,omitempty"`
	ItemCount  int    `json:"itemCount,omitempty"`
}

type vaultOverviewDTO struct {
	Captures   []vaultCaptureDTO `json:"captures"`
	TotalBytes int64             `json:"totalBytes"`
	Truncated  bool              `json:"truncated,omitempty"`
}

type vaultSearchDTO struct {
	Results       []vaultCaptureDTO `json:"results"`
	SearchBackend string            `json:"searchBackend"`
}

type vaultCollectionsDTO struct {
	Collections []vaultCollectionDTO `json:"collections"`
	Revisions   []string             `json:"revisions"`
}

type vaultCollectionDTO struct {
	Name      string `json:"name"`
	Revisions int    `json:"revisions,omitempty"`
	Captures  int    `json:"captures,omitempty"`
}

type captureManifestDTO struct {
	ID         string            `json:"id"`
	URL        string            `json:"url,omitempty"`
	Site       string            `json:"site,omitempty"`
	CapturedAt string            `json:"capturedAt,omitempty"`
	Items      []manifestItemDTO `json:"items"`
	Checksums  map[string]string `json:"checksums,omitempty"`
	Citations  []citationDTO     `json:"citations,omitempty"`
}

type manifestItemDTO struct {
	URL            string `json:"url,omitempty"`
	Title          string `json:"title,omitempty"`
	Kind           string `json:"kind,omitempty"`
	DownloadedPath string `json:"downloadedPath,omitempty"`
	Bytes          int64  `json:"bytes,omitempty"`
	SHA256         string `json:"sha256,omitempty"`
	ExternalID     string `json:"externalId,omitempty"`
	Status         string `json:"status,omitempty"`
}

type citationDTO struct {
	Collection string `json:"collection"`
	RevisionID string `json:"revisionId"`
	EntityID   string `json:"entityId"`
	Title      string `json:"title,omitempty"`
	URL        string `json:"url,omitempty"`
	Reference  string `json:"reference"`
	Markdown   string `json:"markdown,omitempty"`
}

// vaultCaptureEntry is one discovered capture manifest with its resolvable id.
type vaultCaptureEntry struct {
	id       string
	path     string
	manifest *manifest.CaptureManifest
}

func captureIDFor(captureRoot, manifestPath string) (string, bool) {
	rel, err := filepath.Rel(captureRoot, manifestPath)
	if err != nil {
		return "", false
	}
	return base64.RawURLEncoding.EncodeToString([]byte(filepath.ToSlash(rel))), true
}

// listVaultCaptures walks the capture root's .provenance/runs manifests, newest
// first. limit <= 0 means all. totalBytes is the sum over every discovered
// capture (the vault total, before truncation).
func listVaultCaptures(captureRoot string, limit int) ([]vaultCaptureEntry, int64, bool, error) {
	runsDir := filepath.Join(captureRoot, manifest.ProvenanceDir, "runs")
	entries, err := os.ReadDir(runsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, 0, false, nil
		}
		return nil, 0, false, err
	}
	var all []vaultCaptureEntry
	var totalBytes int64
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		path := filepath.Join(runsDir, e.Name())
		cm, rerr := manifest.ReadCaptureManifest(path)
		if rerr != nil {
			continue // a corrupt manifest must not hide the rest of the vault
		}
		id, ok := captureIDFor(captureRoot, path)
		if !ok {
			continue
		}
		for _, item := range cm.Items {
			totalBytes += item.ByteSize
		}
		all = append(all, vaultCaptureEntry{id: id, path: path, manifest: cm})
	}
	sort.Slice(all, func(i, j int) bool {
		return all[i].manifest.DownloadedAt.After(all[j].manifest.DownloadedAt)
	})
	truncated := false
	if limit > 0 && len(all) > limit {
		all = all[:limit]
		truncated = true
	}
	return all, totalBytes, truncated, nil
}

func captureDTOFor(entry vaultCaptureEntry) vaultCaptureDTO {
	cm := entry.manifest
	dto := vaultCaptureDTO{ID: entry.id, URL: cm.SourceURL, Site: cm.Site, ItemCount: len(cm.Items)}
	if !cm.DownloadedAt.IsZero() {
		dto.CapturedAt = formatTimeUTC(cm.DownloadedAt)
	}
	var bytes int64
	for _, item := range cm.Items {
		bytes += item.ByteSize
		if dto.Title == "" && item.Title != "" {
			dto.Title = item.Title
		}
	}
	dto.Bytes = bytes
	return dto
}

// captureMatches mirrors engine.VaultSearch's matching: case-insensitive
// substring over source, site, tool and item titles.
func captureMatches(cm *manifest.CaptureManifest, needle string) bool {
	needle = strings.ToLower(needle)
	for _, field := range []string{cm.SourceURL, cm.Site, cm.Tool} {
		if strings.Contains(strings.ToLower(field), needle) {
			return true
		}
	}
	for _, item := range cm.Items {
		if item.Title != "" && strings.Contains(strings.ToLower(item.Title), needle) {
			return true
		}
	}
	return false
}

func (s *Server) handleBrowseVault(w http.ResponseWriter, r *http.Request) {
	limit, err := vaultLimitParam(r)
	if err != nil {
		writeError(w, err)
		return
	}
	entries, totalBytes, truncated, lerr := listVaultCaptures(s.captureRoot, limit)
	if lerr != nil {
		writeError(w, &APIError{Code: CodeInternal, Message: "browse vault: " + lerr.Error(), Status: http.StatusInternalServerError})
		return
	}
	out := vaultOverviewDTO{Captures: []vaultCaptureDTO{}, TotalBytes: totalBytes, Truncated: truncated}
	for _, entry := range entries {
		out.Captures = append(out.Captures, captureDTOFor(entry))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleSearchVault(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeError(w, &APIError{Code: CodeValidation, Message: "q is required", Status: http.StatusBadRequest})
		return
	}
	limit, err := vaultLimitParam(r)
	if err != nil {
		writeError(w, err)
		return
	}
	out := vaultSearchDTO{Results: []vaultCaptureDTO{}, SearchBackend: "manifest_fallback"}
	if catalog.HasStore() {
		res, serr := catalog.Store().Search(r.Context(), q, catalog.SearchOptions{Limit: limit})
		if serr != nil {
			writeError(w, &APIError{Code: CodeInternal, Message: "search vault: " + serr.Error(), Status: http.StatusInternalServerError})
			return
		}
		out.SearchBackend = "postgres_fts"
		for _, hit := range res.Hits {
			out.Results = append(out.Results, vaultCaptureDTO{
				ID:         citation.Short(hit.RevisionID, hit.EntityID),
				URL:        hit.URL,
				Site:       hit.Kind,
				CapturedAt: formatTimeUTC(hit.CapturedAt),
				Title:      hit.Title,
			})
		}
		writeJSON(w, http.StatusOK, out)
		return
	}
	entries, _, _, lerr := listVaultCaptures(s.captureRoot, 0)
	if lerr != nil {
		writeError(w, &APIError{Code: CodeInternal, Message: "search vault: " + lerr.Error(), Status: http.StatusInternalServerError})
		return
	}
	needle := strings.ToLower(q)
	for _, entry := range entries {
		if len(out.Results) >= limit {
			break
		}
		if captureMatches(entry.manifest, needle) {
			out.Results = append(out.Results, captureDTOFor(entry))
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleListVaultCollections(w http.ResponseWriter, _ *http.Request) {
	cols, err := catalog.LoadCollections(s.vaultRoot)
	if err != nil {
		writeError(w, &APIError{Code: CodeInternal, Message: "load collections: " + err.Error(), Status: http.StatusInternalServerError})
		return
	}
	revs, rerr := catalog.ListRevisions(s.vaultRoot)
	if rerr != nil {
		writeError(w, &APIError{Code: CodeInternal, Message: "list revisions: " + rerr.Error(), Status: http.StatusInternalServerError})
		return
	}
	out := vaultCollectionsDTO{Collections: []vaultCollectionDTO{}, Revisions: []string{}}
	for _, c := range cols {
		out.Collections = append(out.Collections, vaultCollectionDTO{Name: c.Name})
	}
	out.Revisions = append(out.Revisions, revs...)
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleGetCaptureManifest(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	path, ok := decodeCaptureID(s.captureRoot, id)
	if !ok {
		writeError(w, &APIError{Code: CodeNotFound, Message: "no such capture", Status: http.StatusNotFound})
		return
	}
	cm, err := manifest.ReadCaptureManifest(path)
	if err != nil {
		writeError(w, &APIError{Code: CodeNotFound, Message: "no such capture", Status: http.StatusNotFound})
		return
	}
	dto := captureManifestDTO{
		ID:        id,
		URL:       cm.SourceURL,
		Site:      cm.Site,
		Items:     []manifestItemDTO{},
		Checksums: map[string]string{},
	}
	if !cm.DownloadedAt.IsZero() {
		dto.CapturedAt = formatTimeUTC(cm.DownloadedAt)
	}
	for _, item := range cm.Items {
		dto.Items = append(dto.Items, manifestItemDTO{
			URL:            item.URL,
			Title:          item.Title,
			Kind:           item.Kind,
			DownloadedPath: item.DownloadedPath,
			Bytes:          item.ByteSize,
			SHA256:         item.Sha256,
			ExternalID:     item.ExternalID,
			Status:         item.Status,
		})
		if item.DownloadedPath != "" && item.Sha256 != "" {
			dto.Checksums[item.DownloadedPath] = item.Sha256
		}
	}
	if cits := s.resolveCitations(cm); len(cits) > 0 {
		dto.Citations = cits
	}
	writeJSON(w, http.StatusOK, dto)
}

// decodeCaptureID maps a capture id back to a manifest path inside the capture
// root, refusing anything that would escape it.
func decodeCaptureID(captureRoot, id string) (string, bool) {
	raw, err := base64.RawURLEncoding.DecodeString(id)
	if err != nil {
		return "", false
	}
	rel := filepath.FromSlash(string(raw))
	if rel == "" || filepath.IsAbs(rel) {
		return "", false
	}
	path := filepath.Clean(filepath.Join(captureRoot, rel))
	if path != filepath.Clean(captureRoot) && !strings.HasPrefix(path, filepath.Clean(captureRoot)+string(os.PathSeparator)) {
		return "", false
	}
	return path, true
}

// resolveCitations builds offline-first citations for a capture: find the vault
// revision whose source matches the capture's source URL, then cite its
// entities. No PostgreSQL is required — revisions are read from the filesystem.
func (s *Server) resolveCitations(cm *manifest.CaptureManifest) []citationDTO {
	if cm.SourceURL == "" {
		return nil
	}
	revIDs, err := catalog.ListRevisions(s.vaultRoot)
	if err != nil || len(revIDs) == 0 {
		return nil
	}
	colName := s.cfg.ArchiveCollection
	for _, revID := range revIDs {
		rev, rerr := archive.ReadRevision(s.vaultRoot, revID)
		if rerr != nil || rev == nil {
			continue
		}
		if rev.Source.Reference != cm.SourceURL && rev.Source.URL != cm.SourceURL {
			continue
		}
		var out []citationDTO
		for i := range rev.Entities {
			ref := citation.FromEntity(colName, rev.ID, &rev.Entities[i])
			out = append(out, citationDTO{
				Collection: ref.Collection,
				RevisionID: ref.RevisionID,
				EntityID:   ref.EntityID,
				Title:      ref.Title,
				URL:        ref.URL,
				Reference:  ref.String(),
				Markdown:   ref.Markdown(),
			})
		}
		if len(out) > 0 {
			return out
		}
	}
	return nil
}

type vaultVerifyFailureDTO struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

type vaultVerifyDTO struct {
	Verified int                     `json:"verified"`
	Failed   []vaultVerifyFailureDTO `json:"failed"`
	Missing  []string                `json:"missing"`
}

func (s *Server) handleVerifyVault(w http.ResponseWriter, r *http.Request) {
	report, err := archive.VerifyVault(s.vaultRoot)
	if err != nil {
		writeError(w, &APIError{Code: CodeInternal, Message: "verify vault: " + err.Error(), Status: http.StatusInternalServerError})
		return
	}
	out := vaultVerifyDTO{Verified: report.OK, Failed: []vaultVerifyFailureDTO{}, Missing: []string{}}
	for _, blob := range report.Blobs {
		switch blob.Status {
		case archive.VerifyMissing:
			out.Missing = append(out.Missing, blob.Sha256)
		case archive.VerifyMismatch, archive.VerifyUnreadable, archive.VerifyInvalid:
			reason := string(blob.Status)
			if blob.Error != "" {
				reason += ": " + blob.Error
			}
			out.Failed = append(out.Failed, vaultVerifyFailureDTO{ID: blob.Sha256, Reason: reason})
		}
	}
	for _, man := range report.Manifests {
		if man.Status == archive.VerifyUnreadable || man.Status == archive.VerifyInvalid {
			reason := string(man.Status)
			if man.Error != "" {
				reason += ": " + man.Error
			}
			out.Failed = append(out.Failed, vaultVerifyFailureDTO{ID: man.RevisionID, Reason: reason})
		}
	}
	writeJSON(w, http.StatusOK, out)
}

type vaultBackupDTO struct {
	Name      string `json:"name"`
	SHA256    string `json:"sha256"`
	Bytes     int64  `json:"bytes"`
	CreatedAt string `json:"createdAt"`
}

type vaultBackupListDTO struct {
	Backups []vaultBackupDTO `json:"backups"`
}

func (s *Server) backupsDir() string {
	return filepath.Join(filepath.Dir(s.vaultRoot), filepath.Base(s.vaultRoot)+"-backups")
}

func (s *Server) handleBackupVault(w http.ResponseWriter, r *http.Request) {
	// One backup at a time: a second concurrent request is a 409, not a queue.
	if !s.backupActive.CompareAndSwap(false, true) {
		writeError(w, &APIError{Code: CodeConflict, Message: "a backup is already running", Status: http.StatusConflict})
		return
	}
	defer s.backupActive.Store(false)

	dir := s.backupsDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		writeError(w, &APIError{Code: CodeInternal, Message: "create backups dir: " + err.Error(), Status: http.StatusInternalServerError})
		return
	}
	name := time.Now().UTC().Format("20060102-150405") + ".tar.gz"
	dest := filepath.Join(dir, name)
	if _, err := archive.BackupVault(r.Context(), s.vaultRoot, dest); err != nil {
		writeError(w, &APIError{Code: CodeInternal, Message: "backup vault: " + err.Error(), Status: http.StatusInternalServerError})
		return
	}
	dto, ok := statBackup(dest)
	if !ok {
		writeError(w, &APIError{Code: CodeInternal, Message: "backup vault: unreadable archive", Status: http.StatusInternalServerError})
		return
	}
	writeJSON(w, http.StatusCreated, dto)
}

func (s *Server) handleListVaultBackups(w http.ResponseWriter, _ *http.Request) {
	out := vaultBackupListDTO{Backups: []vaultBackupDTO{}}
	entries, err := os.ReadDir(s.backupsDir())
	if err != nil {
		if os.IsNotExist(err) {
			writeJSON(w, http.StatusOK, out)
			return
		}
		writeError(w, &APIError{Code: CodeInternal, Message: "list backups: " + err.Error(), Status: http.StatusInternalServerError})
		return
	}
	type stamped struct {
		dto vaultBackupDTO
		at  time.Time
	}
	var all []stamped
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".tar.gz") {
			continue
		}
		dto, ok := statBackup(filepath.Join(s.backupsDir(), e.Name()))
		if !ok {
			continue
		}
		info, serr := e.Info()
		at := time.Time{}
		if serr == nil {
			at = info.ModTime()
		}
		all = append(all, stamped{dto: dto, at: at})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].at.After(all[j].at) })
	for _, item := range all {
		out.Backups = append(out.Backups, item.dto)
	}
	writeJSON(w, http.StatusOK, out)
}

// statBackup hashes a written archive and reads its embedded manifest for the
// accurate creation time.
func statBackup(path string) (vaultBackupDTO, bool) {
	f, err := os.Open(path)
	if err != nil {
		return vaultBackupDTO{}, false
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	size, err := io.Copy(h, f)
	if err != nil {
		return vaultBackupDTO{}, false
	}
	_ = f.Close()
	dto := vaultBackupDTO{
		Name:   filepath.Base(path),
		SHA256: hex.EncodeToString(h.Sum(nil)),
		Bytes:  size,
	}
	if manifest, merr := archive.ReadBackupManifest(path); merr == nil && !manifest.CreatedAt.IsZero() {
		dto.CreatedAt = formatTimeUTC(manifest.CreatedAt)
	} else {
		if info, ierr := os.Stat(path); ierr == nil {
			dto.CreatedAt = formatTimeUTC(info.ModTime())
		} else {
			dto.CreatedAt = formatTimeUTC(time.Now())
		}
	}
	return dto, true
}

// vaultLimitParam parses the shared limit query param (default 50, max 500).
func vaultLimitParam(r *http.Request) (int, error) {
	raw := r.URL.Query().Get("limit")
	if raw == "" {
		return 50, nil
	}
	limit := 0
	if _, err := fmt.Sscanf(raw, "%d", &limit); err != nil {
		return 0, &APIError{Code: CodeValidation, Message: "limit must be an integer", Status: http.StatusBadRequest}
	}
	if limit <= 0 {
		return 50, nil
	}
	if limit > 500 {
		return 0, &APIError{Code: CodeValidation, Message: "limit exceeds maximum of 500", Status: http.StatusBadRequest}
	}
	return limit, nil
}

// emitStage publishes a single non-terminal event through a task emitter, used
// for library-task warnings that are not engine events.
func emitStage(emit taskEmitter, kind, stage, detail string) {
	_ = emit.hub.PublishEngine(emit.id, engine.Event{
		Kind:   engine.EventKind(kind),
		Stage:  engine.Stage(stage),
		Detail: detail,
	}, false)
}

func formatTimeUTC(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format("2006-01-02T15:04:05Z07:00")
}
