package app

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/sk3y04/tansu/engine"
	"github.com/sk3y04/tansu/internal/config"
	"github.com/sk3y04/tansu/internal/torrentqueue"
)

// Engine is the slice of the public engine facade the application service
// drives. Keeping it an interface lets transports inject fakes in tests while
// production wires the real *engine.Engine.
type Engine interface {
	Download(ctx context.Context, req engine.DownloadRequest, sink engine.EventSink) (engine.Result, error)
	Resolve(ctx context.Context, req engine.ResolveRequest, sink engine.EventSink) (engine.Source, error)
	Capabilities(ctx context.Context) []engine.ToolStatus
}

// ServiceConfig wires the transport-neutral application service. Paths are
// resolved to absolute paths once so every operation agrees on the roots.
type ServiceConfig struct {
	Engine        Engine
	NewEngine     func(cfg engine.Config) (Engine, error)
	SessionConfig config.Config
	// DownloadRoots maps additional named roots to directories selectable as
	// download destinations (for example host folders bind-mounted in Docker).
	DownloadRoots        map[string]string
	VaultRoot            string
	Collection           string
	StateDir             string
	SoulseekSettingsPath string
	Logger               *slog.Logger
}

// Error is a transport-neutral application failure with a stable contract
// code. Transports map Code onto their own status/response envelope.
type Error struct {
	Code    string
	Message string
	// Status optionally carries a transport HTTP status for callers that need
	// a distinction beyond Code (e.g. 422 vs 400 for validation).
	Status int
}

// Error implements error.
func (e *Error) Error() string { return e.Message }

// NewError builds an application error with a stable code.
func NewError(code, message string) *Error {
	return &Error{Code: code, Message: message}
}

// NewErrorStatus builds an application error carrying a transport status.
func NewErrorStatus(code, message string, status int) *Error {
	return &Error{Code: code, Message: message, Status: status}
}

// Service owns the domain operations shared by the CLI/TUI/web transports.
// HTTP handlers and future remote clients must call this layer instead of
// reaching into internal stores directly.
type Service struct {
	cfg         ServiceConfig
	engine      Engine
	newEngine   func(cfg engine.Config) (Engine, error)
	captureRoot string
	vaultRoot   string
	collection  string
	fileRoots   map[string]string

	logger *slog.Logger

	torrentStore       *torrentqueue.Store
	torrentRunnerOwned bool

	soulseekSettingsPath string
	soulseekJobsRoot     string
	soulseekSharesRoot   string
	ssearchMu            sync.Mutex
	ssearchInflight      map[string]*soulseekSearchCall
	swatchMu             sync.Mutex
	swatchEnabled        bool
	swatchInterval       int

	settingsMu      sync.Mutex
	settings        config.Config
	settingsTimeout int

	backupMu     sync.Mutex
	backupActive bool
}

// NewService builds the application service and its durable backing stores.
// Optional subsystems degrade rather than refusing to construct the service.
func NewService(cfg ServiceConfig) *Service {
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.NewEngine == nil {
		cfg.NewEngine = func(c engine.Config) (Engine, error) { return engine.New(c) }
	}
	vaultRoot := strings.TrimSpace(cfg.VaultRoot)
	if vaultRoot == "" {
		vaultRoot = "./tansu-vault"
	}
	if abs, err := filepath.Abs(vaultRoot); err == nil {
		vaultRoot = abs
	}
	collection := strings.TrimSpace(cfg.Collection)
	if collection == "" {
		collection = "default"
	}
	cfg.VaultRoot = vaultRoot
	cfg.Collection = collection

	captureRoot := strings.TrimSpace(cfg.SessionConfig.OutputDir)
	if captureRoot == "" {
		captureRoot = "."
	}
	if abs, err := filepath.Abs(captureRoot); err == nil {
		captureRoot = abs
	}

	fileRoots := map[string]string{FileRootDownloads: captureRoot}
	for id, dir := range cfg.DownloadRoots {
		id, dir = strings.TrimSpace(id), strings.TrimSpace(dir)
		if !ValidFileRootID(id) || id == FileRootDownloads || dir == "" {
			cfg.Logger.Warn("skipping invalid download root", "id", id)
			continue
		}
		if abs, err := filepath.Abs(dir); err == nil {
			dir = abs
		}
		fileRoots[id] = dir
	}
	dirs := make([]string, 0, len(fileRoots)+1)
	dirs = append(dirs, vaultRoot)
	for _, dir := range fileRoots {
		dirs = append(dirs, dir)
	}

	// Materialise the data roots up front so the torrent queue store and file
	// browser work on a fresh --data-dir or container volume.
	if err := ensureDataDirs(dirs...); err != nil {
		cfg.Logger.Warn("could not create data directories", "err", err)
	}

	s := &Service{
		cfg:         cfg,
		engine:      cfg.Engine,
		newEngine:   cfg.NewEngine,
		captureRoot: captureRoot,
		vaultRoot:   vaultRoot,
		collection:  collection,
		fileRoots:   fileRoots,
		logger:      cfg.Logger,
	}

	if store, err := torrentqueue.OpenStore(captureRoot); err == nil {
		s.torrentStore = store
	} else {
		cfg.Logger.Warn("torrent queue store unavailable", "err", err)
	}

	soulseekRoot := filepath.Join(captureRoot, ".tansu", "soulseek")
	s.soulseekJobsRoot = filepath.Join(soulseekRoot, "jobs")
	s.soulseekSharesRoot = filepath.Join(soulseekRoot, "shares")
	s.ssearchInflight = map[string]*soulseekSearchCall{}
	s.settings = cfg.SessionConfig
	s.swatchInterval = 60
	settingsPath := strings.TrimSpace(cfg.SoulseekSettingsPath)
	if settingsPath == "" {
		if def, err := engine.DefaultSoulseekProfilePath(); err == nil {
			settingsPath = def
		} else {
			settingsPath = filepath.Join(soulseekRoot, "settings.json")
		}
	}
	s.soulseekSettingsPath = settingsPath
	return s
}

