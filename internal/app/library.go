package app

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/sk3y04/tansu/internal/archive"
	"github.com/sk3y04/tansu/internal/blobstore"
	"github.com/sk3y04/tansu/internal/catalog"
	"github.com/sk3y04/tansu/internal/citation"
	"github.com/sk3y04/tansu/internal/collection"
	"github.com/sk3y04/tansu/internal/dispatcher"
	"github.com/sk3y04/tansu/internal/event"
	"github.com/sk3y04/tansu/internal/manifest"
	"github.com/sk3y04/tansu/internal/session"
	"github.com/sk3y04/tansu/internal/watch"
)

// CollectionDTO is one collection summary.
type CollectionDTO struct {
	Name           string `json:"name"`
	URL            string `json:"url"`
	Site           string `json:"site,omitempty"`
	AddedAt        string `json:"addedAt,omitempty"`
	LastSyncAt     string `json:"lastSyncAt,omitempty"`
	LastSyncStatus string `json:"lastSyncStatus,omitempty"`
	SeenCount      int    `json:"seenCount,omitempty"`
}

// CollectionListDTO is the collection list response.
type CollectionListDTO struct {
	Collections []CollectionDTO `json:"collections"`
}

// CollectionInput is the create-collection payload.
type CollectionInput struct {
	Name string `json:"name"`
	URL  string `json:"url"`
	Site string `json:"site,omitempty"`
}

