package catalog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeBlob creates a blob file under the content-addressed layout.
func writeBlob(t *testing.T, vaultRoot, sha string) string {
	t.Helper()
	path := filepath.Join(vaultRoot, "blobs", "sha256", sha[:2], sha)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatalf("mkdir blob: %v", err)
	}
	if err := os.WriteFile(path, []byte("blob"), 0o600); err != nil {
		t.Fatalf("write blob: %v", err)
	}
	return path
}

func writeRevisionManifest(t *testing.T, vaultRoot, id, body string) {
	t.Helper()
	dir := filepath.Join(vaultRoot, "revisions", id)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatalf("mkdir revision: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(body), 0o600); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
}

// TestGarbageCollectKeepsBlobsReferencedInUpperCase proves the reference scan is
// case-insensitive: blob names on disk are lower-case, and a manifest carrying
// upper-case hex must not make its blob look orphaned.
func TestGarbageCollectKeepsBlobsReferencedInUpperCase(t *testing.T) {
	vault := t.TempDir()
	sha := strings.Repeat("ab", 32)
	blob := writeBlob(t, vault, sha)
	writeRevisionManifest(t, vault, strings.Repeat("1", 64),
		`{"artifacts":[{"sha256":"`+strings.ToUpper(sha)+`"}]}`)

	orphans, err := GarbageCollect(vault, false)
	if err != nil {
		t.Fatalf("gc: %v", err)
	}
	if len(orphans) != 0 {
		t.Fatalf("orphans = %v, want none", orphans)
	}
	if _, err := os.Stat(blob); err != nil {
		t.Fatalf("referenced blob was deleted: %v", err)
	}
}

// TestGarbageCollectRefusesAnUnreadableRevision proves the collector fails closed:
// a revision it cannot read aborts the run instead of orphaning its blobs.
func TestGarbageCollectRefusesAnUnreadableRevision(t *testing.T) {
	vault := t.TempDir()
	sha := strings.Repeat("cd", 32)
	blob := writeBlob(t, vault, sha)
	if err := os.MkdirAll(filepath.Join(vault, "revisions", strings.Repeat("2", 64)), 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	if _, err := GarbageCollect(vault, false); err == nil {
		t.Fatal("want a refusal for a revision without a manifest")
	}
	if _, err := os.Stat(blob); err != nil {
		t.Fatalf("blob was deleted despite the refusal: %v", err)
	}
}

// TestGarbageCollectRemovesARealOrphan keeps the basic contract covered: an
// unreferenced blob is collected.
func TestGarbageCollectRemovesARealOrphan(t *testing.T) {
	vault := t.TempDir()
	sha := strings.Repeat("ef", 32)
	blob := writeBlob(t, vault, sha)

	orphans, err := GarbageCollect(vault, false)
	if err != nil {
		t.Fatalf("gc: %v", err)
	}
	if len(orphans) != 1 || orphans[0] != sha {
		t.Fatalf("orphans = %v, want [%s]", orphans, sha)
	}
	if _, err := os.Stat(blob); !os.IsNotExist(err) {
		t.Fatalf("orphan blob still present: %v", err)
	}
}

// TestExtractSHA256sReadsTheFinalPosition proves the scanner does not miss a
// digest that ends the file, which the old bound did.
func TestExtractSHA256sReadsTheFinalPosition(t *testing.T) {
	sha := strings.Repeat("ab", 32)
	if got := extractSHA256s([]byte(sha)); len(got) != 1 || got[0] != sha {
		t.Fatalf("scan = %v, want the trailing digest", got)
	}
}
