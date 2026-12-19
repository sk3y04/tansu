package config

// Tests for the flag-defaults file: parsing, normalization and the XDG path
// resolution the CLI applies before any command runs.

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadFlagDefaultsNormalizes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	body := `{
		"quality": "720",
		"concurrency": 8,
		"audio-only": true,
		"speed-limit": 5.5,
		"session": null,
		"  padded  ": "trimmed-key-is-not-trimmed",
		"" : "empty-key-dropped"
	}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := LoadFlagDefaults(path)
	if err != nil {
		t.Fatalf("LoadFlagDefaults: %v", err)
	}
	want := map[string]string{
		"quality":     "720",
		"concurrency": "8",
		"audio-only":  "true",
		"speed-limit": "5.5",
		"padded":      "trimmed-key-is-not-trimmed",
	}
	if len(got) != len(want) {
		t.Fatalf("loaded %d keys (%v), want %d", len(got), got, len(want))
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("key %q = %q, want %q", k, got[k], v)
		}
	}
	if _, ok := got["session"]; ok {
		t.Error("null entry should be dropped")
	}
	if _, ok := got[""]; ok {
		t.Error("empty key should be dropped")
	}
}

func TestLoadFlagDefaultsErrors(t *testing.T) {
	dir := t.TempDir()
	cases := map[string]string{
		"malformed": `{"quality": }`,
		"array":     `[1,2,3]`,
		"object":    `{"nested": {"a": "b"}}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(dir, name+".json")
			if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadFlagDefaults(path); err == nil {
				t.Fatal("want an error")
			}
		})
	}
	t.Run("missing", func(t *testing.T) {
		_, err := LoadFlagDefaults(filepath.Join(dir, "nope.json"))
		if !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("err = %v, want fs.ErrNotExist", err)
		}
	})
}

func TestDefaultFlagConfigPathRespectsXDG(t *testing.T) {
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)
	got := DefaultFlagConfigPath()
	want := filepath.Join(xdg, "provenance", FlagConfigFileName)
	if got != want {
		t.Fatalf("DefaultFlagConfigPath = %q, want %q", got, want)
	}
}
