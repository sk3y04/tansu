package main

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/sk3y04/tansu/engine"
	"github.com/sk3y04/tansu/internal/app"
	"github.com/sk3y04/tansu/internal/catalog"
	"github.com/sk3y04/tansu/web"
	"github.com/sk3y04/tansu/web/webapi"
)

// The server drives the engine in-process; it never shells out to the CLI.
// See docs/adr/web-ui.md.
const (
	defaultWebHost   = "127.0.0.1"
	defaultWebPort   = 8791
	defaultWebListen = "127.0.0.1:8791"
	webAuthEnv       = "TANSU_WEB_TOKEN"
	webListenEnv     = "TANSU_WEB_LISTEN"
	webHostEnv       = "TANSU_HOST"
	webPortEnv       = "TANSU_PORT"
	dataDirEnv       = "TANSU_DATA_DIR"
	stateDirEnv      = "TANSU_STATE_DIR"
	downloadRootsEnv = "TANSU_DOWNLOAD_ROOTS"
	rootsDirEnv      = "TANSU_ROOTS_DIR"
	hostFSEnv        = "TANSU_HOST_FS"
	hostFSRootEnv    = "TANSU_HOST_FS_ROOT"
	// webTokenFile lives next to the flag-defaults config so operators have
	// one place to look: $XDG_CONFIG_HOME/tansu/web-token.
	webTokenFile = "web-token"
)

// webAuth is the resolved authentication mode for serve. trustLocal is the
// zero-touch Host/Origin-checked mode; otherwise token is required on
// protected routes.
type webAuth struct {
	token      string
	source     string
	trustLocal bool
}

var (
	flagWebListen     string
	flagWebToken      string
	flagWebAuth       string
	flagWebPublicPort int
	flagWebHost       string
	flagWebPort       int
	flagDataDir       string
	flagStateDir      string
	flagDownloadRoots []string
	flagRootsDir      string
	flagHostFS        string
	flagHostFSRoot    string
)

func serveCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Run the self-hosted web UI (REST + SSE + embedded SPA)",
		Long: "serve starts the web transport on a loopback address by default and\n" +
			"serves the API, the SSE event streams and the embedded SPA from one\n" +
			"binary. It drives the engine in-process.\n\n" +
			"Listen selection: --web-listen wins when set; otherwise --host/--port\n" +
			"(env TANSU_HOST/TANSU_PORT) are combined, defaulting to\n" +
			"127.0.0.1:8791. --data-dir places downloads, vault, config and state\n" +
			"under one persistent directory; --state-dir overrides only state.\n\n" +
			"Authentication: --web-auth selects the mode (default auto). auto trusts\n" +
			"loopback binds for single-user local use with no token or env var and\n" +
			"requires the bearer token on non-loopback binds; local trusts loopback\n" +
			"Hosts/Origins without a token and is meant for ports published on\n" +
			"loopback only (such as Docker Compose); token always requires the\n" +
			"bearer token. An explicit --web-token/TANSU_WEB_TOKEN always enables\n" +
			"token mode. In token mode a missing token is generated on first run,\n" +
			"persisted to the tansu config directory and printed once. The token\n" +
			"is never logged, never echoed by the API and never embedded in the\n" +
			"SPA bundle.",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runServe(cmd)
		},
	}
	cmd.Flags().StringVar(&flagWebListen, "web-listen", "", "Full listen address, e.g. 127.0.0.1:8791 (overrides --host/--port; env "+webListenEnv+")")
	cmd.Flags().StringVar(&flagWebHost, "host", "", "Listen host (default 127.0.0.1; env "+webHostEnv+")")
	cmd.Flags().IntVar(&flagWebPort, "port", defaultWebPort, "Listen port (default 8791; env "+webPortEnv+")")
	cmd.Flags().StringVar(&flagWebToken, "web-token", "", "Shared bearer token (env "+webAuthEnv+"); loopback binds need none, non-loopback generates and persists when unset")
	cmd.Flags().StringVar(&flagWebAuth, "web-auth", "auto", "Auth mode: auto (loopback local trust, non-loopback token), local (trust loopback Host/Origin; publish on loopback only), token (always bearer token)")
	cmd.Flags().IntVar(&flagWebPublicPort, "web-public-port", 0, "Browser-facing port for --web-auth=local behind port mapping (defaults to listen port)")
	cmd.Flags().StringVar(&flagDataDir, "data-dir", "", "Base directory for downloads, vault, config and state (env "+dataDirEnv+")")
	cmd.Flags().StringVar(&flagStateDir, "state-dir", "", "Directory for server-owned state (sessions, history, watches, collections, runner lock; env "+stateDirEnv+")")
	cmd.Flags().StringVar(&flagOutput, "output", "./downloads", "Output directory for downloads")
	cmd.Flags().StringArrayVar(&flagDownloadRoots, "download-root", nil, "Additional named download root NAME=PATH selectable in the web UI (repeatable; env "+downloadRootsEnv+")")
	cmd.Flags().StringVar(&flagRootsDir, "roots-dir", "", "Directory whose immediate subdirectories are auto-registered as named roots in the web UI (env "+rootsDirEnv+")")
	cmd.Flags().StringVar(&flagHostFS, "host-fs", "auto", "Expose host filesystem roots (Home and Host): auto (enabled in local auth, disabled in token auth), true, or false (env "+hostFSEnv+")")
	cmd.Flags().StringVar(&flagHostFSRoot, "host-fs-root", "", "Directory backing the Host root when --host-fs is active (default: system root / plus Home; e.g. /host in Docker; env "+hostFSRootEnv+")")
	cmd.Flags().StringVar(&flagVaultRoot, "vault", "./tansu-vault", "Vault root directory for archive, verify and backup")
	cmd.Flags().StringVar(&flagArchiveCollection, "collection", "", "Vault collection name archive tasks write into (default 'default')")
	cmd.Flags().StringVar(&flagCookies, "cookies", "", "Path to a Netscape cookie file or cookie directory backing the cookie-jar endpoints (default <data-dir>/cookies)")
	return cmd
}

