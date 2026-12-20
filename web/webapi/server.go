package webapi

import (
	"context"
	"crypto/subtle"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/sk3y04/provenance-engine/engine"
	"github.com/sk3y04/provenance-engine/internal/catalog"
	"github.com/sk3y04/provenance-engine/internal/config"
	"github.com/sk3y04/provenance-engine/internal/filelock"
	"github.com/sk3y04/provenance-engine/internal/torrentqueue"
	"github.com/sk3y04/provenance-engine/internal/version"
)

// defaultBodyLimit is the JSON body ceiling for every route except the ones
// that opt into a larger limit (torrent inspect: 8 MiB for .torrent uploads).
const defaultBodyLimit int64 = 1 << 20

// Config wires the server. Everything optional degrades to a documented
// state instead of failing: the UI states *why* an action is unavailable.
type Config struct {
	// Engine drives capture in-process. Required for /v1/jobs and
	// /v1/capabilities tool status; nil makes those subsystems degraded.
	Engine Engine
	// NewEngine builds a per-job engine override (cookie consent). Defaults
	// to engine.New; tests may inject a fake.
	NewEngine func(cfg engine.Config) (Engine, error)
	// SessionConfig is the download configuration new sessions are created
	// with (output dir, quality, concurrency, ...).
	SessionConfig config.Config
	// VaultRoot is the durable vault (revisions, blobs, collections.json) that
	// archive-url/archive-import ingest into and that verify/backup/collections
	// read. Empty defaults to ./provenance-vault, matching the CLI.
	VaultRoot string
	// ArchiveCollection is the vault collection name archive tasks write into.
	// Empty defaults to "default".
	ArchiveCollection string
	// SoulseekSettingsPath is the slskd settings file soulseek reads/writes.
	// Empty falls back to the CLI default (DefaultSoulseekProfilePath); tests
	// point it at a temp file.
	SoulseekSettingsPath string
	// StateDir anchors server-owned state (runner locks). Empty falls back to
	// the user cache dir, mirroring the session store's resolution.
	StateDir string
	// Dist is the embedded SPA tree (web.Dist()); nil serves the API-only
	// hint page at /.
	Dist fs.FS
	// Token is the shared bearer token. Empty means auth is disabled
	// (explicit dev wiring only); production serve always sets one.
	Token string
	// ListenAddr is the bound address, echoed by /v1/health.
	ListenAddr string
	// StartedAt anchors uptime reporting.
	StartedAt time.Time
	// Logger receives the redacted access log. Defaults to slog.Default().
	Logger *slog.Logger
	// Subsystems reports per-subsystem runner ownership for /v1/capabilities.
	// Nil means "unknown" → reported as starting.
	Subsystems func() []SubsystemState
}

// SubsystemState is the contract's degraded-state DTO.
type SubsystemState struct {
	Subsystem string `json:"subsystem"`
	State     string `json:"state"`
	Reason    string `json:"reason,omitempty"`
}

// Server is the configured web transport.
type Server struct {
	cfg       Config
	hub       *Hub
	router    chi.Router
	engine    Engine
	newEngine func(cfg engine.Config) (Engine, error)
	jobs      *jobRegistry

	// captureRoot is the absolute download/output directory library tasks
	// record captures into and the vault browse walks. vaultRoot is the
	// absolute durable-vault directory (revisions, blobs, collections).
	// fileRoots maps the opaque file-browser root ids to absolute paths.
	captureRoot string
	vaultRoot   string
	fileRoots   map[string]string
	// backupActive guards against a concurrent vault backup (409, not a queue).
	backupActive atomic.Bool
	// torrentStore is the durable torrent queue under captureRoot;
	// torrentRunnerOwned records whether this server's runner holds the lock.
	torrentStore       *torrentqueue.Store
	torrentRunnerOwned bool
	// encodeJobs is the in-memory encode job registry (list/get); the SSE hub
	// streams their progress under synthetic encode-* ids.
	encodeJobs   map[string]*encodeJob
	encodeJobsMu sync.Mutex
	// updateCheckEndpoint is the releases API the update check queries; a test
	// points it at an httptest fake.
	updateCheckEndpoint string
	// settings is the in-memory effective download configuration that the
	// settings routes read and patch; settingsTimeout has no config.Config field
	// and is tracked separately.
	settingsMu      sync.Mutex
	settings        config.Config
	settingsTimeout int
	// Soulseek roots and state: settings file, durable job records, curated
	// shares, the single-flight search map and the in-memory watch settings.
	soulseekSettingsPath string
	soulseekJobsRoot     string
	soulseekSharesRoot   string
	ssearchMu            sync.Mutex
	ssearchInflight      map[string]*soulseekSearchCall
	swatchMu             sync.Mutex
	swatchEnabled        bool
	swatchInterval       int

	runnerLock       *filelock.Lock
	runnerLockHeld   bool
	runnerLockReason string
}