// Engine returns the configured engine facade implementation.
func (s *Service) Engine() Engine { return s.engine }

// EngineForRequest returns the shared engine, or a per-request engine override
// when the job targets a custom download folder or granted a different cookie
// file through consent.
func (s *Service) EngineForRequest(base engine.Config, cookiesFile string) Engine {
	cfg := base
	cookieOverride := cookiesFile != "" && cookiesFile != base.CookiesFile
	if cookieOverride {
		cfg.CookiesFile = cookiesFile
	}
	folderOverride := cfg.WorkDir != "" && !sameCleanPath(cfg.WorkDir, s.captureRoot)
	if !cookieOverride && !folderOverride {
		return s.engine
	}
	// A per-job engine writes straight into the selected folder, matching the
	// shared server engine's layout instead of adding an operation subfolder.
	cfg.IsolatedWorkspace = false
	eng, err := s.newEngine(cfg)
	if err != nil {
		s.logger.Warn("per-job engine unavailable", "err", err)
		return s.engine
	}
	return eng
}

func sameCleanPath(a, b string) bool {
	a, b = strings.TrimSpace(a), strings.TrimSpace(b)
	if a == "" || b == "" {
		return a == b
	}
	absA, errA := filepath.Abs(a)
	absB, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	return filepath.Clean(absA) == filepath.Clean(absB)
}

// Capabilities reports tool availability for the configured engine.
func (s *Service) Capabilities(ctx context.Context) []engine.ToolStatus {
	if s.engine == nil {
		return nil
	}
	return s.engine.Capabilities(ctx)
}

// NewEngine constructs a per-request engine override.
func (s *Service) NewEngine(cfg engine.Config) (Engine, error) { return s.newEngine(cfg) }

// SessionConfig returns the effective download configuration.
func (s *Service) SessionConfig() config.Config {
	s.settingsMu.Lock()
	defer s.settingsMu.Unlock()
	return s.settings
}

// BaseConfig returns the original server configuration (including cookie
// path/file roots) for transport adapters that surface handles, not paths.
func (s *Service) BaseConfig() config.Config { return s.cfg.SessionConfig }

// StateDir returns the directory anchoring server-owned state.
func (s *Service) StateDir() string { return s.cfg.StateDir }

// CaptureRoot returns the absolute download root.
func (s *Service) CaptureRoot() string { return s.captureRoot }

// VaultRoot returns the absolute vault root.
func (s *Service) VaultRoot() string { return s.vaultRoot }

// Collection returns the vault collection archive tasks write into.
func (s *Service) Collection() string { return s.collection }

// FileRoots returns the opaque file-browser root map.
func (s *Service) FileRoots() map[string]string { return s.fileRoots }

// LibraryConfig returns the session config with an absolute OutputDir and the
// flat layout library captures are recorded under.
func (s *Service) LibraryConfig() config.Config {
	c := s.cfg.SessionConfig
	c.OutputDir = s.captureRoot
	if strings.TrimSpace(c.OutputLayout) == "" {
		c.OutputLayout = "flat"
	}
	return c
}

// TorrentStore returns the durable torrent queue store, or nil when degraded.
func (s *Service) TorrentStore() *torrentqueue.Store { return s.torrentStore }

// SetTorrentRunnerOwned records whether this process drives the queue runner.
func (s *Service) SetTorrentRunnerOwned(owned bool) { s.torrentRunnerOwned = owned }

// TorrentRunnerOwned reports whether this process drives the queue runner.
func (s *Service) TorrentRunnerOwned() bool { return s.torrentRunnerOwned }

func formatTimeUTC(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format("2006-01-02T15:04:05Z07:00")
}

func (s *Service) tryStartBackup() bool {
	s.backupMu.Lock()
	defer s.backupMu.Unlock()
	if s.backupActive {
		return false
	}
	s.backupActive = true
	return true
}

func (s *Service) finishBackup() {
	s.backupMu.Lock()
	s.backupActive = false
	s.backupMu.Unlock()
}

// ensureDataDirs is a small helper for operations that lazily materialise
// state directories. Existing directories are skipped so read-only mounts
// (such as a host filesystem root) do not trigger spurious warnings.
func ensureDataDirs(dirs ...string) error {
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			continue
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	return nil
}