func runServe(cmd *cobra.Command) error {
	listen, err := resolveServeListen(cmd)
	if err != nil {
		return err
	}

	dataDir := strings.TrimSpace(firstNonEmpty(flagDataDir, os.Getenv(dataDirEnv)))
	if dataDir != "" {
		abs, aerr := filepath.Abs(dataDir)
		if aerr != nil {
			return fmt.Errorf("resolve --data-dir: %w", aerr)
		}
		dataDir = abs
		if err := os.MkdirAll(dataDir, 0o755); err != nil {
			return fmt.Errorf("create data dir: %w", err)
		}
		applyDataDirDefaults(cmd, dataDir)
	}

	stateDir := strings.TrimSpace(firstNonEmpty(flagStateDir, os.Getenv(stateDirEnv)))
	if stateDir == "" && dataDir != "" {
		stateDir = filepath.Join(dataDir, "state")
	}
	if stateDir != "" {
		abs, aerr := filepath.Abs(stateDir)
		if aerr != nil {
			return fmt.Errorf("resolve --state-dir: %w", aerr)
		}
		stateDir = abs
		if err := os.MkdirAll(stateDir, 0o755); err != nil {
			return fmt.Errorf("create state dir: %w", err)
		}
		applyStateDirEnv(stateDir)
	}

	downloadRoots, err := resolveDownloadRoots(flagDownloadRoots, os.Getenv(downloadRootsEnv))
	if err != nil {
		return err
	}

	if flagWebPublicPort != 0 && (flagWebPublicPort < 1 || flagWebPublicPort > 65535) {
		return fmt.Errorf("--web-public-port must be between 1 and 65535 (got %d)", flagWebPublicPort)
	}
	auth, err := resolveWebAuth(flagWebAuth, isLoopbackListen(listen))
	if err != nil {
		return err
	}

	rootsDir := strings.TrimSpace(firstNonEmpty(flagRootsDir, os.Getenv(rootsDirEnv)))
	discoverRootsDir(rootsDir, downloadRoots)

	hostFSRaw := os.Getenv(hostFSEnv)
	if cmd.Flags().Changed("host-fs") {
		hostFSRaw = flagHostFS
	}
	hostFSEnabled, err := resolveHostFSMode(hostFSRaw, auth.trustLocal)
	if err != nil {
		return err
	}
	if hostFSEnabled {
		hostFSRoot := strings.TrimSpace(firstNonEmpty(flagHostFSRoot, os.Getenv(hostFSRootEnv)))
		homeDir, _ := os.UserHomeDir()
		appendHostFSRoots(downloadRoots, hostFSRoot, homeDir, defaultFilesystemRoot(homeDir))
	}

	// Build the engine from the same CLI download flags every other command
	// uses, so serve and grab share one configuration surface.
	opts, err := buildOptions(false)
	if err != nil {
		return err
	}
	engCfg := engineConfigFromOptions(opts)
	// A long-lived server must not mutate the filesystem on every job: no
	// auto-install, no history pollution of the operator's own CLI history.
	engCfg.AutoInstall = false
	eng, err := engine.New(engCfg)
	if err != nil {
		return fmt.Errorf("engine: %w", err)
	}

	// Optional PostgreSQL: enables FTS search and the vault schema. Any failure
	// degrades to the manifest-scan fallback rather than refusing to start.
	if connStr := strings.TrimSpace(os.Getenv("TANSU_DATABASE_URL")); connStr != "" {
		store, perr := catalog.NewPgStore(cmd.Context(), connStr)
		switch {
		case perr != nil:
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: TANSU_DATABASE_URL set but PostgreSQL connect failed (%v); vault search falls back to manifest scan\n", perr)
		default:
			if ierr := store.Init(cmd.Context()); ierr != nil {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: PostgreSQL schema init failed (%v); vault search falls back to manifest scan\n", ierr)
				_ = store.Close()
			} else {
				catalog.SetStore(store)
				defer func() { _ = store.Close() }()
			}
		}
	}

	srv := webapi.New(webapi.Config{
		Engine:        eng,
		SessionConfig: opts.Config,
		DownloadRoots: downloadRoots,
		VaultRoot:     flagVaultRoot,
		Collection:    flagArchiveCollection,
		StateDir:      stateDir,
		Dist:          web.Dist(),
		Token:         auth.token,
		LocalAuth:     auth.trustLocal,
		PublicPort:    flagWebPublicPort,
		ListenAddr:    listen,
		StartedAt:     time.Now(),
	})

	defer func() { _ = srv.Close() }()

	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	printServeBanner(cmd, listen, auth)

	if err := srv.ListenAndServe(ctx, listen); err != nil {
		return fmt.Errorf("serve: %w", err)
	}
	return nil
}