func toCollectionDTO(c collection.Collection) CollectionDTO {
	dto := CollectionDTO{Name: c.Name, URL: c.URL, Site: c.Site}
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

// ListCollections lists configured sources.
func (s *Service) ListCollections() (CollectionListDTO, error) {
	cols, err := collection.List()
	if err != nil {
		return CollectionListDTO{}, fmt.Errorf("list collections: %w", err)
	}
	out := CollectionListDTO{Collections: []CollectionDTO{}}
	for _, c := range cols {
		out.Collections = append(out.Collections, toCollectionDTO(c))
	}
	return out, nil
}

// AddCollection validates and persists a collection.
func (s *Service) AddCollection(in CollectionInput) (CollectionDTO, error) {
	name := strings.TrimSpace(in.Name)
	rawURL := strings.TrimSpace(in.URL)
	if name == "" || rawURL == "" {
		return CollectionDTO{}, NewError("validation", "name and url are required")
	}
	site := strings.TrimSpace(in.Site)
	if site == "" {
		if st, err := dispatcher.Classify(rawURL); err == nil {
			site = st.String()
		}
	}
	if err := collection.Add(name, rawURL, site, s.LibraryConfig()); err != nil {
		return CollectionDTO{}, NewError("validation", err.Error())
	}
	c, err := collection.Get(name)
	if err != nil {
		return CollectionDTO{}, fmt.Errorf("reload collection: %w", err)
	}
	return toCollectionDTO(c), nil
}

// DeleteCollection removes a collection, returning not_found when absent.
func (s *Service) DeleteCollection(name string) error {
	if _, err := collection.Get(name); err != nil {
		return NewError("not_found", "no such collection")
	}
	if err := collection.Remove(name); err != nil {
		return fmt.Errorf("delete collection: %w", err)
	}
	return nil
}

// EnsureCollection verifies a collection exists.
func (s *Service) EnsureCollection(name string) error {
	if _, err := collection.Get(name); err != nil {
		return NewError("not_found", "no such collection")
	}
	return nil
}

// SyncCollection runs a collection sync with event progress, recording
// captures for the vault.
func (s *Service) SyncCollection(ctx context.Context, name string, events event.Sink) (*collection.SyncResult, error) {
	if _, err := collection.Get(name); err != nil {
		return nil, NewError("not_found", "no such collection")
	}
	return collection.Sync(ctx, name, collection.SyncOptions{Record: true, Events: events})
}

// WatchDTO is one watch subscription summary.
type WatchDTO struct {
	Name              string `json:"name"`
	URL               string `json:"url"`
	AddedAt           string `json:"addedAt,omitempty"`
	LastRunAt         string `json:"lastRunAt,omitempty"`
	LastRunStatus     string `json:"lastRunStatus,omitempty"`
	LastRunDurationMs int64  `json:"lastRunDurationMs,omitempty"`
}

// WatchListDTO is the watch list response.
type WatchListDTO struct {
	Watches []WatchDTO `json:"watches"`
}

// WatchInput is the create-watch payload.
type WatchInput struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

func toWatchDTO(sub watch.Subscription) WatchDTO {
	dto := WatchDTO{Name: sub.Name, URL: sub.URL, LastRunStatus: sub.LastRunStatus}
	if !sub.CreatedAt.IsZero() {
		dto.AddedAt = formatTimeUTC(sub.CreatedAt)
	}
	if !sub.LastRunAt.IsZero() {
		dto.LastRunAt = formatTimeUTC(sub.LastRunAt)
	}
	dto.LastRunDurationMs = sub.LastRunDuration.Milliseconds()
	return dto
}

// ListWatches lists watch subscriptions.
func (s *Service) ListWatches() (WatchListDTO, error) {
	subs, err := watch.List()
	if err != nil {
		return WatchListDTO{}, fmt.Errorf("list watches: %w", err)
	}
	out := WatchListDTO{Watches: []WatchDTO{}}
	for _, sub := range subs {
		out.Watches = append(out.Watches, toWatchDTO(sub))
	}
	return out, nil
}

// AddWatch validates and persists a watch subscription.
func (s *Service) AddWatch(in WatchInput) (WatchDTO, error) {
	name := strings.TrimSpace(in.Name)
	rawURL := strings.TrimSpace(in.URL)
	if name == "" || rawURL == "" {
		return WatchDTO{}, NewError("validation", "name and url are required")
	}
	if err := watch.Add(name, rawURL, s.LibraryConfig()); err != nil {
		return WatchDTO{}, NewError("validation", err.Error())
	}
	sub, err := watch.Get(name)
	if err != nil {
		return WatchDTO{}, fmt.Errorf("reload watch: %w", err)
	}
	return toWatchDTO(sub), nil
}

// DeleteWatch removes a watch subscription.
func (s *Service) DeleteWatch(name string) error {
	if _, err := watch.Get(name); err != nil {
		return NewError("not_found", "no such watch")
	}
	if err := watch.Remove(name); err != nil {
		return fmt.Errorf("delete watch: %w", err)
	}
	return nil
}

// EnsureWatch verifies a watch subscription exists.
func (s *Service) EnsureWatch(name string) error {
	if _, err := watch.Get(name); err != nil {
		return NewError("not_found", "no such watch")
	}
	return nil
}

// RunWatch runs one watch subscription and records its status transition.
func (s *Service) RunWatch(ctx context.Context, name string, events event.Sink) (done, failed int, err error) {
	sub, err := watch.Get(name)
	if err != nil {
		return 0, 0, NewError("not_found", "no such watch")
	}
	if _, err := watch.MarkInterruptedIfRunning(name); err != nil {
		return 0, 0, err
	}
	sess, err := session.OpenOrCreate("watch-"+name, sub.Options)
	if err != nil {
		return 0, 0, fmt.Errorf("create session: %w", err)
	}
	if err := watch.MarkRunWithStatus(name, 0, "running"); err != nil {
		return 0, 0, err
	}
	opts := dispatcher.Options{Config: sub.Options, Reporter: sess, Events: events, NoHistory: true}
	started := time.Now()
	dlErr := Download(ctx, []string{sub.URL}, "", opts)
	status := "success"
	done, failed = 1, 0
	if dlErr != nil {
		status = "failed"
		done, failed = 0, 1
	}
	if err := watch.MarkRunWithStatus(name, time.Since(started), status); err != nil {
		return done, failed, err
	}
	return done, failed, dlErr
}

// ArchiveURLInput is the archive-url payload.
type ArchiveURLInput struct {
	URL          string `json:"url"`
	Quality      string `json:"quality,omitempty"`
	AudioOnly    bool   `json:"audioOnly,omitempty"`
	Extractor    string `json:"extractor,omitempty"`
	MaxItems     int    `json:"maxItems,omitempty"`
	IncludePosts bool   `json:"includePosts,omitempty"`
}

// ArchiveImportInput is the archive-import payload.
type ArchiveImportInput struct {
	Source string `json:"source"`
	Verify *bool  `json:"verify,omitempty"`
}

var archiveQualities = map[string]bool{"best": true, "1080": true, "720": true, "480": true}

// ValidateArchiveURL validates and normalizes the archive-url request.
func (s *Service) ValidateArchiveURL(in ArchiveURLInput) (ArchiveURLInput, error) {
	rawURL := strings.TrimSpace(in.URL)
	if rawURL == "" {
		return in, NewError("validation", "url is required")
	}
	in.URL = rawURL
	if q := strings.ToLower(strings.TrimSpace(in.Quality)); q != "" {
		if !archiveQualities[q] {
			return in, NewError("validation", "quality must be one of best, 1080, 720, 480")
		}
		in.Quality = q
	}
	if in.MaxItems < 0 {
		return in, NewError("validation", "maxItems must not be negative")
	}
	extractorID, err := NormalizeExtractor(in.Extractor)
	if err != nil {
		return in, err
	}
	if err := ValidateExtractorURL(extractorID, rawURL); err != nil {
		return in, err
	}
	in.Extractor = extractorID
	if _, err := dispatcher.Classify(rawURL); err != nil {
		return in, NewError("validation", "classify: "+err.Error())
	}
	return in, nil
}

// RunArchiveURL downloads a URL, records the capture and ingests it into the
// vault. The request must have passed ValidateArchiveURL.
func (s *Service) RunArchiveURL(ctx context.Context, in ArchiveURLInput, events event.Sink) (int, error) {
	cfg := s.LibraryConfig()
	if q := strings.ToLower(strings.TrimSpace(in.Quality)); q != "" {
		cfg.Quality = q
	}
	if in.AudioOnly {
		cfg.AudioOnly = true
	}
	if in.MaxItems > 0 {
		cfg.PostLimit = in.MaxItems
	}
	if in.IncludePosts {
		cfg.IncludePosts = true
	}
	cfg.Extractor = in.Extractor
	site, err := dispatcher.Classify(in.URL)
	if err != nil {
		return 0, NewError("validation", "classify: "+err.Error())
	}
	opts := dispatcher.Options{Config: cfg, NoHistory: true, Events: events}
	m, err := dispatcher.Scan(ctx, in.URL, opts)
	if err != nil {
		return 0, fmt.Errorf("scan: %w", err)
	}
	sessName := fmt.Sprintf("archive-url-%d", time.Now().Unix())
	sess, err := session.OpenOrCreate(sessName, cfg)
	if err != nil {
		return 0, fmt.Errorf("create session: %w", err)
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
	if err := Download(ctx, urls, "", opts); err != nil {
		return 0, fmt.Errorf("download: %w", err)
	}
	runPath, _, err := collection.RecordCaptures(cfg.OutputDir, in.URL, site.String(), cfg, sessName, urlToItem)
	if err != nil {
		return 0, fmt.Errorf("record capture: %w", err)
	}
	if err := s.IngestRuns(ctx, cfg.OutputDir, []string{runPath}, archive.Source{URL: in.URL, Kind: archive.SourceURL, Reference: in.URL}); err != nil {
		return 0, err
	}
	return len(urls), nil
}

// ArchiveImportPlan is the validated import input, resolved before a
// background task starts so unknown sources and empty manifests fail
// synchronously as 4xx.
type ArchiveImportPlan struct {
	dir    string
	runs   []string
	source string
	verify bool
}

// ValidateArchiveImport resolves the source directory and capture manifests.
func (s *Service) ValidateArchiveImport(in ArchiveImportInput) (*ArchiveImportPlan, error) {
	source := strings.TrimSpace(in.Source)
	if source == "" {
		return nil, NewError("validation", "source is required")
	}
	dir, ok := s.ResolveImportSource(source)
	if !ok {
		return nil, NewError("not_found", "unknown import source")
	}
	runs, err := manifest.ListRunManifests(dir)
	if err != nil {
		return nil, NewError("not_found", "list runs: "+err.Error())
	}
	if len(runs) == 0 {
		return nil, NewError("validation", "no capture manifests found in source")
	}
	verify := in.Verify == nil || *in.Verify
	return &ArchiveImportPlan{dir: dir, runs: runs, source: source, verify: verify}, nil
}

// RunArchiveImport verifies (optionally) and ingests a validated import plan.
func (s *Service) RunArchiveImport(ctx context.Context, plan *ArchiveImportPlan, events event.Sink) (int, error) {
	if plan.verify {
		results, err := manifest.VerifyCaptureDir(plan.dir)
		if err != nil {
			publishWarning(events, "verify", "verify: "+err.Error())
		} else {
			bad := 0
			for _, res := range results {
				if !res.OK && !res.Missing {
					bad++
				}
			}
			if bad > 0 {
				publishWarning(events, "verify", fmt.Sprintf("%d item(s) failed re-hash", bad))
			}
		}
	}
	if err := s.IngestRuns(ctx, plan.dir, plan.runs, archive.Source{URL: plan.dir, Kind: archive.SourceImport, Reference: plan.source}); err != nil {
		return 0, err
	}
	return len(plan.runs), nil
}

func publishWarning(events event.Sink, stage, detail string) {
	if events == nil {
		return
	}
	event.Emit(context.Background(), events, event.Event{Kind: event.KindWarning, Stage: event.Stage(stage), Detail: detail})
}

// ResolveImportSource maps an import source to a directory: a registered root
// name ("downloads") or an opaque file id resolving to a directory.
func (s *Service) ResolveImportSource(source string) (string, bool) {
	if source == FileRootDownloads {
		if info, err := os.Stat(s.captureRoot); err == nil && info.IsDir() {
			return s.captureRoot, true
		}
		return "", false
	}
	rel, rootID, ok := DecodeFileID(source)
	if !ok || rootID != FileRootDownloads {
		return "", false
	}
	root, known := s.fileRoots[FileRootDownloads]
	if !known {
		return "", false
	}
	cleanRoot := filepath.Clean(root)
	path := filepath.Clean(filepath.Join(root, filepath.FromSlash(rel)))
	if path != cleanRoot && !strings.HasPrefix(path, cleanRoot+string(os.PathSeparator)) {
		return "", false
	}
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return "", false
	}
	return path, true
}

// IngestRuns archives run capture manifests into the vault.
func (s *Service) IngestRuns(ctx context.Context, outputDir string, runs []string, src archive.Source) error {
	vaultRoot := s.vaultRoot
	colName := s.collection
	bs := blobstore.New(vaultRoot)
	ingestOpts := archive.IngestOptions{
		VaultRoot:      vaultRoot,
		CollectionName: colName,
		Source:         src,
		Tool:           "tansu",
	}
	now := time.Now()
	col := archive.Collection{Name: colName, VaultRoot: vaultRoot, CreatedAt: now, UpdatedAt: now}
	if err := catalog.UpsertCollection(vaultRoot, col); err != nil {
		return fmt.Errorf("save collection: %w", err)
	}
	if catalog.HasStore() {
		if err := catalog.Store().UpsertCollection(ctx, col); err != nil {
			s.logger.Warn("pg collection write failed", "err", err)
		}
	}
	for _, runPath := range runs {
		cm, err := manifest.ReadCaptureManifest(runPath)
		if err != nil {
			s.logger.Warn("skipping run manifest", "err", err)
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
				s.logger.Warn("pg revision write failed", "err", err)
			}
		}
	}
	return nil
}

