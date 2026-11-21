package archive

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sk3y04/provenance-engine/internal/blobstore"
	"github.com/sk3y04/provenance-engine/internal/manifest"
)

// TestIngestRefusesAManifestThatNamesAnotherTree proves a manifest cannot point
// the archive at a directory other than the one it was found in: a downloaded
// folder can carry a hand-edited manifest, and the archive reads local bytes.
func TestIngestRefusesAManifestThatNamesAnotherTree(t *testing.T) {
	capture := t.TempDir()
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, "secret.txt"), []byte("not yours"), 0o600); err != nil {
		t.Fatalf("fixture: %v", err)
	}

	cm := &manifest.CaptureManifest{
		Format:    manifest.CaptureFormatVersion,
		SourceURL: "https://example.com/x",
		OutputDir: other, // a claim that disagrees with the location
		Items: []manifest.CaptureItem{{
			ExternalID:     "x",
			URL:            "https://example.com/x",
			DownloadedPath: "secret.txt",
			Sha256:         strings.Repeat("a", 64),
			ByteSize:       9,
		}},
	}

	vault := t.TempDir()
	_, err := IngestCaptureManifest(blobstore.New(vault), IngestOptions{
		VaultRoot:   vault,
		CaptureDir:  capture,
		Tool:        "test",
		ToolVersion: "0",
	}, cm)
	if err == nil {
		t.Fatal("want a refusal, got a successful ingest")
	}
	if !strings.Contains(err.Error(), "does not match its location") {
		t.Fatalf("err = %v, want a location-mismatch refusal", err)
	}
	// Nothing was copied into the vault.
	entries, _ := os.ReadDir(filepath.Join(vault, "blobs", "sha256"))
	if len(entries) != 0 {
		t.Fatalf("vault gained %d entries from a refused manifest", len(entries))
	}
}

// TestIngestRecordsTheSizeOnDisk proves the manifest's size field is not trusted:
// the artifact size comes from the bytes that were actually hashed.
func TestIngestRecordsTheSizeOnDisk(t *testing.T) {
	capture := t.TempDir()
	body := []byte("twelve bytes")
	if err := os.WriteFile(filepath.Join(capture, "track.mp3"), body, 0o600); err != nil {
		t.Fatalf("fixture: %v", err)
	}
	sha, err := manifest.FileSha256(filepath.Join(capture, "track.mp3"))
	if err != nil {
		t.Fatalf("hash: %v", err)
	}

	cm := &manifest.CaptureManifest{
		Format:    manifest.CaptureFormatVersion,
		SourceURL: "https://example.com/x",
		OutputDir: capture,
		Items: []manifest.CaptureItem{{
			ExternalID:     "x",
			URL:            "https://example.com/x",
			DownloadedPath: "track.mp3",
			Sha256:         sha,
			ByteSize:       999999, // a lie
		}},
	}
	rev, err := IngestCaptureManifest(blobstore.New(t.TempDir()), IngestOptions{
		VaultRoot:   t.TempDir(),
		CaptureDir:  capture,
		Tool:        "test",
		ToolVersion: "0",
	}, cm)
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if len(rev.Artifacts) != 1 {
		t.Fatalf("artifacts = %d", len(rev.Artifacts))
	}
	if got, want := rev.Artifacts[0].Size, int64(len(body)); got != want {
		t.Fatalf("artifact size = %d, want the on-disk %d", got, want)
	}
}

// TestResolveItemPathKeepsDotDotNames proves the escape check is per component: a
// file whose name merely starts with ".." is still inside the capture.
func TestResolveItemPathKeepsDotDotNames(t *testing.T) {
	dir := t.TempDir()
	if _, err := resolveItemPath(dir, "..notes/track.mp3"); err != nil {
		t.Fatalf("legitimate name refused: %v", err)
	}
	for _, bad := range []string{"../escape.txt", "a/../../escape.txt", "/etc/passwd"} {
		if _, err := resolveItemPath(dir, bad); err == nil {
			t.Errorf("%q: want a refusal", bad)
		}
	}
}

// TestBlobstoreRefusesNonDigests proves the store cannot be walked out of with a
// crafted hash: Get, Exists and Remove all refuse one.
func TestBlobstoreRefusesNonDigests(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(root, "outside.txt")
	if err := os.WriteFile(outside, []byte("x"), 0o600); err != nil {
		t.Fatalf("fixture: %v", err)
	}
	bs := blobstore.New(root)

	bad := []string{"../../outside.txt", "xx", "", strings.Repeat("g", 64), ".."}
	for _, hash := range bad {
		if _, err := bs.Get(hash); !errors.Is(err, blobstore.ErrInvalidHash) {
			t.Errorf("Get(%q): err = %v, want ErrInvalidHash", hash, err)
		}
		if bs.Exists(hash) {
			t.Errorf("Exists(%q) = true", hash)
		}
	}
	// Case is normalized, not refused: a digest from JSON may be upper-case, and
	// lowercasing it cannot leave the tree.
	upper := strings.ToUpper(strings.Repeat("ab", 32))
	if _, err := bs.Get(upper); err != nil && errors.Is(err, blobstore.ErrInvalidHash) {
		t.Fatalf("upper-case digest refused: %v", err)
	}

	// Remove must not delete the sibling file it would have escaped to.
	_ = bs.Remove("../outside.txt")
	if _, err := os.Stat(outside); err != nil {
		t.Fatalf("outside file was deleted: %v", err)
	}
}