// resolveDownloadRoots parses additional named download roots from repeated
// --download-root NAME=PATH flags and the comma/newline-separated
// TANSU_DOWNLOAD_ROOTS environment value. The default root is configured
// separately by --output and always exists as "downloads".
func resolveDownloadRoots(flagValues []string, envRaw string) (map[string]string, error) {
	specs := append([]string(nil), flagValues...)
	if strings.TrimSpace(envRaw) != "" {
		for _, part := range strings.FieldsFunc(envRaw, func(r rune) bool {
			return r == ',' || r == '\n' || r == '\r'
		}) {
			if spec := strings.TrimSpace(part); spec != "" {
				specs = append(specs, spec)
			}
		}
	}
	roots := make(map[string]string, len(specs))
	for _, spec := range specs {
		name, dir, ok := strings.Cut(spec, "=")
		name, dir = strings.TrimSpace(name), strings.TrimSpace(dir)
		if !ok || name == "" || dir == "" {
			return nil, fmt.Errorf("invalid download root %q: want NAME=PATH", spec)
		}
		if !app.ValidFileRootID(name) {
			return nil, fmt.Errorf("invalid download root name %q: use letters, digits, '-' and '_'", name)
		}
		if name == app.FileRootDownloads {
			return nil, fmt.Errorf("download root name %q is reserved for --output", name)
		}
		if _, dup := roots[name]; dup {
			return nil, fmt.Errorf("duplicate download root name %q", name)
		}
		abs, err := filepath.Abs(dir)
		if err != nil {
			return nil, fmt.Errorf("resolve download root %q: %w", name, err)
		}
		roots[name] = abs
	}
	return roots, nil
}

