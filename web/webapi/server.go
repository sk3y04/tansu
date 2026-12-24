package webapi

import (
	"context"
	"crypto/subtle"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	pathpkg "path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/sk3y04/tansu/engine"
	"github.com/sk3y04/tansu/internal/app"
	"github.com/sk3y04/tansu/internal/catalog"
	"github.com/sk3y04/tansu/internal/config"
	"github.com/sk3y04/tansu/internal/filelock"
	"github.com/sk3y04/tansu/internal/torrentqueue"
	"github.com/sk3y04/tansu/internal/version"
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
	// DownloadRoots maps additional named download roots to directories that
	// the folder picker can select as destinations.
	DownloadRoots map[string]string
	// VaultRoot is the durable vault (revisions, blobs, collections.json) that
	// archive-url/archive-import ingest into and that verify/backup/collections
	// read. Empty defaults to ./tansu-vault, matching the CLI.
	VaultRoot string
	// Collection is the vault collection name archive tasks write into.
	// Empty defaults to "default".
	Collection string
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
	// Token is the shared bearer token. Non-empty requires Authorization:
	// Bearer on every protected route; empty disables token auth.
	Token string
	// LocalAuth enables zero-touch local access when Token is empty.
	// Requests must carry a loopback Host matching the listen or PublicPort
	// port and, for unsafe methods, a same-origin Origin/Referer/Sec-Fetch-Site.
	// Only safe when the effective port exposure is loopback-only. Ignored
	// when Token is set.
	LocalAuth bool
	// PublicPort is the optional browser-facing host port for LocalAuth when
	// a container is port-mapped to a different port than ListenAddr. The
	// listen port remains accepted for in-container health probes.
	PublicPort int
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

// Server is the configured web transport. Domain work is delegated to the
// application service; this struct owns HTTP lifecycle, auth, SSE and jobs.
type Server struct {
	cfg    Config
	hub    *Hub
	router chi.Router
	app    *app.Service
	engine Engine
	jobs   *jobRegistry

	// captureRoot and torrentStore mirror the application service for
	// in-package tests; production handlers go through s.app.
	captureRoot  string
	torrentStore *torrentqueue.Store

	// encodeJobs is the in-memory encode job registry (list/get); the SSE hub
	// streams their progress under synthetic encode-* ids.
	encodeJobs   map[string]*encodeJob
	encodeJobsMu sync.Mutex
	// updateCheckEndpoint is the releases API the update check queries; a test
	// points it at an httptest fake.
	updateCheckEndpoint string

	runnerLock       *filelock.Lock
	runnerLockHeld   bool
	runnerLockReason string

	// lifecycleCtx bounds background jobs and library tasks owned by this
	// server. Cancelling it on shutdown stops work cleanly before Close
	// releases the runner lock.
	lifecycleCtx    context.Context
	lifecycleCancel context.CancelFunc
	tasks           sync.WaitGroup

	// localHosts and localOrigins are the exact loopback authorities allowed
	// in LocalAuth mode. Nil maps mean local access fails closed.
	localHosts   map[string]struct{}
	localOrigins map[string]struct{}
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
	lifecycleCtx, lifecycleCancel := context.WithCancel(context.Background())
	svc := app.NewService(app.ServiceConfig{
		Engine:               cfg.Engine,
		NewEngine:            cfg.NewEngine,
		SessionConfig:        cfg.SessionConfig,
		DownloadRoots:        cfg.DownloadRoots,
		VaultRoot:            cfg.VaultRoot,
		Collection:           cfg.Collection,
		StateDir:             cfg.StateDir,
		SoulseekSettingsPath: cfg.SoulseekSettingsPath,
		Logger:               cfg.Logger,
	})
	cfg.VaultRoot = svc.VaultRoot()
	cfg.Collection = svc.Collection()
	s := &Server{
		cfg:                 cfg,
		hub:                 NewHub(),
		lifecycleCtx:        lifecycleCtx,
		lifecycleCancel:     lifecycleCancel,
		app:                 svc,
		engine:              cfg.Engine,
		jobs:                newJobRegistry(),
		captureRoot:         svc.CaptureRoot(),
		torrentStore:        svc.TorrentStore(),
		encodeJobs:          map[string]*encodeJob{},
		updateCheckEndpoint: defaultUpdateCheckEndpoint,
	}
	s.acquireRunnerLock()
	if s.cfg.Subsystems == nil {
		s.cfg.Subsystems = s.defaultSubsystems
	}
	if cfg.LocalAuth && cfg.Token == "" {
		s.localHosts, s.localOrigins = loopbackAuthorities(cfg.ListenAddr, cfg.PublicPort)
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
		dir = filepath.Join(base, "tansu")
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
			Reason:    "TANSU_DATABASE_URL not set; vault search falls back to manifest scan",
		})
	}
	return out
}

// Close stops background work and releases resources New acquired, notably
// the foreground job runner lock so another server can start against the same
// state directory.
func (s *Server) Close() error {
	if s.lifecycleCancel != nil {
		s.lifecycleCancel()
	}
	s.waitTasks(5 * time.Second)
	if s.runnerLock == nil {
		return nil
	}
	err := s.runnerLock.Release()
	s.runnerLock = nil
	s.runnerLockHeld = false
	return err
}

