package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// TestCollectionsAndWatchesReadTheCLIStores proves the app can show the recurring
// sources an operator configured, with their last run, without touching them.
func TestCollectionsAndWatchesReadTheCLIStores(t *testing.T) {
	dir := t.TempDir()

	collections := map[string]any{
		"collections": map[string]any{
			"lectures": map[string]any{
				"name":      "lectures",
				"url":       "https://example.com/lectures",
				"site":      "example",
				"seen_ids":  map[string]bool{"a": true, "b": true},
				"last_sync": "2026-03-01T10:00:00Z",
				"last_result": map[string]any{
					"at":      "2026-03-01T10:00:00Z",
					"total":   10,
					"new":     2,
					"skipped": 8,
					"failed":  0,
				},
			},
		},
	}
	collectionPath := filepath.Join(dir, "collections.json")
	writeJSON(t, collectionPath, collections)
	t.Setenv("PROVENANCE_COLLECTION_FILE", collectionPath)

	watches := map[string]any{
		"subscriptions": map[string]any{
			"daily": map[string]any{
				"name":              "daily",
				"url":               "https://example.com/feed",
				"last_run_at":       "2026-03-02T09:00:00Z",
				"last_run_duration": int64(1_500_000_000),
				"last_run_status":   "ok",
			},
		},
	}
	watchPath := filepath.Join(dir, "watch.json")
	writeJSON(t, watchPath, watches)
	t.Setenv("PROVENANCE_WATCH_FILE", watchPath)

	got, err := Collections(context.Background())
	if err != nil {
		t.Fatalf("collections: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("collections = %d, want 1", len(got))
	}
	entry := got[0]
	if entry.Name != "lectures" || entry.URL != "https://example.com/lectures" || entry.Site != "example" {
		t.Fatalf("collection = %+v", entry)
	}
	if entry.Seen != 2 {
		t.Fatalf("seen = %d, want 2", entry.Seen)
	}
	if entry.Total != 10 || entry.New != 2 || entry.Skipped != 8 {
		t.Fatalf("last counts = %+v", entry)
	}
	if entry.LastRun.At.IsZero() {
		t.Fatal("last run timestamp is missing")
	}

	subs, err := Watches(context.Background())
	if err != nil {
		t.Fatalf("watches: %v", err)
	}
	if len(subs) != 1 {
		t.Fatalf("watches = %d, want 1", len(subs))
	}
	if subs[0].Name != "daily" || subs[0].LastRun.Status != "ok" {
		t.Fatalf("watch = %+v", subs[0])
	}
	if subs[0].LastRun.DurationMS != 1500 {
		t.Fatalf("duration = %d ms, want 1500", subs[0].LastRun.DurationMS)
	}
}

// TestSubscriptionsAreEmptyWithoutStores proves a fresh install lists nothing
// instead of failing.
func TestSubscriptionsAreEmptyWithoutStores(t *testing.T) {
	t.Setenv("PROVENANCE_COLLECTION_FILE", filepath.Join(t.TempDir(), "none.json"))
	t.Setenv("PROVENANCE_WATCH_FILE", filepath.Join(t.TempDir(), "none.json"))

	collections, err := Collections(context.Background())
	if err != nil {
		t.Fatalf("collections: %v", err)
	}
	if len(collections) != 0 {
		t.Fatalf("collections = %d, want 0", len(collections))
	}
	watches, err := Watches(context.Background())
	if err != nil {
		t.Fatalf("watches: %v", err)
	}
	if len(watches) != 0 {
		t.Fatalf("watches = %d, want 0", len(watches))
	}
}

func writeJSON(t *testing.T, path string, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal fixture: %v", err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
}