func resolveHostFSMode(raw string, trustLocal bool) (bool, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "auto":
		return trustLocal, nil
	case "true", "1", "yes", "on":
		return true, nil
	case "false", "0", "no", "off":
		return false, nil
	default:
		return false, fmt.Errorf("invalid --host-fs %q: must be auto, true, or false", raw)
	}
}

func discoverRootsDir(rootsDir string, roots map[string]string) {
	rootsDir = strings.TrimSpace(rootsDir)
	if rootsDir == "" {
		return
	}
	entries, err := os.ReadDir(rootsDir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") || name == app.FileRootDownloads || !app.ValidFileRootID(name) {
			continue
		}
		if _, exists := roots[name]; exists {
			continue
		}
		child := filepath.Join(rootsDir, name)
		info, serr := os.Stat(child)
		if serr != nil || !info.IsDir() {
			continue
		}
		if abs, aerr := filepath.Abs(child); aerr == nil {
			child = abs
		}
		roots[name] = child
	}
}

func appendHostFSRoots(roots map[string]string, customRoot, homeDir, fsRoot string) {
	if customRoot = strings.TrimSpace(customRoot); customRoot != "" {
		if abs, err := filepath.Abs(customRoot); err == nil {
			customRoot = abs
		}
		if info, err := os.Stat(customRoot); err == nil && info.IsDir() {
			if _, exists := roots[app.FileRootHost]; !exists {
				roots[app.FileRootHost] = customRoot
			}
		}
		return
	}
	if homeDir = strings.TrimSpace(homeDir); homeDir != "" {
		if abs, err := filepath.Abs(homeDir); err == nil {
			homeDir = abs
		}
		if info, err := os.Stat(homeDir); err == nil && info.IsDir() && filepath.Dir(homeDir) != homeDir {
			if _, exists := roots[app.FileRootHome]; !exists {
				roots[app.FileRootHome] = homeDir
			}
		}
	}
	if fsRoot = strings.TrimSpace(fsRoot); fsRoot != "" {
		if abs, err := filepath.Abs(fsRoot); err == nil {
			fsRoot = abs
		}
		if info, err := os.Stat(fsRoot); err == nil && info.IsDir() {
			if _, exists := roots[app.FileRootHost]; !exists {
				roots[app.FileRootHost] = fsRoot
			}
		}
	}
}

func defaultFilesystemRoot(homeDir string) string {
	if os.PathSeparator == '/' {
		return "/"
	}
	if vol := filepath.VolumeName(homeDir); vol != "" {
		return vol + string(os.PathSeparator)
	}
	if cwd, err := os.Getwd(); err == nil {
		if vol := filepath.VolumeName(cwd); vol != "" {
			return vol + string(os.PathSeparator)
		}
	}
	return string(os.PathSeparator)
}