// goTask launches a server-owned background task and tracks it for shutdown.
func (s *Server) goTask(fn func()) {
	s.tasks.Add(1)
	go func() {
		defer s.tasks.Done()
		fn()
	}()
}

// waitTasks waits up to timeout for tracked background tasks to finish.
func (s *Server) waitTasks(timeout time.Duration) {
	done := make(chan struct{})
	go func() {
		s.tasks.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(timeout):
	}
}

// Hub exposes the SSE hub (used by handlers and tests).
func (s *Server) Hub() *Hub { return s.hub }

// Router exposes the chi router (used by httptest and cmd wiring).
func (s *Server) Router() http.Handler { return s.router }

// ListenAndServe binds and serves. Port conflict fails closed: the error is
// returned, never silently rebound to another interface. On context
// cancellation it drains HTTP, stops owning runners and waits for background
// tasks to persist their state before returning.
func (s *Server) ListenAndServe(ctx context.Context, addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	runCtx, cancelRun := context.WithCancel(ctx)
	runnerDone := s.startTorrentRunner(runCtx)
	defer func() {
		cancelRun()
		<-runnerDone
	}()
	srv := &http.Server{
		Addr:              addr,
		Handler:           s.router,
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return s.lifecycleCtx },
	}
	errCh := make(chan error, 1)
	go func() { errCh <- srv.Serve(ln) }()
	select {
	case <-ctx.Done():
		// Stop accepting new work and cancel in-flight jobs/requests first so
		// SSE handlers and jobs drain instead of holding Shutdown open.
		s.lifecycleCancel()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			_ = srv.Close()
		}
		s.waitTasks(5 * time.Second)
		return nil
	case err := <-errCh:
		if err == http.ErrServerClosed {
			return nil
		}
		return err
	}
}

func (s *Server) buildRouter() chi.Router {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Use(s.requestID)
	r.Use(s.accessLog)
	if s.cfg.Token == "" && s.cfg.LocalAuth {
		r.Use(s.requireLocalAccess)
	}

	// Lightweight unauthenticated liveness probe for Docker/orchestrators.
	r.Get("/healthz", s.handleHealthz)

	// Canonical versioned API. The legacy /v1 prefix stays mounted as an alias
	// while existing clients migrate to /api/v1.
	r.Route("/api/v1", s.mountAPIRoutes)
	r.Route("/v1", s.mountAPIRoutes)

	// SPA: everything that is not /api/v1 falls through to the embedded build.
	r.NotFound(s.handleSPA)
	r.Get("/", s.handleSPA)
	if s.cfg.Dist != nil {
		r.Handle("/assets/*", http.FileServerFS(s.cfg.Dist))
	}
	return r
}

// mountAPIRoutes registers the versioned JSON/SSE surface. Handlers are thin
// transport adapters over the application layer.
func (s *Server) mountAPIRoutes(r chi.Router) {
	// Health is the only public API route.
	r.Get("/health", s.handleHealth)

	r.Group(func(r chi.Router) {
		r.Use(s.requireToken)
		r.Get("/capabilities", s.handleCapabilities)
		r.Get("/version", s.handleVersion)
		r.Get("/diagnostics", s.handleDiagnostics)
		r.Get("/events", s.handleGlobalEvents)

		r.Get("/extractors", s.handleListExtractors)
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

		r.Get("/history", s.handleListHistory)
		r.Delete("/history", s.handleClearHistory)
		r.Delete("/history/{id}", s.handleDeleteHistory)

		// The long-running ones (sync, watch run, archive) answer 202 with a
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
		r.Get("/files/roots", s.handleListFileRoots)
		r.Post("/files/folders", s.handleCreateFolder)
		r.Get("/files/{id}/raw", s.handleGetFileRaw)

		// serve owns the run loop when it holds the runner lock; otherwise
		// these routes are view-only.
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

		r.Get("/soulseek/health", s.handleSoulseekHealth)
		r.Get("/soulseek/settings", s.handleGetSoulseekSettings)
		r.Put("/soulseek/settings", s.handlePutSoulseekSettings)
		r.Post("/soulseek/search", s.handleSoulseekSearch)
		r.Get("/soulseek/jobs", s.handleListSoulseekJobs)
		r.Post("/soulseek/jobs/{id}/cancel", s.handleCancelSoulseekJob)
		r.Get("/soulseek/shares", s.handleListSoulseekShares)
		r.Get("/soulseek/watch", s.handleGetSoulseekWatch)
		r.Put("/soulseek/watch", s.handlePutSoulseekWatch)

		r.Get("/encode/backends", s.handleEncodeBackends)
		r.Route("/encode/jobs", func(r chi.Router) {
			r.Get("/", s.handleListEncodeJobs)
			r.Post("/", s.handleCreateEncodeJob)
			r.Get("/{id}", s.handleGetEncodeJob)
			r.Get("/{id}/events", s.handleEncodeJobEvents)
		})

		r.Post("/doctor", s.handleDoctor)
		r.Post("/install", s.handleInstall)
		r.Post("/update-check", s.handleUpdateCheck)

		r.Get("/settings", s.handleGetSettings)
		r.Patch("/settings", s.handlePatchSettings)
		r.Get("/cookies", s.handleListCookies)
		r.Post("/cookies", s.handleSetCookie)
		r.Post("/cookies/import", s.handleImportCookies)
		r.Delete("/cookies", s.handleDeleteCookie)
		r.Delete("/cookies/jars/{name}", s.handleDeleteCookieJar)
	})
}

