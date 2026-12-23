package archive

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sk3y04/provenance-engine/internal/blobstore"
	"github.com/sk3y04/provenance-engine/internal/manifest"
	"github.com/sk3y04/provenance-engine/internal/version"
)

func writeCaptureFixture(t *testing.T, files map[string]string) (*manifest.CaptureManifest, string) {
	t.Helper()
	outDir := t.TempDir()
	var items []manifest.CaptureItem
	for rel, content := range files {
		p := filepath.Join(outDir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256([]byte(content))
		items = append(items, manifest.CaptureItem{
			ExternalID:     rel,
			URL:            "https://example.test/" + rel,
			DownloadedPath: rel,
			ByteSize:       int64(len(content)),
			Sha256:         hex.EncodeToString(sum[:]),
			CapturedAt:     time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
			Kind:           "image",
			Extractor:      "fixture",
		})
	}
	return &manifest.CaptureManifest{
		Format:    manifest.CaptureFormatVersion,
		SourceURL: "https://example.test/collection",
		OutputDir: outDir,
		Tool:      "provenance",
		Items:     items,
	}, outDir
}

func ingestOpts(t *testing.T) IngestOptions {
	t.Helper()
	return IngestOptions{
		VaultRoot:      t.TempDir(),
		CollectionName: "test",
		Source:         Source{Kind: SourceCollection, Reference: "test"},
		Tool:           "provenance",
	}
}

// Callers such as the CLI and TUI leave ToolVersion empty.
func TestIngestStampsToolVersion(t *testing.T) {
	cm, _ := writeCaptureFixture(t, map[string]string{"a.jpg": "x"})

	opts := ingestOpts(t)
	rev, err := IngestCaptureManifest(blobstore.New(opts.VaultRoot), opts, cm)
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if rev.ToolVersion != version.Version {
		t.Errorf("ToolVersion = %q, want default %q", rev.ToolVersion, version.Version)
	}

	opts2 := ingestOpts(t)
	opts2.ToolVersion = "custom-1.2"
	rev2, err := IngestCaptureManifest(blobstore.New(opts2.VaultRoot), opts2, cm)
	if err != nil {
		t.Fatalf("ingest explicit: %v", err)
	}
	if rev2.ToolVersion != "custom-1.2" {
		t.Errorf("ToolVersion = %q, want explicit custom-1.2", rev2.ToolVersion)
	}
}

// A manifest must not make the vault read files the capture did not own.
func TestIngestRejectsPathTraversal(t *testing.T) {
	outDir := t.TempDir()
	evil := filepath.Join(t.TempDir(), "evil.bin")
	if err := os.WriteFile(evil, []byte("outside"), 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("outside"))

	cm := &manifest.CaptureManifest{
		Format:    manifest.CaptureFormatVersion,
		OutputDir: outDir,
		Items: []manifest.CaptureItem{{
			ExternalID:     "evil",
			URL:            "https://example.test/evil",
			DownloadedPath: "../evil.bin",
			Sha256:         hex.EncodeToString(sum[:]),
		}},
	}
	if _, err := IngestCaptureManifest(blobstore.New(t.TempDir()), ingestOpts(t), cm); err == nil {
		t.Fatal("expected error for path escaping the output dir")
	}

	cm.Items[0].DownloadedPath = "/etc/passwd"
	if _, err := IngestCaptureManifest(blobstore.New(t.TempDir()), ingestOpts(t), cm); err == nil {
		t.Fatal("expected error for absolute path")
	}
}

// A tampered manifest must abort the ingest rather than store wrong content.
func TestIngestRejectsHashMismatch(t *testing.T) {
	cm, _ := writeCaptureFixture(t, map[string]string{"a.bin": "v1"})
	cm.Items[0].Sha256 = strings.Repeat("0", 64)

	opts := ingestOpts(t)
	if _, err := IngestCaptureManifest(blobstore.New(opts.VaultRoot), opts, cm); err == nil {
		t.Fatal("expected hash mismatch error")
	}
}

func TestIngestSkipsMissingFilesAndDedupesBlobs(t *testing.T) {
	cm, outDir := writeCaptureFixture(t, map[string]string{
		"a.bin": "same content",
		"b.bin": "same content",
	})
	ghostSum := sha256.Sum256([]byte("ghost"))
	cm.Items = append(cm.Items, manifest.CaptureItem{
		ExternalID:     "ghost.bin",
		URL:            "https://example.test/ghost.bin",
		DownloadedPath: "ghost.bin",
		Sha256:         hex.EncodeToString(ghostSum[:]),
	})

	opts := ingestOpts(t)
	bs := blobstore.New(opts.VaultRoot)
	rev, err := IngestCaptureManifest(bs, opts, cm)
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if len(rev.Entities) != 2 {
		t.Fatalf("entities = %d, want 2 (missing file skipped): %+v", len(rev.Entities), rev.Entities)
	}
	if len(rev.Artifacts) != 1 {
		t.Fatalf("artifacts = %d, want 1 (deduped blob): %+v", len(rev.Artifacts), rev.Artifacts)
	}
	if !bs.Exists(rev.Artifacts[0].Sha256) {
		t.Fatal("blob missing from store")
	}
	for _, e := range rev.Entities {
		if e.ExternalID == "ghost.bin" {
			t.Fatal("ghost entity must not be ingested")
		}
	}
	_ = outDir
}

// Revisions are content-addressed so retries and resumes are idempotent.
func TestIngestSameContentProducesSameRevisionID(t *testing.T) {
	cm1, _ := writeCaptureFixture(t, map[string]string{"a.bin": "hello"})
	cm2, _ := writeCaptureFixture(t, map[string]string{"a.bin": "hello"})

	rev1, err := IngestCaptureManifest(blobstore.New(t.TempDir()), ingestOpts(t), cm1)
	if err != nil {
		t.Fatalf("ingest 1: %v", err)
	}
	rev2, err := IngestCaptureManifest(blobstore.New(t.TempDir()), ingestOpts(t), cm2)
	if err != nil {
		t.Fatalf("ingest 2: %v", err)
	}
	if rev1.ID != rev2.ID {
		t.Fatalf("revision ids differ for identical content: %s vs %s", rev1.ID, rev2.ID)
	}
}

func TestWriteReadRevisionRoundTrip(t *testing.T) {
	cm, _ := writeCaptureFixture(t, map[string]string{"a.bin": "hello"})
	cm.Items[0].Text = &manifest.TextCapture{Body: "body text", Format: "markdown"}

	opts := ingestOpts(t)
	rev, err := IngestCaptureManifest(blobstore.New(opts.VaultRoot), opts, cm)
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if err := WriteRevision(opts.VaultRoot, rev); err != nil {
		t.Fatalf("write: %v", err)
	}
	got, err := ReadRevision(opts.VaultRoot, rev.ID)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if got.ID != rev.ID || len(got.Entities) != 1 || len(got.Artifacts) != 1 {
		t.Fatalf("round trip mismatch: %+v", got)
	}
	if got.Entities[0].Text == nil || got.Entities[0].Text.Content != "body text" {
		t.Fatalf("text lost in round trip: %+v", got.Entities[0].Text)
	}
}

// Revision ids supplied by a user (for example `vault revision diff <id> <id>`)
// must not escape the vault's revisions directory.
func TestRevisionIDValidationRejectsTraversal(t *testing.T) {
	vault := t.TempDir()
	for _, id := range []string{
		"",
		"abc",
		"../../etc",
		"../../../tmp/evil",
		"/etc/passwd",
		"ABCDEF0123456789abcdef0123456789abcdef0123456789abcdef0123456789",
		strings.Repeat("g", 64),
	} {
		if _, err := ReadRevision(vault, id); err == nil {
			t.Errorf("ReadRevision(%q) accepted an invalid id", id)
		}
	}
}