// resolveServeListen resolves the bind address. An explicit --web-listen wins;
// otherwise --host and --port are resolved independently by flag > env >
// default so Docker can pass --host 0.0.0.0 while keeping the default port.
func resolveServeListen(cmd *cobra.Command) (string, error) {
	if cmd.Flags().Changed("web-listen") {
		if v := strings.TrimSpace(flagWebListen); v != "" {
			return v, nil
		}
		return "", fmt.Errorf("--web-listen must not be empty")
	}
	hostExplicit := cmd.Flags().Changed("host") || strings.TrimSpace(os.Getenv(webHostEnv)) != "" || strings.TrimSpace(os.Getenv("TANSU_WEB_HOST")) != ""
	portExplicit := cmd.Flags().Changed("port") || strings.TrimSpace(os.Getenv(webPortEnv)) != "" || strings.TrimSpace(os.Getenv("TANSU_WEB_PORT")) != ""
	if !hostExplicit && !portExplicit {
		if v := strings.TrimSpace(os.Getenv(webListenEnv)); v != "" {
			return v, nil
		}
	}

	host := defaultWebHost
	if v := strings.TrimSpace(flagWebHost); cmd.Flags().Changed("host") {
		host = v
	} else if v := firstNonEmpty(os.Getenv(webHostEnv), os.Getenv("TANSU_WEB_HOST")); v != "" {
		host = strings.TrimSpace(v)
	}
	if host == "" {
		return "", fmt.Errorf("--host must not be empty")
	}

	port := defaultWebPort
	switch {
	case cmd.Flags().Changed("port"):
		port = flagWebPort
	default:
		if raw := strings.TrimSpace(firstNonEmpty(os.Getenv(webPortEnv), os.Getenv("TANSU_WEB_PORT"))); raw != "" {
			parsed, err := strconv.Atoi(raw)
			if err != nil {
				return "", fmt.Errorf("invalid port %q: %w", raw, err)
			}
			port = parsed
		}
	}
	if port < 1 || port > 65535 {
		return "", fmt.Errorf("--port must be between 1 and 65535 (got %d)", port)
	}
	return net.JoinHostPort(host, strconv.Itoa(port)), nil
}

// applyDataDirDefaults redirects paths that still hold their CLI defaults into
// the data directory, and keeps config/cache/token state on the volume.
func applyDataDirDefaults(cmd *cobra.Command, dataDir string) {
	if !cmd.Flags().Changed("output") {
		flagOutput = filepath.Join(dataDir, "downloads")
	}
	if !cmd.Flags().Changed("vault") {
		flagVaultRoot = filepath.Join(dataDir, "vault")
	}
	if !cmd.Flags().Changed("cookies") && strings.TrimSpace(flagCookies) == "" {
		flagCookies = defaultCookieStorePath(dataDir)
	}
	if strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")) == "" {
		_ = os.Setenv("XDG_CONFIG_HOME", filepath.Join(dataDir, "config"))
	}
	if strings.TrimSpace(os.Getenv("XDG_CACHE_HOME")) == "" {
		_ = os.Setenv("XDG_CACHE_HOME", filepath.Join(dataDir, "cache"))
	}
}

// defaultCookieStorePath chooses the managed cookie directory under dataDir,
// migrating a legacy <data-dir>/cookies.txt into it so existing exports remain
// visible alongside newer site-specific files.
func defaultCookieStorePath(dataDir string) string {
	cookieDir := filepath.Join(dataDir, "cookies")
	legacy := filepath.Join(dataDir, "cookies.txt")
	legacyInfo, legacyErr := os.Stat(legacy)
	hasLegacy := legacyErr == nil && !legacyInfo.IsDir()
	if hasLegacy {
		if err := os.MkdirAll(cookieDir, 0o700); err != nil {
			return legacy
		}
		dst := filepath.Join(cookieDir, "cookies.txt")
		if _, err := os.Stat(dst); os.IsNotExist(err) {
			if err := os.Rename(legacy, dst); err != nil {
				data, rerr := os.ReadFile(legacy)
				if rerr != nil || os.WriteFile(dst, data, 0o600) != nil {
					return legacy
				}
			}
		}
	}
	if err := os.MkdirAll(cookieDir, 0o700); err != nil {
		return legacy
	}
	return cookieDir
}

