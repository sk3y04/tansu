package main

// applyFlagDefaults tests: a synthetic command tree proves the precedence
// (command line wins), the tolerance (unknown keys ignored) and the failure
// modes (missing explicit file errors, malformed default warns).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func testFlagCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "test"}
	var (
		quality     string
		concurrency int
		audioOnly   bool
	)
	cmd.Flags().StringVar(&quality, "quality", "best", "")
	cmd.Flags().IntVar(&concurrency, "concurrency", 4, "")
	cmd.Flags().BoolVar(&audioOnly, "audio-only", false, "")
	cmd.SetHelpFunc(func(*cobra.Command, []string) {})
	return cmd
}

func writeFlagConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestApplyFlagDefaultsSetsUnchangedOnly(t *testing.T) {
	path := writeFlagConfig(t, `{"quality":"720","concurrency":8,"audio-only":true,"unknown-key":"x"}`)
	cmd := testFlagCommand()
	if err := cmd.Flags().Set("concurrency", "2"); err != nil { // command line wins
		t.Fatal(err)
	}
	warnings, err := applyFlagDefaults(cmd, path)
	if err != nil {
		t.Fatalf("applyFlagDefaults: %v", err)
	}
	if len(warnings) != 0 {
		t.Fatalf("warnings = %v, want none", warnings)
	}
	if got, _ := cmd.Flags().GetString("quality"); got != "720" {
		t.Errorf("quality = %q, want 720", got)
	}
	if got, _ := cmd.Flags().GetInt("concurrency"); got != 2 {
		t.Errorf("concurrency = %d, want 2 (command line must win)", got)
	}
	if got, _ := cmd.Flags().GetBool("audio-only"); !got {
		t.Error("audio-only = false, want true")
	}
}

func TestApplyFlagDefaultsBadValueWarns(t *testing.T) {
	path := writeFlagConfig(t, `{"concurrency":"not-a-number","quality":"720"}`)
	cmd := testFlagCommand()
	warnings, err := applyFlagDefaults(cmd, path)
	if err != nil {
		t.Fatalf("applyFlagDefaults: %v", err)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "--concurrency") {
		t.Fatalf("warnings = %v, want exactly the concurrency complaint", warnings)
	}
	if got, _ := cmd.Flags().GetString("quality"); got != "720" {
		t.Errorf("quality = %q, want the good key still applied", got)
	}
}

func TestApplyFlagDefaultsMissingExplicitPathErrors(t *testing.T) {
	cmd := testFlagCommand()
	missing := filepath.Join(t.TempDir(), "nope.json")
	if _, err := applyFlagDefaults(cmd, missing); err == nil {
		t.Fatal("an explicit --config that does not exist must be an error")
	}
}

func TestApplyFlagDefaultsMissingDefaultPathIsQuiet(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir()) // default path does not exist
	cmd := testFlagCommand()
	warnings, err := applyFlagDefaults(cmd, "")
	if err != nil {
		t.Fatalf("applyFlagDefaults: %v", err)
	}
	if len(warnings) != 0 {
		t.Fatalf("warnings = %v, want none", warnings)
	}
}

func TestApplyFlagDefaultsMalformedDefaultWarns(t *testing.T) {
	xdg := t.TempDir()
	if err := os.MkdirAll(filepath.Join(xdg, "provenance"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(xdg, "provenance", "config.json"), []byte("{oops"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", xdg)
	cmd := testFlagCommand()
	warnings, err := applyFlagDefaults(cmd, "")
	if err != nil {
		t.Fatalf("a malformed default file must degrade to a warning, got %v", err)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "ignored") {
		t.Fatalf("warnings = %v, want the ignore complaint", warnings)
	}
}
