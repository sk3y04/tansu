package catalog

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/sk3y04/provenance-engine/internal/blobstore"
)

// GarbageCollect removes blobs not referenced by any revision manifest. When
// dryRun is true it reports the orphaned blobs without deleting them.
func GarbageCollect(vaultRoot string, dryRun bool) ([]string, error) {
	bs := blobstore.New(vaultRoot)
	diskBlobs, err := bs.List()
	if err != nil {
		return nil, fmt.Errorf("list blobs: %w", err)
	}

	diskSet := make(map[string]bool)
	for _, h := range diskBlobs {
		diskSet[h] = true
	}

	refBlobs, err := referencedBlobsFromFilesystem(vaultRoot)
	if err != nil {
		return nil, fmt.Errorf("list referenced: %w", err)
	}

	var orphans []string
	for h := range diskSet {
		if !refBlobs[h] {
			orphans = append(orphans, h)
		}
	}

	if dryRun {
		return orphans, nil
	}

	var failed int
	for _, h := range orphans {
		if err := bs.Remove(h); err != nil {
			failed++
		}
	}
	if failed > 0 {
		return orphans, fmt.Errorf("garbage collect: %d of %d orphaned blobs could not be removed", failed, len(orphans))
	}

	return orphans, nil
}

func referencedBlobsFromFilesystem(vaultRoot string) (map[string]bool, error) {
	ref := make(map[string]bool)
	revDir := filepath.Join(vaultRoot, "revisions")
	entries, err := os.ReadDir(revDir)
	if os.IsNotExist(err) {
		return ref, nil
	}
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		manifestPath := filepath.Join(revDir, entry.Name(), "manifest.json")
		data, err := os.ReadFile(manifestPath)
		if err != nil {
			// Fail closed. Skipping an unreadable revision would make every blob it
			// referenced look orphaned and delete them, so a read error aborts the
			// run instead.
			if errors.Is(err, fs.ErrNotExist) {
				return nil, fmt.Errorf("revision %s has no manifest; refusing to garbage-collect", entry.Name())
			}
			return nil, fmt.Errorf("read revision %s: %w", entry.Name(), err)
		}
		for _, sha := range extractSHA256s(data) {
			// Blob names on disk are lower-case; a manifest may carry upper-case
			// hex, and matching case-sensitively would delete a referenced blob.
			ref[strings.ToLower(sha)] = true
		}
	}
	return ref, nil
}

func extractSHA256s(data []byte) []string {
	var result []string
	str := string(data)
	// <=, not <: a digest can end the file, and missing it would orphan its blob.
	for i := 0; i <= len(str)-64; i++ {
		candidate := str[i : i+64]
		if isHex(candidate) {
			result = append(result, candidate)
			i += 63
		}
	}
	return result
}

func isHex(s string) bool {
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') && (c < 'A' || c > 'F') {
			return false
		}
	}
	return true
}