// VaultCaptureDTO is one capture summary with opaque ids and no raw paths.
type VaultCaptureDTO struct {
	ID         string `json:"id"`
	URL        string `json:"url,omitempty"`
	Site       string `json:"site,omitempty"`
	CapturedAt string `json:"capturedAt,omitempty"`
	Title      string `json:"title,omitempty"`
	Bytes      int64  `json:"bytes,omitempty"`
	ItemCount  int    `json:"itemCount,omitempty"`
}

// VaultOverviewDTO is the vault browse response.
// VaultOverviewDTO is the vault browse response.
type VaultOverviewDTO struct {
	Captures   []VaultCaptureDTO `json:"captures"`
	TotalBytes int64             `json:"totalBytes"`
	Truncated  bool              `json:"truncated,omitempty"`
}

// VaultSearchDTO is the vault search response.
type VaultSearchDTO struct {
	Results       []VaultCaptureDTO `json:"results"`
	SearchBackend string            `json:"searchBackend"`
}

// VaultCollectionsDTO lists vault collections and revision ids.
// VaultCollectionsDTO lists vault collections and revision ids.
type VaultCollectionsDTO struct {
	Collections []VaultCollectionDTO `json:"collections"`
	Revisions   []string             `json:"revisions"`
}

// VaultCollectionDTO is one vault collection summary.
type VaultCollectionDTO struct {
	Name      string `json:"name"`
	Revisions int    `json:"revisions,omitempty"`
	Captures  int    `json:"captures,omitempty"`
}

