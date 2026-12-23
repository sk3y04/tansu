package catalog

import (
	"testing"
	"time"

	"github.com/sk3y04/provenance-engine/internal/archive"
)

func TestJSONCollectionUpsertRoundTrip(t *testing.T) {
	root := t.TempDir()
	created := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	if err := UpsertCollection(root, archive.Collection{
		Name:        "docs",
		VaultRoot:   root,
		Description: "first",
		CreatedAt:   created,
		UpdatedAt:   created,
	}); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	got, err := GetCollection(root, "docs")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Name != "docs" || got.VaultRoot != root || got.Description != "first" || !got.CreatedAt.Equal(created) {
		t.Fatalf("stored collection = %+v", got)
	}

	// A re-archive updates the description but keeps the recorded creation time,
	// whatever CreatedAt the caller passes.
	later := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	if err := UpsertCollection(root, archive.Collection{
		Name:        "docs",
		VaultRoot:   root,
		Description: "second",
		CreatedAt:   later,
		UpdatedAt:   later,
	}); err != nil {
		t.Fatalf("re-upsert: %v", err)
	}
	got, err = GetCollection(root, "docs")
	if err != nil {
		t.Fatalf("get after re-upsert: %v", err)
	}
	if got.Description != "second" {
		t.Errorf("description = %q, want %q", got.Description, "second")
	}
	if !got.CreatedAt.Equal(created) {
		t.Errorf("CreatedAt = %v, want the recorded %v", got.CreatedAt, created)
	}

	if err := UpsertCollection(root, archive.Collection{
		Name:      "media",
		VaultRoot: root,
		CreatedAt: later,
		UpdatedAt: later,
	}); err != nil {
		t.Fatalf("upsert media: %v", err)
	}
	cols, err := LoadCollections(root)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(cols) != 2 {
		t.Fatalf("collections = %d, want 2", len(cols))
	}
}