// New constructs the server and its router.
func New(cfg Config) *Server {
	if cfg.StartedAt.IsZero() {
		cfg.StartedAt = time.Now()
	}
	if cfg.Logger == nil {
		slogHandler := slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo})
		cfg.Logger = slog.New(slogHandler)
	}
	if cfg.NewEngine == nil {
		cfg.NewEngine = func(c engine.Config) (Engine, error) { return engine.New(c) }
	}
	// Resolve the library roots to absolute paths so downloads, RecordCaptures
	// and the vault browse all resolve against the same directories regardless
	// of how the server was launched.
	vaultRoot := strings.TrimSpace(cfg.VaultRoot)
	if vaultRoot == "" {
		vaultRoot = "./provenance-vault"
	}
	if abs, aerr := filepath.Abs(vaultRoot); aerr == nil {
		vaultRoot = abs
	}
	archiveCollection := strings.TrimSpace(cfg.ArchiveCollection)
	if archiveCollection == "" {
		archiveCollection = "default"
	}
	cfg.VaultRoot = vaultRoot
	cfg.ArchiveCollection = archiveCollection

	captureRoot := strings.TrimSpace(cfg.SessionConfig.OutputDir)
	if captureRoot == "" {
		captureRoot = "."
	}
	if abs, aerr := filepath.Abs(captureRoot); aerr == nil {
		captureRoot = abs
	}

	s := &Server{
		cfg:         cfg,
		hub:         NewHub(),
		engine:      cfg.Engine,
		newEngine:   cfg.NewEngine,
		jobs:        newJobRegistry(),
		captureRoot: captureRoot,
		vaultRoot:   vaultRoot,
		fileRoots:   map[string]string{fileRootDownloads: captureRoot},
	}
	s.acquireRunnerLock()
	// The torrent queue lives under the download root so torrent payloads land
	// in the tree the file browser serves. A failure here degrades the torrent
	// routes to 503 rather than refusing to start.
	if store, terr := torrentqueue.OpenStore(captureRoot); terr == nil {
		s.torrentStore = store
	} else {
		cfg.Logger.Warn("torrent queue store unavailable", "err", terr)
	}
	// Soulseek keeps its job/share roots under the download root and reads/writes
	// the slskd settings file (CLI-shared in production, a temp file in tests).
	soulseekRoot := filepath.Join(captureRoot, ".provenance", "soulseek")
	s.soulseekJobsRoot = filepath.Join(soulseekRoot, "jobs")
	s.soulseekSharesRoot = filepath.Join(soulseekRoot, "shares")
	s.ssearchInflight = map[string]*soulseekSearchCall{}
	s.encodeJobs = map[string]*encodeJob{}
	s.updateCheckEndpoint = defaultUpdateCheckEndpoint
	s.settings = cfg.SessionConfig
	s.swatchInterval = 60
	settingsPath := strings.TrimSpace(cfg.SoulseekSettingsPath)
	if settingsPath == "" {
		if def, derr := engine.DefaultSoulseekProfilePath(); derr == nil {
			settingsPath = def
		} else {
			settingsPath = filepath.Join(soulseekRoot, "settings.json")
		}
	}
	s.soulseekSettingsPath = settingsPath
	if s.cfg.Subsystems == nil {
		s.cfg.Subsystems = s.defaultSubsystems
	}
	s.router = s.buildRouter()
	return s
}

// acquireRunnerLock takes the job runner lock: serve owns the foreground
// runner for the jobs it starts. When another process already holds it, the
// downloads subsystem degrades to view_only (reads work, job creation is
// refused with a stated reason) instead of failing silently.
func (s *Server) acquireRunnerLock() {
	dir := s.cfg.StateDir
	if dir == "" {
		base, err := os.UserCacheDir()
		if err != nil || base == "" {
			// No state directory to lock against: run without a runner lock
			// rather than pinning the server to view-only forever.
			s.runnerLockHeld = true
			s.runnerLockReason = "state directory unavailable; running without runner lock"
			return
		}
		dir = filepath.Join(base, "provenance")
	}
	lockPath := filepath.Join(dir, "web", "jobs-runner.lock")
	lk, err := filelock.TryAcquire(lockPath)
	if err != nil {
		if errors.Is(err, filelock.ErrLocked) {
			s.runnerLockHeld = false
			s.runnerLockReason = "another process holds the job runner lock"
			return
		}
		s.runnerLockHeld = false
		s.runnerLockReason = "runner lock unavailable: " + err.Error()
		return
	}
	s.runnerLock = lk
	s.runnerLockHeld = true
}