// CaptureManifestDTO is the capture manifest detail response.
// CaptureManifestDTO is the capture manifest detail response.
type CaptureManifestDTO struct {
	ID         string            `json:"id"`
	URL        string            `json:"url,omitempty"`
	Site       string            `json:"site,omitempty"`
	CapturedAt string            `json:"capturedAt,omitempty"`
	Items      []ManifestItemDTO `json:"items"`
	Checksums  map[string]string `json:"checksums,omitempty"`
	Citations  []CitationDTO     `json:"citations,omitempty"`
}

// ManifestItemDTO is one item inside a capture manifest.
// ManifestItemDTO is one item inside a capture manifest.
type ManifestItemDTO struct {
	URL            string `json:"url,omitempty"`
	Title          string `json:"title,omitempty"`
	Kind           string `json:"kind,omitempty"`
	DownloadedPath string `json:"downloadedPath,omitempty"`
	Bytes          int64  `json:"bytes,omitempty"`
	SHA256         string `json:"sha256,omitempty"`
	ExternalID     string `json:"externalId,omitempty"`
	Status         string `json:"status,omitempty"`
}

// CitationDTO is one citation attached to a capture manifest.
// CitationDTO is one citation attached to a capture manifest.
type CitationDTO struct {
	Collection string `json:"collection"`
	RevisionID string `json:"revisionId"`
	EntityID   string `json:"entityId"`
	Title      string `json:"title,omitempty"`
	URL        string `json:"url,omitempty"`
	Reference  string `json:"reference"`
	Markdown   string `json:"markdown,omitempty"`
}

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

