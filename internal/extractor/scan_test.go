package extractor

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/sk3y04/provenance-engine/internal/capability"
	"github.com/sk3y04/provenance-engine/internal/engineerr"
)

// pinMissingTools empties PATH and points HOME at a fresh directory so no
// yt-dlp exists on PATH or in the go-ytdlp cache for the duration of the
// test. Without the pin, a host yt-dlp on PATH or a cached binary would make
// the lazy re-probe find a tool and collapse a "missing tool" premise.
func pinMissingTools(t *testing.T) {
	t.Helper()
	t.Setenv("PATH", t.TempDir())
	t.Setenv("HOME", t.TempDir())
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
	pinMissingTools(t)
	d := NewDeps() // probes the empty environment: yt-dlp missing
	if d.ToolAvailable(capability.ToolYtdlp) {
		t.Fatal("precondition: yt-dlp should be missing")
	}

	// An install lands a versioned binary in the go-ytdlp cache after the probe.
	cache := filepath.Join(os.Getenv("HOME"), ".cache", "go-ytdlp")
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