// applyStateDirEnv points the durable stores at the state directory unless
// the operator already chose an explicit override.
func applyStateDirEnv(stateDir string) {
	defaults := map[string]string{
		"TANSU_SESSION_DIR":     filepath.Join(stateDir, "sessions"),
		"TANSU_HISTORY_FILE":    filepath.Join(stateDir, "history.json"),
		"TANSU_WATCH_FILE":      filepath.Join(stateDir, "watch.json"),
		"TANSU_COLLECTION_FILE": filepath.Join(stateDir, "collections.json"),
	}
	for key, value := range defaults {
		if strings.TrimSpace(os.Getenv(key)) == "" {
			_ = os.Setenv(key, value)
		}
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// isLoopbackListen reports whether the listen host is an explicit loopback
// name or IP. Empty/wildcard/LAN/public hosts fail closed to token auth.
func isLoopbackListen(listen string) bool {
	host, _, err := net.SplitHostPort(listen)
	if err != nil {
		return false
	}
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// resolveWebAuth picks the auth mode. An explicit token (flag/env) always
// enables token auth; otherwise mode selects local Host/Origin trust or the
// persisted/generated token.
func resolveWebAuth(mode string, loopback bool) (webAuth, error) {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" {
		mode = "auto"
	}
	switch mode {
	case "auto", "local", "token":
	default:
		return webAuth{}, fmt.Errorf("invalid --web-auth %q: must be auto, local, or token", mode)
	}
	if t := strings.TrimSpace(flagWebToken); t != "" {
		return webAuth{token: t, source: "flag"}, nil
	}
	if t := strings.TrimSpace(os.Getenv(webAuthEnv)); t != "" {
		return webAuth{token: t, source: "env"}, nil
	}
	switch mode {
	case "local":
		return webAuth{source: "local", trustLocal: true}, nil
	case "auto":
		if loopback {
			return webAuth{source: "loopback", trustLocal: true}, nil
		}
	}
	token, source, err := resolvePersistedWebToken()
	if err != nil {
		return webAuth{}, err
	}
	return webAuth{token: token, source: source}, nil
}

// resolvePersistedWebToken picks the token from the persisted file or
// generates one. A generated token is persisted (0600) and flagged for the
// one-time print.
func resolvePersistedWebToken() (token string, source string, err error) {
	path, perr := webTokenPath()
	if perr != nil {
		// Without a config directory we cannot persist; generate an ephemeral
		// token so the server still runs (single-session dev use).
		t, gerr := generateWebToken()
		if gerr != nil {
			return "", "", gerr
		}
		return t, "generated (ephemeral)", nil
	}
	if data, rerr := os.ReadFile(path); rerr == nil {
		if t := strings.TrimSpace(string(data)); t != "" {
			return t, "persisted", nil
		}
	}
	t, gerr := generateWebToken()
	if gerr != nil {
		return "", "", gerr
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", "", fmt.Errorf("create config dir: %w", err)
	}
	if err := os.WriteFile(path, []byte(t+"\n"), 0o600); err != nil {
		return "", "", fmt.Errorf("write web token: %w", err)
	}
	return t, "generated", nil
}

func webTokenPath() (string, error) {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "tansu", webTokenFile), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "tansu", webTokenFile), nil
}

func generateWebToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate web token: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

// printServeBanner prints the one-time startup information: URL, auth mode,
// token source, and how to stop. The token itself is printed only when it was
// generated by this run (a persisted token is assumed known).
func printServeBanner(cmd *cobra.Command, listen string, auth webAuth) {
	out := cmd.ErrOrStderr()
	_, _ = fmt.Fprintf(out, "tansu serve listening on http://%s\n", listen)
	if auth.trustLocal {
		_, _ = fmt.Fprintf(out, "API: http://%s/api/v1/health (public) — local Host/Origin trust is active; no token needed (publish this port on loopback only)\n", listen)
	} else {
		_, _ = fmt.Fprintf(out, "API: http://%s/api/v1/health (no auth), healthcheck http://%s/healthz — everything else needs the bearer token\n", listen, listen)
		if auth.source == "generated" || auth.source == "generated (ephemeral)" {
			_, _ = fmt.Fprintf(out, "web token (printed once; source: %s):\n  %s\n", auth.source, auth.token)
		} else {
			_, _ = fmt.Fprintf(out, "web token: %s (not re-printed)\n", auth.source)
		}
	}
	if web.Dist() == nil {
		_, _ = fmt.Fprint(out, "note: no embedded SPA (web/dist is empty); run `make web-build` and rebuild to serve the UI\n")
	}
	_, _ = fmt.Fprint(out, "press Ctrl+C to stop\n")
}