// defaultSubsystems reports the downloads subsystem state from the runner
// lock and engine presence, plus the library subsystems (vault, database).
func (s *Server) defaultSubsystems() []SubsystemState {
	state := "ready"
	reason := ""
	switch {
	case s.engine == nil:
		state = "degraded"
		reason = "no engine configured"
	case !s.runnerLockHeld:
		state = "view_only"
		reason = s.runnerLockReason
	}
	out := []SubsystemState{{Subsystem: "downloads", State: state, Reason: reason}}
	// The vault routes work without configuration (empty vault = empty
	// listings), so they report ready; the database reports degraded when no
	// store is wired, because search then falls back to a manifest scan.
	out = append(out, SubsystemState{Subsystem: "vault", State: "ready"})
	if catalog.HasStore() {
		out = append(out, SubsystemState{Subsystem: "database", State: "ready"})
	} else {
		out = append(out, SubsystemState{
			Subsystem: "database",
			State:     "degraded",
			Reason:    "PROVENANCE_DATABASE_URL not set; vault search falls back to manifest scan",
		})
	}
	return out
}

// Hub exposes the SSE hub (used by handlers and tests).
func (s *Server) Hub() *Hub { return s.hub }

// Router exposes the chi router (used by httptest and cmd wiring).
func (s *Server) Router() http.Handler { return s.router }

// ListenAndServe binds and serves. Port conflict fails closed: the error is
// returned, never silently rebound to another interface.
func (s *Server) ListenAndServe(ctx context.Context, addr string) error {
	// Own the torrent queue run loop for the server's lifetime when no external
	// runner holds the lock; view-only otherwise.
	s.startTorrentRunner(ctx)
	srv := &http.Server{
		Addr:              addr,
		Handler:           s.router,
		ReadHeaderTimeout: 10 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() { errCh <- srv.ListenAndServe() }()
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
		return nil
	case err := <-errCh:
		if err == http.ErrServerClosed {
			return nil
		}
		return err
	}
}

