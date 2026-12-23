package extractor

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/sk3y04/provenance-engine/internal/capability"
	"github.com/sk3y04/provenance-engine/internal/engineerr"
)

// isolateCache points os.UserCacheDir at a per-test directory on every platform
// so probes never read the real go-ytdlp cache.
func isolateCache(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	base, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	return base
}

// pinMissingTools empties PATH and isolates the cache so no yt-dlp exists on
// PATH or in the go-ytdlp cache for the duration of the test. Without the pin,
// a host yt-dlp on PATH or a cached binary would make the lazy re-probe find a
// tool and collapse a "missing tool" premise.
func pinMissingTools(t *testing.T) string {
	t.Helper()
	t.Setenv("PATH", t.TempDir())
	return isolateCache(t)
}

// TestEnsureYtdlpForScanHasNoSideEffectsWhenAutoInstallOff is the gate for a
// hosted Resolve: a missing tool must be a typed error, never a filesystem
// mutation, unless AutoInstall was explicitly enabled.
func TestEnsureYtdlpForScanHasNoSideEffectsWhenAutoInstallOff(t *testing.T) {
	pinMissingTools(t)
	d := &Deps{QueryIDs: &QueryIDCache{}} // Tools empty, AutoInstall false
	err := ensureYtdlpForScan(context.Background(), d, "https://example.invalid/x")
	if engineerr.KindOf(err) != engineerr.ExternalTool {
		t.Fatalf("KindOf = %q, want external_tool (%v)", engineerr.KindOf(err), err)
	}

	available := &Deps{
		QueryIDs: &QueryIDCache{},
		Tools:    capability.Set{{Name: capability.ToolYtdlp, Required: true, Available: true, Path: "/fake/yt-dlp"}},
	}
	if err := ensureYtdlpForScan(context.Background(), available, "https://example.invalid/x"); err != nil {
		t.Fatalf("available tool should not error, got %v", err)
	}
}

// TestEnsureYtdlpForScanReprobesStaleReport covers the serve regression: the
// engine probes its tool report once at construction and AutoInstall is off,
// so a tool installed afterwards — /v1/install warming the go-ytdlp cache, or
// a package manager — stayed invisible and every Resolve failed with
// "yt-dlp is not available" until the process restarted.
func TestEnsureYtdlpForScanReprobesStaleReport(t *testing.T) {
	cacheBase := pinMissingTools(t)
	d := NewDeps() // probes the empty environment: yt-dlp missing
	if d.ToolAvailable(capability.ToolYtdlp) {
		t.Fatal("precondition: yt-dlp should be missing")
	}

	// An install lands a versioned binary in the go-ytdlp cache after the probe.
	cache := filepath.Join(cacheBase, "go-ytdlp")
	if err := os.MkdirAll(cache, 0o755); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(cache, "yt-dlp-2026.11.23")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := ensureYtdlpForScan(context.Background(), d, "https://example.invalid/x"); err != nil {
		t.Fatalf("tool appeared after the probe; stale report must not be fatal: %v", err)
	}
	if !d.ToolAvailable(capability.ToolYtdlp) {
		t.Fatal("report should still say available after the re-probe")
	}
}