func listVaultCaptures(captureRoot string, limit int) ([]vaultCaptureEntry, int64, bool, error) {
	runsDir := filepath.Join(captureRoot, manifest.TansuDir, "runs")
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
			continue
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

func captureDTOFor(entry vaultCaptureEntry) VaultCaptureDTO {
	cm := entry.manifest
	dto := VaultCaptureDTO{ID: entry.id, URL: cm.SourceURL, Site: cm.Site, ItemCount: len(cm.Items)}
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

// BrowseVault returns recent captures from the configured capture root.
func (s *Service) BrowseVault(limit int) (VaultOverviewDTO, error) {
	entries, totalBytes, truncated, err := listVaultCaptures(s.captureRoot, limit)
	if err != nil {
		return VaultOverviewDTO{}, fmt.Errorf("browse vault: %w", err)
	}
	out := VaultOverviewDTO{Captures: []VaultCaptureDTO{}, TotalBytes: totalBytes, Truncated: truncated}
	for _, entry := range entries {
		out.Captures = append(out.Captures, captureDTOFor(entry))
	}
	return out, nil
}

// SearchVault searches captures via PostgreSQL FTS when configured, else the
// manifest fallback mirroring engine.VaultSearch.
func (s *Service) SearchVault(ctx context.Context, q string, limit int) (VaultSearchDTO, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return VaultSearchDTO{}, NewError("validation", "q is required")
	}
	out := VaultSearchDTO{Results: []VaultCaptureDTO{}, SearchBackend: "manifest_fallback"}
	if catalog.HasStore() {
		res, err := catalog.Store().Search(ctx, q, catalog.SearchOptions{Limit: limit})
		if err != nil {
			return VaultSearchDTO{}, fmt.Errorf("search vault: %w", err)
		}
		out.SearchBackend = "postgres_fts"
		for _, hit := range res.Hits {
			out.Results = append(out.Results, VaultCaptureDTO{
				ID:         citation.Short(hit.RevisionID, hit.EntityID),
				URL:        hit.URL,
				Site:       hit.Kind,
				CapturedAt: formatTimeUTC(hit.CapturedAt),
				Title:      hit.Title,
			})
		}
		return out, nil
	}
	entries, _, _, err := listVaultCaptures(s.captureRoot, 0)
	if err != nil {
		return VaultSearchDTO{}, fmt.Errorf("search vault: %w", err)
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
	return out, nil
}

// ListVaultCollections returns vault collections and revision ids.
func (s *Service) ListVaultCollections() (VaultCollectionsDTO, error) {
	cols, err := catalog.LoadCollections(s.vaultRoot)
	if err != nil {
		return VaultCollectionsDTO{}, fmt.Errorf("load collections: %w", err)
	}
	revs, err := catalog.ListRevisions(s.vaultRoot)
	if err != nil {
		return VaultCollectionsDTO{}, fmt.Errorf("list revisions: %w", err)
	}
	out := VaultCollectionsDTO{Collections: []VaultCollectionDTO{}, Revisions: []string{}}
	for _, c := range cols {
		out.Collections = append(out.Collections, VaultCollectionDTO{Name: c.Name})
	}
	out.Revisions = append(out.Revisions, revs...)
	return out, nil
}

// GetCaptureManifest returns a capture manifest with offline citations.
func (s *Service) GetCaptureManifest(id string) (CaptureManifestDTO, error) {
	path, ok := decodeCaptureID(s.captureRoot, id)
	if !ok {
		return CaptureManifestDTO{}, NewError("not_found", "no such capture")
	}
	cm, err := manifest.ReadCaptureManifest(path)
	if err != nil {
		return CaptureManifestDTO{}, NewError("not_found", "no such capture")
	}
	dto := CaptureManifestDTO{
		ID:        id,
		URL:       cm.SourceURL,
		Site:      cm.Site,
		Items:     []ManifestItemDTO{},
		Checksums: map[string]string{},
	}
	if !cm.DownloadedAt.IsZero() {
		dto.CapturedAt = formatTimeUTC(cm.DownloadedAt)
	}
	for _, item := range cm.Items {
		dto.Items = append(dto.Items, ManifestItemDTO{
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
	return dto, nil
}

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

func (s *Service) resolveCitations(cm *manifest.CaptureManifest) []CitationDTO {
	if cm.SourceURL == "" {
		return nil
	}
	revIDs, err := catalog.ListRevisions(s.vaultRoot)
	if err != nil || len(revIDs) == 0 {
		return nil
	}
	colName := s.collection
	for _, revID := range revIDs {
		rev, rerr := archive.ReadRevision(s.vaultRoot, revID)
		if rerr != nil || rev == nil {
			continue
		}
		if rev.Source.Reference != cm.SourceURL && rev.Source.URL != cm.SourceURL {
			continue
		}
		var out []CitationDTO
		for i := range rev.Entities {
			ref := citation.FromEntity(colName, rev.ID, &rev.Entities[i])
			out = append(out, CitationDTO{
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

// VaultVerifyFailureDTO reports one failed vault object.
// VaultVerifyFailureDTO reports one failed vault object.
type VaultVerifyFailureDTO struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

// VaultVerifyDTO is the vault verify response.
type VaultVerifyDTO struct {
	Verified int                     `json:"verified"`
	Failed   []VaultVerifyFailureDTO `json:"failed"`
	Missing  []string                `json:"missing"`
}

// VerifyVault re-hashes the vault.
func (s *Service) VerifyVault() (VaultVerifyDTO, error) {
	report, err := archive.VerifyVault(s.vaultRoot)
	if err != nil {
		return VaultVerifyDTO{}, fmt.Errorf("verify vault: %w", err)
	}
	out := VaultVerifyDTO{Verified: report.OK, Failed: []VaultVerifyFailureDTO{}, Missing: []string{}}
	for _, blob := range report.Blobs {
		switch blob.Status {
		case archive.VerifyMissing:
			out.Missing = append(out.Missing, blob.Sha256)
		case archive.VerifyMismatch, archive.VerifyUnreadable, archive.VerifyInvalid:
			reason := string(blob.Status)
			if blob.Error != "" {
				reason += ": " + blob.Error
			}
			out.Failed = append(out.Failed, VaultVerifyFailureDTO{ID: blob.Sha256, Reason: reason})
		}
	}
	for _, man := range report.Manifests {
		if man.Status == archive.VerifyUnreadable || man.Status == archive.VerifyInvalid {
			reason := string(man.Status)
			if man.Error != "" {
				reason += ": " + man.Error
			}
			out.Failed = append(out.Failed, VaultVerifyFailureDTO{ID: man.RevisionID, Reason: reason})
		}
	}
	return out, nil
}

// VaultBackupDTO describes one backup archive.
// VaultBackupDTO describes one backup archive.
type VaultBackupDTO struct {
	Name      string `json:"name"`
	SHA256    string `json:"sha256"`
	Bytes     int64  `json:"bytes"`
	CreatedAt string `json:"createdAt"`
}

// VaultBackupListDTO is the backups listing response.
type VaultBackupListDTO struct {
	Backups []VaultBackupDTO `json:"backups"`
}

func (s *Service) backupsDir() string {
	return filepath.Join(filepath.Dir(s.vaultRoot), filepath.Base(s.vaultRoot)+"-backups")
}

// BackupVault writes one tar.gz backup next to the vault, refusing concurrent
// backups with conflict.
func (s *Service) BackupVault(ctx context.Context) (VaultBackupDTO, error) {
	if !s.tryStartBackup() {
		return VaultBackupDTO{}, NewError("conflict", "a backup is already running")
	}
	defer s.finishBackup()

	dir := s.backupsDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return VaultBackupDTO{}, fmt.Errorf("create backups dir: %w", err)
	}
	name := time.Now().UTC().Format("20060102-150405") + ".tar.gz"
	dest := filepath.Join(dir, name)
	if _, err := archive.BackupVault(ctx, s.vaultRoot, dest); err != nil {
		return VaultBackupDTO{}, fmt.Errorf("backup vault: %w", err)
	}
	dto, ok := statBackup(dest)
	if !ok {
		return VaultBackupDTO{}, NewError("internal", "backup vault: unreadable archive")
	}
	return dto, nil
}

// ListVaultBackups lists backup archives newest first.
func (s *Service) ListVaultBackups() (VaultBackupListDTO, error) {
	out := VaultBackupListDTO{Backups: []VaultBackupDTO{}}
	entries, err := os.ReadDir(s.backupsDir())
	if err != nil {
		if os.IsNotExist(err) {
			return out, nil
		}
		return VaultBackupListDTO{}, fmt.Errorf("list backups: %w", err)
	}
	type stamped struct {
		dto VaultBackupDTO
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
	return out, nil
}

func statBackup(path string) (VaultBackupDTO, bool) {
	f, err := os.Open(path)
	if err != nil {
		return VaultBackupDTO{}, false
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	size, err := io.Copy(h, f)
	if err != nil {
		return VaultBackupDTO{}, false
	}
	_ = f.Close()
	dto := VaultBackupDTO{
		Name:   filepath.Base(path),
		SHA256: hex.EncodeToString(h.Sum(nil)),
		Bytes:  size,
	}
	if bm, merr := archive.ReadBackupManifest(path); merr == nil && !bm.CreatedAt.IsZero() {
		dto.CreatedAt = formatTimeUTC(bm.CreatedAt)
	} else if info, ierr := os.Stat(path); ierr == nil {
		dto.CreatedAt = formatTimeUTC(info.ModTime())
	} else {
		dto.CreatedAt = formatTimeUTC(time.Now())
	}
	return dto, true
}