// buildRouter registers the routes that exist at this milestone. Feature
// routes (jobs, sessions, library, torrents, soulseek, encode, settings) are
// added by their milestones; the contract in contracts/openapi.yaml is the
// target surface, not a day-one implementation.
func (s *Server) buildRouter() chi.Router {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Use(s.requestID)
	r.Use(s.accessLog)

	r.Route("/v1", func(r chi.Router) {
		// Health is the only public route.
		r.Get("/health", s.handleHealth)

		r.Group(func(r chi.Router) {
			r.Use(s.requireToken)
			r.Get("/capabilities", s.handleCapabilities)
			r.Get("/version", s.handleVersion)
			r.Get("/diagnostics", s.handleDiagnostics)
			r.Get("/events", s.handleGlobalEvents)

			// Capture (M2): resolve preview, jobs, sessions.
			r.Post("/resolve", s.handleResolve)
			r.Post("/jobs", s.handleCreateJob)
			r.Get("/jobs", s.handleListJobs)
			r.Get("/jobs/{id}", s.handleGetJob)
			r.Get("/jobs/{id}/events", s.handleJobEvents)
			r.Post("/jobs/{id}/cancel", s.handleCancelJob)
			r.Post("/jobs/{id}/confirm-cookie", s.handleConfirmCookie)
			r.Get("/sessions", s.handleListSessions)
			r.Get("/sessions/{name}", s.handleGetSession)
			r.Delete("/sessions/{name}", s.handleDeleteSession)
			r.Post("/sessions/{name}/resume", s.handleResumeSession)
			r.Post("/sessions/{name}/retry-failed", s.handleRetryFailedSession)

			// History (M2).
			r.Get("/history", s.handleListHistory)
			r.Delete("/history", s.handleClearHistory)
			r.Delete("/history/{id}", s.handleDeleteHistory)

			// Library (M3): collections, watches, archive, vault, files. The
			// long-running ones (sync, watch run, archive) answer 202 with a
			// JobRef and stream progress onto the SSE hub under a synthetic id.
			r.Route("/collections", func(r chi.Router) {
				r.Get("/", s.handleListCollections)
				r.Post("/", s.handleAddCollection)
				r.Delete("/{name}", s.handleDeleteCollection)
				r.Post("/{name}/sync", s.handleSyncCollection)
			})
			r.Route("/watches", func(r chi.Router) {
				r.Get("/", s.handleListWatches)
				r.Post("/", s.handleAddWatch)
				r.Delete("/{name}", s.handleDeleteWatch)
				r.Post("/{name}/run", s.handleRunWatch)
			})
			r.Post("/archive/url", s.handleArchiveURL)
			r.Post("/archive/import", s.handleArchiveImport)
			r.Get("/vault", s.handleBrowseVault)
			r.Get("/vault/search", s.handleSearchVault)
			r.Get("/vault/collections", s.handleListVaultCollections)
			r.Post("/vault/verify", s.handleVerifyVault)
			r.Get("/vault/backups", s.handleListVaultBackups)
			r.Post("/vault/backup", s.handleBackupVault)
			r.Get("/vault/captures/{id}/manifest", s.handleGetCaptureManifest)
			r.Get("/files", s.handleListFiles)
			r.Get("/files/{id}/raw", s.handleGetFileRaw)

			// Torrent queue (M4). serve owns the run loop when it holds the
			// runner lock; otherwise these routes are view-only.
			r.Post("/torrents/inspect", s.handleInspectTorrent)
			r.Route("/torrents/queue", func(r chi.Router) {
				r.Get("/", s.handleListTorrentQueue)
				r.Post("/", s.handleAddTorrent)
				r.Post("/{id}/start", s.handleStartTorrent)
				r.Post("/{id}/pause", s.handlePauseTorrent)
				r.Post("/{id}/retry", s.handleRetryTorrent)
				r.Post("/{id}/cancel", s.handleCancelTorrent)
				r.Put("/{id}/import-target", s.handleSetTorrentImportTarget)
			})
			r.Get("/torrents/status", s.handleTorrentStatus)

			// Soulseek (M4).
			r.Get("/soulseek/health", s.handleSoulseekHealth)
			r.Get("/soulseek/settings", s.handleGetSoulseekSettings)
			r.Put("/soulseek/settings", s.handlePutSoulseekSettings)
			r.Post("/soulseek/search", s.handleSoulseekSearch)
			r.Get("/soulseek/jobs", s.handleListSoulseekJobs)
			r.Post("/soulseek/jobs/{id}/cancel", s.handleCancelSoulseekJob)
			r.Get("/soulseek/shares", s.handleListSoulseekShares)
			r.Get("/soulseek/watch", s.handleGetSoulseekWatch)
			r.Put("/soulseek/watch", s.handlePutSoulseekWatch)

			// Encode (M5).
			r.Get("/encode/backends", s.handleEncodeBackends)
			r.Route("/encode/jobs", func(r chi.Router) {
				r.Get("/", s.handleListEncodeJobs)
				r.Post("/", s.handleCreateEncodeJob)
				r.Get("/{id}", s.handleGetEncodeJob)
				r.Get("/{id}/events", s.handleEncodeJobEvents)
			})

			// System (M5). /v1/diagnostics is registered with the M1 group.
			r.Post("/doctor", s.handleDoctor)
			r.Post("/install", s.handleInstall)
			r.Post("/update-check", s.handleUpdateCheck)

			// Settings + cookies (M5).
			r.Get("/settings", s.handleGetSettings)
			r.Patch("/settings", s.handlePatchSettings)
			r.Get("/cookies", s.handleListCookies)
			r.Post("/cookies", s.handleSetCookie)
			r.Delete("/cookies", s.handleDeleteCookie)
		})
	})

	// M2+: capture (resolve/jobs/sessions), history, library, torrents,
	// soulseek, encode, settings, cookies, install, update-check.

	// SPA: everything that is not /v1 falls through to the embedded build.
	r.NotFound(s.handleSPA)
	r.Get("/", s.handleSPA)
	if s.cfg.Dist != nil {
		r.Handle("/assets/*", http.FileServerFS(s.cfg.Dist))
	}
	return r
}

