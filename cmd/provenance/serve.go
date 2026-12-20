package main

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/sk3y04/provenance-engine/engine"
	"github.com/sk3y04/provenance-engine/internal/catalog"
	"github.com/sk3y04/provenance-engine/web"
	"github.com/sk3y04/provenance-engine/web/webapi"
	"github.com/spf13/cobra"
)

// serve runs the self-hosted web transport: REST + SSE + embedded SPA from
// one static binary. The server drives the engine in-process; it never shells
// out to the CLI. See docs/adr/web-ui.md.
const (
	defaultWebListen = "127.0.0.1:8791"
	webTokenEnv      = "PROVENANCE_WEB_TOKEN"
	webListenEnv     = "PROVENANCE_WEB_LISTEN"
	// webTokenFile lives next to the flag-defaults config so operators have
	// one place to look: $XDG_CONFIG_HOME/provenance/web-token.
	webTokenFile = "web-token"
)

var (
	flagWebListen string
	flagWebToken  string
)

func serveCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Run the self-hosted web UI (REST + SSE + embedded SPA)",
		Long: "serve starts the web transport on a loopback address by default and\n" +
			"serves the API, the SSE event streams and the embedded SPA from one\n" +
			"binary. It drives the engine in-process.\n\n" +
			"Authentication is a single shared bearer token: PROVENANCE_WEB_TOKEN\n" +
			"or --web-token. When neither is set, a token is generated on first run,\n" +
			"persisted to the provenance config directory and printed once. The\n" +
			"token is never logged, never echoed by the API and never embedded in\n" +
			"the SPA bundle.",
		RunE: func(cmd *cobra.Command, args []string) error {
			return runServe(cmd)
		},
	}
	cmd.Flags().StringVar(&flagWebListen, "web-listen", "", "Listen address (default 127.0.0.1:8791; env "+webListenEnv+")")
	cmd.Flags().StringVar(&flagWebToken, "web-token", "", "Shared bearer token (env "+webTokenEnv+"); generated and persisted when unset")
	cmd.Flags().StringVar(&flagOutput, "output", "./downloads", "Output directory for downloads")
	cmd.Flags().StringVar(&flagVaultRoot, "vault", "./provenance-vault", "Vault root directory for archive, verify and backup")
	cmd.Flags().StringVar(&flagArchiveCollection, "collection", "", "Vault collection name archive tasks write into (default 'default')")
	cmd.Flags().StringVar(&flagCookies, "cookies", "", "Path to Netscape cookies.txt backing the cookie-jar endpoints")
	return cmd
}

func runServe(cmd *cobra.Command) error {
	listen := firstNonEmpty(flagWebListen, os.Getenv(webListenEnv), defaultWebListen)

	token, tokenSource, err := resolveWebToken(cmd)
	if err != nil {
		return err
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
	if connStr := strings.TrimSpace(os.Getenv("PROVENANCE_DATABASE_URL")); connStr != "" {
		store, perr := catalog.NewPgStore(cmd.Context(), connStr)
		switch {
		case perr != nil:
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: PROVENANCE_DATABASE_URL set but PostgreSQL connect failed (%v); vault search falls back to manifest scan\n", perr)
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
		Engine:            eng,
		SessionConfig:     opts.Config,
		VaultRoot:         flagVaultRoot,
		ArchiveCollection: flagArchiveCollection,
		Dist:              web.Dist(),
		Token:             token,
		ListenAddr:        listen,
		StartedAt:         time.Now(),
	})

	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	printServeBanner(cmd, listen, token, tokenSource)

	if err := srv.ListenAndServe(ctx, listen); err != nil {
		return fmt.Errorf("serve: %w", err)
	}
	return nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// resolveWebToken picks the token: flag > env > persisted file > generate.
// A generated token is persisted (0600) and flagged for the one-time print.
func resolveWebToken(cmd *cobra.Command) (token string, source string, err error) {
	if t := strings.TrimSpace(flagWebToken); t != "" {
		return t, "flag", nil
	}
	if t := strings.TrimSpace(os.Getenv(webTokenEnv)); t != "" {
		return t, "env", nil
	}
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
		return filepath.Join(xdg, "provenance", webTokenFile), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "provenance", webTokenFile), nil
}

func generateWebToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate web token: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

// printServeBanner prints the one-time startup information: URL, token
// source, and how to stop. The token itself is printed only when it was
// generated by this run (a persisted token is assumed known).
func printServeBanner(cmd *cobra.Command, listen, token, source string) {
	out := cmd.ErrOrStderr()
	_, _ = fmt.Fprintf(out, "provenance serve listening on http://%s\n", listen)
	_, _ = fmt.Fprintf(out, "API: http://%s/v1/health (no auth) — everything else needs the bearer token\n", listen)
	if source == "generated" || source == "generated (ephemeral)" {
		_, _ = fmt.Fprintf(out, "web token (printed once; source: %s):\n  %s\n", source, token)
	} else {
		_, _ = fmt.Fprintf(out, "web token: %s (not re-printed)\n", source)
	}
	if web.Dist() == nil {
		_, _ = fmt.Fprint(out, "note: no embedded SPA (web/dist is empty); run `make web-build` and rebuild to serve the UI\n")
	}
	_, _ = fmt.Fprint(out, "press Ctrl+C to stop\n")
}