// TestResolveCaptureDirAcceptsRelativeForm proves the location check compares
// trees, not spellings: "./downloads" and "/abs/path/downloads" are the same
// capture, and refusing that would break the ordinary CLI invocation.
func TestResolveCaptureDirAcceptsRelativeForm(t *testing.T) {
	parent := t.TempDir()
	capture := filepath.Join(parent, "downloads")
	if err := os.MkdirAll(capture, 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	t.Chdir(parent)

	got, err := resolveCaptureDir(IngestOptions{CaptureDir: "./downloads"}, &manifest.CaptureManifest{OutputDir: capture})
	if err != nil {
		t.Fatalf("relative form refused: %v", err)
	}
	if got != capture {
		t.Fatalf("dir = %q, want %q", got, capture)
	}

	// A genuinely different tree is still refused.
	if _, err := resolveCaptureDir(IngestOptions{CaptureDir: "./downloads"}, &manifest.CaptureManifest{OutputDir: parent}); err == nil {
		t.Fatal("a different tree was accepted")
	}
}

// TestWriteRevisionIsAtomic proves a revision appears complete or not at all: the
// files are staged beside it and renamed, so a reader never sees a manifest with
// no artifact list. An id that is already present is left untouched, because a
// revision id is a content hash.
func TestWriteRevisionIsAtomic(t *testing.T) {
	vault := t.TempDir()
	if err := WriteRevision(vault, &Revision{ID: "not-a-digest"}); err == nil {
		t.Fatal("invalid revision id: want a refusal")
	}
	if entries, _ := os.ReadDir(filepath.Join(vault, "revisions")); len(entries) != 0 {
		t.Fatalf("a refused revision created %d entries", len(entries))
	}

	rev := &Revision{
		ID:         strings.Repeat("ab", 32),
		CapturedAt: time.Now().UTC(),
		Artifacts:  []Artifact{{Sha256: strings.Repeat("cd", 32), Path: "a.bin", Size: 1}},
	}
	if err := WriteRevision(vault, rev); err != nil {
		t.Fatalf("write: %v", err)
	}
	dir := filepath.Join(vault, "revisions", rev.ID)
	for _, name := range []string{"manifest.json", "entities.jsonl", "artifacts.jsonl", "documents.jsonl", "relations.jsonl"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("%s missing: %v", name, err)
		}
	}
	// No staging directories survive a successful write.
	entries, err := os.ReadDir(filepath.Join(vault, "revisions"))
	if err != nil {
		t.Fatalf("read revisions: %v", err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".tmp-") {
			t.Fatalf("staging directory left behind: %s", entry.Name())
		}
	}
	// Writing the same content again is a no-op, not an error.
	if err := WriteRevision(vault, rev); err != nil {
		t.Fatalf("rewrite: %v", err)
	}
}

// TestIngestFromOutputReturnsEveryRevision proves one output directory holding
// several runs yields several revision ids: returning only the last one hid the
// rest from any caller that wanted to cite or verify them.
func TestIngestFromOutputReturnsEveryRevision(t *testing.T) {
	output := t.TempDir()
	runs := filepath.Join(output, ".provenance", "runs")
	if err := os.MkdirAll(runs, 0o750); err != nil {
		t.Fatalf("mkdir runs: %v", err)
	}

	for i, name := range []string{"first.bin", "second.bin"} {
		body := []byte("content " + name)
		if err := os.WriteFile(filepath.Join(output, name), body, 0o600); err != nil {
			t.Fatalf("write capture: %v", err)
		}
		sha, err := manifest.FileSha256(filepath.Join(output, name))
		if err != nil {
			t.Fatalf("hash: %v", err)
		}
		cm := &manifest.CaptureManifest{
			Format:    manifest.CaptureFormatVersion,
			SourceURL: "https://example.com/" + name,
			OutputDir: output,
			Items: []manifest.CaptureItem{{
				ExternalID:     name,
				URL:            "https://example.com/" + name,
				DownloadedPath: name,
				Sha256:         sha,
				ByteSize:       int64(len(body)),
			}},
		}
		raw, err := json.Marshal(cm)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		if err := os.WriteFile(filepath.Join(runs, "2026-03-0"+string(rune('1'+i))+"T000000Z.json"), raw, 0o600); err != nil {
			t.Fatalf("write manifest: %v", err)
		}
	}

	vault := t.TempDir()
	ids, entities, err := IngestFromOutput(context.Background(), output, IngestOptions{
		VaultRoot: vault,
		Tool:      "test",
	})
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if entities != 2 {
		t.Fatalf("entities = %d, want 2", entities)
	}
	if len(ids) != 2 {
		t.Fatalf("ids = %v, want one per run", ids)
	}
	for _, id := range ids {
		if _, err := ReadRevision(vault, id); err != nil {
			t.Fatalf("revision %s not readable: %v", id, err)
		}
	}
}
