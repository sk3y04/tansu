package engine

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// writeVaultFixture builds a small on-disk vault: one collection, one revision and
// two captures with manifests.
func writeVaultFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()

	collections := []map[string]any{{
		"name":        "field-recordings",
		"description": "live sets",
		"created_at":  "2026-01-01T00:00:00Z",
		"updated_at":  "2026-01-02T00:00:00Z",
	}}
	data, err := json.Marshal(collections)
	if err != nil {
		t.Fatalf("marshal collections: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "collections.json"), data, 0o600); err != nil {
		t.Fatalf("write collections: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(root, "revisions", "rev-1"), 0o750); err != nil {
		t.Fatalf("mkdir revisions: %v", err)
	}

	capture := func(dir, source, site string, titles ...string) {
		runs := filepath.Join(root, dir, ".provenance", "runs")
		if err := os.MkdirAll(runs, 0o750); err != nil {
			t.Fatalf("mkdir runs: %v", err)
		}
		items := make([]map[string]any, 0, len(titles))
		for i, title := range titles {
			items = append(items, map[string]any{
				"external_id":     title,
				"url":             source + "/" + title,
				"title":           title,
				"extractor":       "fixture",
				"downloaded_path": title + ".mp4",
				"byte_size":       1024 * (i + 1),
				"sha256":          "00",
				"captured_at":     "2026-02-01T00:00:00Z",
			})
		}
		manifest := map[string]any{
			"format":        "provenance/capture+1",
			"source_url":    source,
			"site":          site,
			"downloaded_at": "2026-02-01T12:00:00Z",
			"output_dir":    dir,
			"tool":          "slskd",
			"tool_version":  "0.26.x",
			"items":         items,
		}
		raw, err := json.Marshal(manifest)
		if err != nil {
			t.Fatalf("marshal manifest: %v", err)
		}
		if err := os.WriteFile(filepath.Join(runs, "2026-02-01T120000Z.json"), raw, 0o600); err != nil {
			t.Fatalf("write manifest: %v", err)
		}
	}

	capture("albums/one", "https://example.com/albums/one", "example", "First Track", "Second Track")
	capture("albums/two", "https://example.org/albums/two", "example-org", "Night Session")
	return root
}

// TestVaultBrowseReadsTheOnDiskVault proves the app can show what the vault
// already contains without a database: collections, revisions and capture
// manifests with their item counts and bytes.
func TestVaultBrowseReadsTheOnDiskVault(t *testing.T) {
	root := writeVaultFixture(t)

	overview, err := VaultBrowse(context.Background(), root, 0)
	if err != nil {
		t.Fatalf("browse: %v", err)
	}
	if len(overview.Collections) != 1 || overview.Collections[0].Name != "field-recordings" {
		t.Fatalf("collections = %+v", overview.Collections)
	}
	if overview.Revisions != 1 {
		t.Fatalf("revisions = %d, want 1", overview.Revisions)
	}
	if len(overview.Captures) != 2 {
		t.Fatalf("captures = %d, want 2", len(overview.Captures))
	}
	// Newest first: both fixtures share a timestamp, so assert on content.
	var found bool
	for _, capture := range overview.Captures {
		if capture.SourceURL == "https://example.com/albums/one" {
			found = true
			if capture.Items != 2 {
				t.Fatalf("items = %d, want 2", capture.Items)
			}
			if capture.Bytes != 3*1024 {
				t.Fatalf("bytes = %d, want 3072", capture.Bytes)
			}
			if len(capture.Titles) != 2 || capture.Titles[0] != "First Track" {
				t.Fatalf("titles = %v", capture.Titles)
			}
			if capture.Site != "example" || capture.Tool != "slskd" {
				t.Fatalf("capture = %+v", capture)
			}
		}
	}
	if !found {
		t.Fatalf("first capture missing: %+v", overview.Captures)
	}
}

// TestVaultBrowseRespectsTheLimit proves a limit truncates rather than silently
// dropping.
func TestVaultBrowseRespectsTheLimit(t *testing.T) {
	root := writeVaultFixture(t)
	overview, err := VaultBrowse(context.Background(), root, 1)
	if err != nil {
		t.Fatalf("browse: %v", err)
	}
	if len(overview.Captures) != 1 || !overview.Truncated {
		t.Fatalf("captures = %d, truncated = %v, want 1 and true", len(overview.Captures), overview.Truncated)
	}
}

// TestVaultSearchMatchesTitlesAndSources pins what the search covers: item titles,
// source URLs and sites — not full text of any file.
func TestVaultSearchMatchesTitlesAndSources(t *testing.T) {
	root := writeVaultFixture(t)

	for _, tc := range []struct {
		query string
		want  int
	}{
		{"first track", 1},
		{"NIGHT session", 1},
		{"example.org", 1},
		{"slskd", 2},
		{"nothing-matches", 0},
	} {
		hits, err := VaultSearch(context.Background(), root, tc.query, 0)
		if err != nil {
			t.Fatalf("%q: %v", tc.query, err)
		}
		if len(hits) != tc.want {
			t.Errorf("%q: hits = %d, want %d", tc.query, len(hits), tc.want)
		}
	}
}

// TestVaultRejectsBadRootsAndQueries keeps mistakes local.
func TestVaultRejectsBadRootsAndQueries(t *testing.T) {
	root := writeVaultFixture(t)

	if _, err := VaultBrowse(context.Background(), "relative", 0); !errors.Is(err, ErrVaultRoot) {
		t.Fatalf("relative root: err = %v", err)
	}
	if _, err := VaultBrowse(context.Background(), filepath.Join(root, "collections.json"), 0); !errors.Is(err, ErrVaultRoot) {
		t.Fatalf("file as root: err = %v", err)
	}
	if _, err := VaultBrowse(context.Background(), filepath.Join(root, "missing"), 0); !errors.Is(err, ErrVaultRoot) {
		t.Fatalf("missing root: err = %v", err)
	}
	if _, err := VaultSearch(context.Background(), root, "  ", 0); !errors.Is(err, ErrVaultQuery) {
		t.Fatalf("empty query: err = %v", err)
	}
}

// TestVaultSkipsAMalformedManifest proves one corrupt file cannot hide the rest.
func TestVaultSkipsAMalformedManifest(t *testing.T) {
	root := writeVaultFixture(t)
	runs := filepath.Join(root, "albums", "one", ".provenance", "runs")
	if err := os.WriteFile(filepath.Join(runs, "broken.json"), []byte("{not json"), 0o600); err != nil {
		t.Fatalf("write broken manifest: %v", err)
	}

	overview, err := VaultBrowse(context.Background(), root, 0)
	if err != nil {
		t.Fatalf("browse: %v", err)
	}
	if len(overview.Captures) != 2 {
		t.Fatalf("captures = %d, want 2 (the broken one is skipped)", len(overview.Captures))
	}
	_ = time.Now()
}