// handleSPA serves the embedded SPA with history-API fallback, or an
// API-only JSON hint page when no build output is embedded.
func (s *Server) handleSPA(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Dist == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"name":    "tansu serve",
			"version": version.Version,
			"spa":     false,
			"hint":    "No web/dist build embedded. Run `make web-build` (or `cd web && npm run build`) and rebuild to serve the SPA. The API is fully operational under /api/v1.",
			"api":     "/api/v1/health",
		})
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/")
	if path == "" {
		path = "index.html"
	}
	// Canonicalize before opening so a crafted path can never escape Dist; any
	// path that is not a valid FS path falls back to the SPA shell.
	path = strings.TrimPrefix(pathpkg.Clean("/"+path), "/")
	if !fs.ValidPath(path) || strings.ContainsRune(path, '\\') {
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

// loopbackAuthorities derives the exact Host and Origin values accepted in
// LocalAuth mode from the listen address and optional browser-facing port.
// An unparseable listen address yields nil maps so local access fails closed.
func loopbackAuthorities(listenAddr string, publicPort int) (map[string]struct{}, map[string]struct{}) {
	_, listenPort, err := net.SplitHostPort(listenAddr)
	if err != nil || !validPort(listenPort) {
		return nil, nil
	}
	ports := []string{listenPort}
	if publicPort > 0 && publicPort <= 65535 {
		p := strconv.Itoa(publicPort)
		if p != listenPort {
			ports = append(ports, p)
		}
	}
	hosts := make(map[string]struct{}, len(ports)*6)
	origins := make(map[string]struct{}, len(ports)*6)
	for _, port := range ports {
		for _, name := range []string{"localhost", "127.0.0.1", "::1"} {
			withPort := net.JoinHostPort(name, port)
			hosts[withPort] = struct{}{}
			origins[loopbackOrigin(withPort)] = struct{}{}
		}
		// Browsers omit the default port from Host and Origin on port 80.
		if port == "80" {
			for _, name := range []string{"localhost", "127.0.0.1", "[::1]"} {
				hosts[name] = struct{}{}
				origins[loopbackOrigin(name)] = struct{}{}
			}
		}
	}
	return hosts, origins
}

func validPort(raw string) bool {
	n, err := strconv.Atoi(raw)
	return err == nil && n >= 1 && n <= 65535
}

// loopbackOrigin builds the browser Origin for a loopback Host. Local mode is
// HTTP-only on loopback; TLS termination belongs in front of token mode.
func loopbackOrigin(host string) string {
	return (&url.URL{Scheme: "http", Host: host}).String()
}

// requireLocalAccess is the loopback-trusted gate: it rejects DNS-rebinding
// Host headers and cross-site browser writes without requiring a token.
func (s *Server) requireLocalAccess(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.localHostAllowed(r.Host) {
			writeForbidden(w, "host not allowed")
			return
		}
		origin := strings.TrimSpace(r.Header.Get("Origin"))
		if origin != "" && !s.localOriginAllowed(origin) {
			writeForbidden(w, "origin not allowed")
			return
		}
		if isUnsafeMethod(r.Method) {
			if site := strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")); site != "" && site != "same-origin" && site != "none" {
				writeForbidden(w, "cross-site request not allowed")
				return
			}
			if origin == "" {
				if ref := strings.TrimSpace(r.Header.Get("Referer")); ref != "" {
					u, err := url.Parse(ref)
					if err != nil || u.Scheme != "http" || !s.localHostAllowed(u.Host) {
						writeForbidden(w, "origin not allowed")
						return
					}
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) localHostAllowed(host string) bool {
	_, ok := s.localHosts[strings.ToLower(strings.TrimSpace(host))]
	return ok
}

func (s *Server) localOriginAllowed(origin string) bool {
	_, ok := s.localOrigins[strings.ToLower(strings.TrimSpace(origin))]
	return ok
}

func isUnsafeMethod(method string) bool {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	default:
		return true
	}
}

func writeForbidden(w http.ResponseWriter, message string) {
	writeError(w, &APIError{Code: CodeForbidden, Message: message, Status: http.StatusForbidden})
}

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

func (s *Server) bodyLimit(limit int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.ContentLength > limit {
				writeError(w, &APIError{Code: CodePayloadTooLarge, Message: "request body too large", Status: http.StatusRequestEntityTooLarge})
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
			next.ServeHTTP(w, r)
		})
	}
}
