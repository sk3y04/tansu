package engine

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"os"

	"github.com/sk3y04/provenance-engine/internal/catalog"
	"github.com/sk3y04/provenance-engine/internal/manifest"
)

// Vault
// -----------------------------------------------------------------------------
//
// The vault's Postgres-backed half (revisions, blobs, citations) belongs to the
// CLI: initialising a database is not something an app should do behind a user.
// What the app can do is read what is already on disk — the collections file, the
// revision ids and the capture manifests that downloads, encodes and imports
// wrote — and search inside those manifests.
//
// This is deliberately not full-text search: it matches source URLs, sites, item
// titles and authors in capture manifests. Anything wider needs the Postgres
// catalog, which this facade does not claim.

// Errors a caller can distinguish without parsing strings.
var (
	// ErrVaultRoot rejects a root that is empty, relative or not a directory.
	ErrVaultRoot = errors.New("engine: invalid vault root")
	// ErrVaultQuery rejects an empty search query.
	ErrVaultQuery = errors.New("engine: invalid vault query")
)

// Vault bounds.
const (
	// MaxVaultCaptures bounds how many captures one browse returns.
	MaxVaultCaptures = 500
	// MaxVaultQueryLen bounds the search text.
	MaxVaultQueryLen = 200
	// vaultScanDepth bounds how deep a capture manifest is looked for.
	vaultScanDepth = 6
)

