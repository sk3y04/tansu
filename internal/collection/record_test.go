package collection

// The shared capture recorder: `archive url` depends on RecordCaptures writing
// a sourced run manifest for a download that app.Download itself does not
// record, so ingestRuns has something durable to ingest.

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"github.com/sk3y04/provenance-engine/internal/config"
	"github.com/sk3y04/provenance-engine/internal/manifest"
)

func TestRecordCapturesWritesRunManifest(t *testing.T) {
	outputDir := t.TempDir()
	content := []byte("hello capture")
	if err := os.WriteFile(filepath.Join(outputDir, "vid.mp4"), content, 0o644); err != nil {
		t.Fatal(err)
	}
	item := manifest.Item{
		URL:         "https://example.com/v",
		ID:          "abc",
		Source:      "generic",
		Kind:        "video",
		Title:       "T",
		Extension:   "mp4",
		Destination: "vid.mp4",
	}
	urlToItem := map[string]manifest.Item{item.URL: item}

	runPath, committed, err := RecordCaptures(outputDir, "https://example.com/page", "generic", config.Config{OutputDir: outputDir}, "sess-1", urlToItem)
	if err != nil {
		t.Fatalf("RecordCaptures: %v", err)
	}
	if len(committed) != 1 || committed[0] != "generic:abc" {
		t.Fatalf("committed = %v, want [generic:abc]", committed)
	}
	if filepath.Base(runPath) == "" || !filepath.IsAbs(runPath) {
		t.Fatalf("runPath = %q, want an absolute path under the output dir", runPath)
	}
	rel, relErr := filepath.Rel(outputDir, runPath)
	if relErr != nil || rel != filepath.Join(".provenance", "runs", filepath.Base(runPath)) {
		t.Fatalf("runPath %q is not under .provenance/runs: %v", runPath, relErr)
	}

	cm, err := manifest.ReadCaptureManifest(runPath)
	if err != nil {
		t.Fatalf("read run manifest: %v", err)
	}
	if cm.SourceURL != "https://example.com/page" || cm.Site != "generic" {
		t.Fatalf("manifest source = %q, site = %q", cm.SourceURL, cm.Site)
	}
	if len(cm.Items) != 1 {
		t.Fatalf("manifest items = %d, want 1", len(cm.Items))
	}
	ci := cm.Items[0]
	if ci.ExternalID != "generic:abc" || ci.DownloadedPath != "vid.mp4" || ci.SessionName != "sess-1" {
		t.Fatalf("capture item = %+v", ci)
	}
	wantHash := sha256.Sum256(content)
	if ci.Sha256 != hex.EncodeToString(wantHash[:]) || ci.ByteSize != int64(len(content)) {
		t.Fatalf("capture item hash/size = %s/%d, want %x/%d", ci.Sha256, ci.ByteSize, wantHash, len(content))
	}
	if ci.Status != "ok" {
		t.Fatalf("capture item status = %q, want ok", ci.Status)
	}

	// The per-item record must exist beside the run manifest.
	itemPath := manifest.ItemPath(outputDir, ci.ExternalID)
	if _, err := os.Stat(itemPath); err != nil {
		t.Fatalf("per-item capture missing: %v", err)
	}

	// An artifact that never landed on disk fails the whole record rather than
	// publishing a manifest that ingest would trip over.
	missing := manifest.Item{URL: "https://example.com/gone", ID: "zz", Source: "generic", Destination: "gone.mp4"}
	if _, _, err := RecordCaptures(outputDir, "https://example.com/page", "generic", config.Config{}, "sess-2", map[string]manifest.Item{missing.URL: missing}); err == nil {
		t.Fatal("recording a missing artifact succeeded, want an error")
	}
}