// handleSPA serves the embedded SPA with history-API fallback, or an
// API-only JSON hint page when no build output is embedded.
func (s *Server) handleSPA(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Dist == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"name":    "provenance serve",
			"version": version.Version,
			"spa":     false,
			"hint":    "No web/dist build embedded. Run `make web-build` (or `cd web && npm run build`) and rebuild to serve the SPA. The API is fully operational under /v1.",
			"api":     "/v1/health",
		})
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/")
	if path == "" {
		path = "index.html"
	}
	// Real files are served as-is; anything else falls back to index.html so
	// client-side routes keep working on hard refresh.
	if f, err := s.cfg.Dist.Open(path); err == nil {
		st, err := f.Stat()
		if err == nil && !st.IsDir() {
			w.Header().Set("Content-Type", contentTypeFor(path))
			http.ServeContent(w, r, path, st.ModTime(), f.(io.ReadSeeker))
			_ = f.Close()
			return
		}
		_ = f.Close()
	}
	index, err := s.cfg.Dist.Open("index.html")
	if err != nil {
		writeError(w, &APIError{Code: CodeInternal, Message: "SPA assets are corrupt", Status: http.StatusInternalServerError})
		return
	}
	defer func() { _ = index.Close() }()
	st, _ := index.Stat()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, "index.html", st.ModTime(), index.(io.ReadSeeker))
}

func contentTypeFor(path string) string {
	switch {
	case strings.HasSuffix(path, ".html"):
		return "text/html; charset=utf-8"
	case strings.HasSuffix(path, ".js"):
		return "text/javascript; charset=utf-8"
	case strings.HasSuffix(path, ".css"):
		return "text/css; charset=utf-8"
	case strings.HasSuffix(path, ".json"):
		return "application/json"
	case strings.HasSuffix(path, ".svg"):
		return "image/svg+xml"
	case strings.HasSuffix(path, ".png"):
		return "image/png"
	case strings.HasSuffix(path, ".woff2"):
		return "font/woff2"
	default:
		return "application/octet-stream"
	}
}

// requestID attaches a per-request ID used by the access log and echoed in
// the X-Request-ID response header.
func (s *Server) requestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := newRequestID()
		ctx := context.WithValue(r.Context(), requestIDKey{}, id)
		w.Header().Set("X-Request-ID", id)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

type requestIDKey struct{}

// requestIDFrom returns the request ID stored by the requestID middleware.
func requestIDFrom(ctx context.Context) string {
	if id, ok := ctx.Value(requestIDKey{}).(string); ok {
		return id
	}
	return ""
}

var reqIDMu sync.Mutex
var reqIDCounter uint64

func newRequestID() string {
	reqIDMu.Lock()
	reqIDCounter++
	n := reqIDCounter
	reqIDMu.Unlock()
	return time.Now().UTC().Format("150405.000") + "-" + itoa(n)
}

func itoa(n uint64) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// accessLog logs one line per request. The token, cookie values and keys
// never reach the log: only method, path, status, duration and request ID.
func (s *Server) accessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)
		s.cfg.Logger.Info("http",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"duration_ms", time.Since(start).Milliseconds(),
			"request_id", requestIDFrom(r.Context()),
		)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// Flush and Unwrap keep the recorder transparent to ResponseController:
// embedding the http.ResponseWriter interface only promotes Write and
// WriteHeader, so without these the SSE writer would see ErrNotSupported and
// treat it as a dead connection after the first frame.
func (r *statusRecorder) Flush() {
	if f, ok := r.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// requireToken enforces the shared bearer token. Comparison is constant-time;
// the token itself is never echoed anywhere.
func (s *Server) requireToken(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.cfg.Token == "" {
			// Auth disabled: only legitimate for an explicit dev wiring.
			next.ServeHTTP(w, r)
			return
		}
		given, ok := bearerToken(r)
		if !ok || subtle.ConstantTimeCompare([]byte(given), []byte(s.cfg.Token)) != 1 {
			writeError(w, &APIError{Code: CodeUnauthorized, Message: "missing or invalid bearer token", Status: http.StatusUnauthorized})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func bearerToken(r *http.Request) (string, bool) {
	auth := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if len(auth) > len(prefix) && strings.EqualFold(auth[:len(prefix)], prefix) {
		return strings.TrimSpace(auth[len(prefix):]), true
	}
	return "", false
}

// bodyLimit caps the request body; routes opt into larger limits.
func (s *Server) bodyLimit(max int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.ContentLength > max {
				writeError(w, &APIError{Code: CodePayloadTooLarge, Message: "request body too large", Status: http.StatusRequestEntityTooLarge})
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, max)
			next.ServeHTTP(w, r)
		})
	}
}
