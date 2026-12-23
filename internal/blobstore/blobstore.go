// Package blobstore provides SHA-256 content-addressed filesystem storage.
// Files are stored under <root>/blobs/sha256/<first-two-hex>/<full-hex>
// and are deduplicated: identical content (same hash) is stored only once.
package blobstore

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/sk3y04/provenance-engine/internal/atomicfile"
)

// ErrExists reports that a blob with the same content hash is already stored.
var ErrExists = errors.New("blob already exists")

// ErrInvalidHash refuses a reference that is not a lowercase sha256 digest.
//
// The hash is used to build a path, so this is a containment check as much as a
// format check: "../../etc/passwd" is not a digest, and joining it into the blob
// tree would escape it.
var ErrInvalidHash = errors.New("blobstore: hash is not a sha256 digest")

// Store is a content-addressed blob directory rooted at Root.
type Store struct {
	Root string
}

// New returns a Store rooted at root.
func New(root string) *Store {
	return &Store{Root: root}
}

func (s *Store) blobPath(hash string) string {
	if len(hash) < 4 {
		return filepath.Join(s.Root, "blobs", "sha256", "xx", hash)
	}
	return filepath.Join(s.Root, "blobs", "sha256", hash[:2], hash)
}

func (s *Store) pathFor(hash string) (string, error) {
	normalized := strings.ToLower(strings.TrimSpace(hash))
	if !isBlobName(normalized) {
		return "", fmt.Errorf("%w: %q", ErrInvalidHash, hash)
	}
	return s.blobPath(normalized), nil
}

// Put stores the contents of srcPath under their SHA-256 hash and returns the
// hash. It returns ErrExists when a blob with the same hash is already stored.
func (s *Store) Put(srcPath string) (string, error) {
	hash, err := fileHash(srcPath)
	if err != nil {
		return "", fmt.Errorf("hash: %w", err)
	}

	dst := s.blobPath(hash)
	if _, err := os.Stat(dst); err == nil {
		return hash, ErrExists
	}

	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return "", fmt.Errorf("mkdir blob: %w", err)
	}

	src, err := os.Open(srcPath)
	if err != nil {
		return "", fmt.Errorf("open src: %w", err)
	}
	defer func() { _ = src.Close() }()

	// A unique temp file per attempt: concurrent Puts of the same content
	// must never share (or delete) each other's in-progress file.
	tmpf, err := os.CreateTemp(filepath.Dir(dst), hash+".tmp-*")
	if err != nil {
		return "", fmt.Errorf("create blob: %w", err)
	}
	tmp := tmpf.Name()

	// Re-hash while copying so a source that changes between the initial
	// hash and the copy can never store content under the wrong address.
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(tmpf, h), src); err != nil {
		_ = tmpf.Close()
		_ = os.Remove(tmp)
		return "", fmt.Errorf("copy blob: %w", err)
	}
	if err := tmpf.Close(); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("close blob: %w", err)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != hash {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("source changed during put: expected hash %s, copied content hashes to %s", hash, got)
	}

	// If a concurrent Put already stored the same hash, the rename replaces
	// it with byte-identical content, which is harmless. If Windows still
	// refuses the replace, the destination was published by the concurrent
	// writer and reports ErrExists.
	if err := atomicfile.Replace(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		if _, statErr := os.Stat(dst); statErr == nil {
			return hash, ErrExists
		}
		return "", fmt.Errorf("rename blob: %w", err)
	}

	return hash, nil
}

// Get opens the blob with the given hash, rejecting anything that is not a
// sha256 digest.
func (s *Store) Get(hash string) (*os.File, error) {
	path, err := s.pathFor(hash)
	if err != nil {
		return nil, err
	}
	return os.Open(path)
}

// Exists reports whether a blob with the given hash is stored.
func (s *Store) Exists(hash string) bool {
	path, err := s.pathFor(hash)
	if err != nil {
		return false
	}
	_, statErr := os.Stat(path)
	return statErr == nil
}

// Remove deletes one blob. A hash that is not a digest is refused before any
// path is built, so a malformed reference can never delete something else.
func (s *Store) Remove(hash string) error {
	path, err := s.pathFor(hash)
	if err != nil {
		return err
	}
	return os.Remove(path)
}

// List returns the hashes of all blobs in the store, excluding temp files and
// malformed entries.
func (s *Store) List() ([]string, error) {
	dir := filepath.Join(s.Root, "blobs", "sha256")
	var hashes []string
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if !entry.IsDir() || len(entry.Name()) != 2 {
			continue
		}
		subPath := filepath.Join(dir, entry.Name())
		subEntries, err := os.ReadDir(subPath)
		if err != nil {
			continue
		}
		for _, sub := range subEntries {
			if sub.IsDir() || !isBlobName(sub.Name()) {
				continue
			}
			hashes = append(hashes, sub.Name())
		}
	}
	return hashes, nil
}

// isBlobName reports whether name is a lowercase sha256 hex digest, so List
// (and the garbage collector built on it) ignores in-progress temp files and
// other stray entries.
func isBlobName(name string) bool {
	if len(name) != 64 {
		return false
	}
	for _, c := range name {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func fileHash(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