// VaultCollection is one archive collection recorded in the vault.
type VaultCollection struct {
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// VaultCapture is one capture manifest found on disk.
type VaultCapture struct {
	// OutputDir is the capture's directory; it is the entry a user recognises.
	OutputDir    string    `json:"outputDir"`
	SourceURL    string    `json:"sourceUrl"`
	Site         string    `json:"site,omitempty"`
	Tool         string    `json:"tool,omitempty"`
	DownloadedAt time.Time `json:"downloadedAt"`
	Items        int       `json:"items"`
	Bytes        int64     `json:"bytes"`
	// Titles holds the first few item titles, which is what a search matched on.
	Titles []string `json:"titles,omitempty"`
}

// VaultOverview is the vault's on-disk state.
type VaultOverview struct {
	Root        string            `json:"root"`
	Collections []VaultCollection `json:"collections"`
	Revisions   int               `json:"revisions"`
	Captures    []VaultCapture    `json:"captures"`
	// Truncated reports that more captures exist than were returned.
	Truncated bool `json:"truncated"`
}

// VaultBrowse reads the vault's on-disk state: collections, revision count and
// the capture manifests under it.
func VaultBrowse(ctx context.Context, root string, limit int) (VaultOverview, error) {
	base, err := vaultRoot(root)
	if err != nil {
		return VaultOverview{}, err
	}
	if limit <= 0 || limit > MaxVaultCaptures {
		limit = MaxVaultCaptures
	}

	out := VaultOverview{Root: base}

	collections, err := catalog.LoadCollections(base)
	if err != nil {
		return VaultOverview{}, err
	}
	for _, collection := range collections {
		out.Collections = append(out.Collections, VaultCollection{
			Name:        collection.Name,
			Description: collection.Description,
			CreatedAt:   collection.CreatedAt,
			UpdatedAt:   collection.UpdatedAt,
		})
	}

	revisions, err := catalog.ListRevisions(base)
	if err != nil {
		return VaultOverview{}, err
	}
	out.Revisions = len(revisions)

	captures, truncated, err := collectCaptures(ctx, base, limit)
	if err != nil {
		return VaultOverview{}, err
	}
	out.Captures = captures
	out.Truncated = truncated
	return out, nil
}

// VaultSearch finds captures whose source, site, tool or item titles contain the
// query, case-insensitively.
func VaultSearch(ctx context.Context, root, query string, limit int) ([]VaultCapture, error) {
	base, err := vaultRoot(root)
	if err != nil {
		return nil, err
	}
	needle := strings.ToLower(strings.TrimSpace(query))
	if needle == "" || len(needle) > MaxVaultQueryLen {
		return nil, fmt.Errorf("%w: 1..%d characters", ErrVaultQuery, MaxVaultQueryLen)
	}
	if limit <= 0 || limit > MaxVaultCaptures {
		limit = MaxVaultCaptures
	}

	all, _, err := collectCaptures(ctx, base, 0)
	if err != nil {
		return nil, err
	}
	hits := make([]VaultCapture, 0, limit)
	for _, capture := range all {
		if len(hits) >= limit {
			break
		}
		if captureMatches(capture, needle) {
			hits = append(hits, capture)
		}
	}
	return hits, nil
}

// captureMatches reports whether any searchable field contains needle, which the
// caller has already lowercased.
func captureMatches(capture VaultCapture, needle string) bool {
	for _, field := range []string{capture.SourceURL, capture.Site, capture.Tool, capture.OutputDir} {
		if strings.Contains(strings.ToLower(field), needle) {
			return true
		}
	}
	for _, title := range capture.Titles {
		if strings.Contains(strings.ToLower(title), needle) {
			return true
		}
	}
	return false
}

// collectCaptures walks the vault for capture manifests, newest first. A limit of
// zero means every manifest is returned.
func collectCaptures(ctx context.Context, base string, limit int) ([]VaultCapture, bool, error) {
	var captures []VaultCapture
	truncated := false

	walkErr := filepath.WalkDir(base, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !entry.IsDir() {
			return nil
		}
		// Only .provenance/runs holds capture manifests; prune everything else so a
		// large vault is not walked file by file.
		if strings.HasPrefix(entry.Name(), ".") && entry.Name() != manifest.ProvenanceDir {
			return fs.SkipDir
		}
		if filepath.Dir(path) == base && entry.Name() == ".provenance" {
			return fs.SkipDir
		}
		if entry.Name() == ".provenance" {
			runs := filepath.Join(path, "runs")
			entries, err := readDirIfPresent(runs)
			if err != nil {
				return err
			}
			for _, run := range entries {
				if run.IsDir() || !strings.HasSuffix(run.Name(), ".json") {
					continue
				}
				capture, err := manifest.ReadCaptureManifest(filepath.Join(runs, run.Name()))
				if err != nil {
					// A malformed manifest is skipped: one corrupt file must not hide
					// the rest of the vault.
					continue
				}
				captures = append(captures, mapCapture(capture, filepath.Dir(path)))
			}
			return fs.SkipDir
		}
		if strings.Count(path, string(filepath.Separator))-strings.Count(base, string(filepath.Separator)) >= vaultScanDepth {
			return fs.SkipDir
		}
		return nil
	})
	if walkErr != nil && !errors.Is(walkErr, fs.SkipAll) {
		return nil, false, walkErr
	}

	sort.Slice(captures, func(i, j int) bool {
		return captures[i].DownloadedAt.After(captures[j].DownloadedAt)
	})
	// Truncate after sorting: a limit must mean "the newest N", not "the first N
	// the walk happened to reach".
	if limit > 0 && len(captures) > limit {
		captures = captures[:limit]
		truncated = true
	}
	return captures, truncated, nil
}

// mapCapture converts a manifest into the browse shape.
func mapCapture(capture *manifest.CaptureManifest, dir string) VaultCapture {
	out := VaultCapture{
		OutputDir:    dir,
		SourceURL:    capture.SourceURL,
		Site:         capture.Site,
		Tool:         capture.Tool,
		DownloadedAt: capture.DownloadedAt,
		Items:        len(capture.Items),
	}
	for _, item := range capture.Items {
		out.Bytes += item.ByteSize
		if item.Title != "" && len(out.Titles) < 5 {
			out.Titles = append(out.Titles, item.Title)
		}
	}
	return out
}

// readDirIfPresent lists a directory, treating a missing one as empty.
func readDirIfPresent(dir string) ([]fs.DirEntry, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	return entries, nil
}

// vaultRoot validates the vault directory.
func vaultRoot(root string) (string, error) {
	base := strings.TrimSpace(root)
	if base == "" || !filepath.IsAbs(base) {
		return "", fmt.Errorf("%w: %q is not an absolute path", ErrVaultRoot, root)
	}
	info, err := os.Stat(base)
	if err != nil {
		return "", fmt.Errorf("%w: %s", ErrVaultRoot, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%w: %q is not a directory", ErrVaultRoot, base)
	}
	return filepath.Clean(base), nil
}
