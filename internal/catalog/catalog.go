// Package catalog provides persistence interfaces and a JSON adapter
// for archive collection metadata.
package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/sk3y04/provenance-engine/internal/archive"
	"github.com/sk3y04/provenance-engine/internal/atomicfile"
	"github.com/sk3y04/provenance-engine/internal/filelock"
)

var mu sync.Mutex

// LoadCollections reads the collection metadata stored in vaultRoot.
func LoadCollections(vaultRoot string) ([]archive.Collection, error) {
	mu.Lock()
	defer mu.Unlock()

	path := filepath.Join(vaultRoot, "collections.json")
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read collections: %w", err)
	}
	var cols []archive.Collection
	if err := json.Unmarshal(data, &cols); err != nil {
		return nil, fmt.Errorf("unmarshal collections: %w", err)
	}
	return cols, nil
}

// SaveCollections atomically writes collection metadata to vaultRoot.
func SaveCollections(vaultRoot string, cols []archive.Collection) error {
	mu.Lock()
	defer mu.Unlock()
	lk, err := filelock.Acquire(context.Background(), filepath.Join(vaultRoot, "collections.json"))
	if err != nil {
		return err
	}
	defer func() { _ = lk.Release() }()

	path := filepath.Join(vaultRoot, "collections.json")
	data, err := json.MarshalIndent(cols, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal: %w", err)
	}
	if err := atomicfile.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("write: %w", err)
	}
	return nil
}

// UpsertCollection inserts or updates a collection, preserving its creation
// time on update.
func UpsertCollection(vaultRoot string, col archive.Collection) error {
	mu.Lock()
	defer mu.Unlock()
	lk, err := filelock.Acquire(context.Background(), filepath.Join(vaultRoot, "collections.json"))
	if err != nil {
		return err
	}
	defer func() { _ = lk.Release() }()
	cols, err := loadLocked(vaultRoot)
	if err != nil {
		return err
	}
	found := false
	for i, c := range cols {
		if c.Name == col.Name {
			// A re-archive must not reset the recorded creation time; only a
			// missing one on the stored record falls back to the caller's.
			if !c.CreatedAt.IsZero() {
				col.CreatedAt = c.CreatedAt
			}
			cols[i] = col
			found = true
			break
		}
	}
	if !found {
		cols = append(cols, col)
	}
	return saveLocked(vaultRoot, cols)
}

// GetCollection returns the named collection from vaultRoot.
func GetCollection(vaultRoot, name string) (*archive.Collection, error) {
	cols, err := LoadCollections(vaultRoot)
	if err != nil {
		return nil, err
	}
	for _, c := range cols {
		if c.Name == name {
			return &c, nil
		}
	}
	return nil, fmt.Errorf("archive collection %q not found", name)
}

// ListRevisions returns the IDs of revisions stored in vaultRoot.
func ListRevisions(vaultRoot string) ([]string, error) {
	dir := filepath.Join(vaultRoot, "revisions")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var ids []string
	for _, e := range entries {
		if e.IsDir() {
			ids = append(ids, e.Name())
		}
	}
	return ids, nil
}

func loadLocked(vaultRoot string) ([]archive.Collection, error) {
	path := filepath.Join(vaultRoot, "collections.json")
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read collections: %w", err)
	}
	var cols []archive.Collection
	if err := json.Unmarshal(data, &cols); err != nil {
		return nil, fmt.Errorf("unmarshal collections: %w", err)
	}
	return cols, nil
}

func saveLocked(vaultRoot string, cols []archive.Collection) error {
	path := filepath.Join(vaultRoot, "collections.json")
	data, err := json.MarshalIndent(cols, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal: %w", err)
	}
	if err := atomicfile.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("write: %w", err)
	}
	return nil
}
