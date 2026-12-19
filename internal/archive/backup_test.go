package archive

// The vault backup: content fidelity, the manifest a restore reads, the
// self-containment guard and atomic publication.

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func backupFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	write := func(rel, content string) {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("collections.json", `[{"name":"docs"}]`)
	write("revisions/rev-1/manifest.json", `{"id":"rev-1"}`)
	write("blobs/aa/bbabcdef", repeatString("x", 300))
	write("blobs/cc/cafedead", "other")
	if err := os.Symlink(filepath.Join(root, "collections.json"), filepath.Join(root, "alias.json")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	return root
}

func repeatString(s string, n int) string {
	var out bytes.Buffer
	for i := 0; i < n; i++ {
		out.WriteString(s)
	}
	return out.String()
}

func TestBackupVaultRoundTrip(t *testing.T) {
	root := backupFixture(t)
	dest := filepath.Join(t.TempDir(), "vault-backup.tar.gz")

	stats, err := BackupVault(context.Background(), root, dest)
	if err != nil {
		t.Fatalf("BackupVault: %v", err)
	}
	if stats.Files != 4 {
		t.Errorf("files = %d, want 4", stats.Files)
	}
	if stats.Bytes == 0 {
		t.Error("bytes = 0, want payload accounted")
	}
	if _, serr := os.Stat(dest); serr != nil {
		t.Fatalf("destination missing: %v", serr)
	}
	if _, serr := os.Stat(dest + ".tmp"); serr == nil {
		t.Error("the temporary file survived publication")
	}

	manifest, err := ReadBackupManifest(dest)
	if err != nil {
		t.Fatalf("ReadBackupManifest: %v", err)
	}
	if manifest.Format != BackupFormatVersion || manifest.Files != stats.Files || manifest.Bytes != stats.Bytes {
		t.Fatalf("manifest = %+v, want stats %+v", manifest, stats)
	}
	if manifest.SourceName != filepath.Base(root) {
		t.Errorf("source name = %q", manifest.SourceName)
	}

	// Content fidelity: every regular file must come back byte-identical.
	f, err := os.Open(dest)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)
	seen := map[string]string{}
	var links int
	for {
		hdr, terr := tr.Next()
		if terr == io.EOF {
			break
		}
		if terr != nil {
			t.Fatal(terr)
		}
		if hdr.Typeflag == tar.TypeSymlink {
			links++
			continue
		}
		if hdr.Typeflag != tar.TypeReg || hdr.Name == BackupManifestName {
			continue
		}
		body, rerr := io.ReadAll(tr)
		if rerr != nil {
			t.Fatal(rerr)
		}
		seen[filepath.FromSlash(hdr.Name)] = string(body)
	}
	if links != 1 {
		t.Errorf("symlink entries = %d, want 1", links)
	}
	for rel, want := range map[string]string{
		"collections.json":              `[{"name":"docs"}]`,
		"revisions/rev-1/manifest.json": `{"id":"rev-1"}`,
		"blobs/aa/bbabcdef":             repeatString("x", 300),
		"blobs/cc/cafedead":             "other",
	} {
		if got := seen[rel]; got != want {
			t.Errorf("%s = %q, want %q", rel, got, want)
		}
	}
}

func TestBackupVaultRefusesSelfContainment(t *testing.T) {
	root := backupFixture(t)
	cases := []string{
		filepath.Join(root, "out.tar.gz"),
		filepath.Join(root, "nested", "out.tar.gz"),
		root,
	}
	for _, dest := range cases {
		if _, err := BackupVault(context.Background(), root, dest); err == nil {
			t.Errorf("destination %q inside the source was accepted", dest)
		}
	}
}

func TestBackupVaultErrorsOnMissingSource(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope")
	if _, err := BackupVault(context.Background(), missing, filepath.Join(t.TempDir(), "out.tar.gz")); err == nil {
		t.Fatal("a missing source vault must fail")
	}
}

func TestBackupVaultCancellationStopsTheWalk(t *testing.T) {
	root := backupFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := BackupVault(ctx, root, filepath.Join(t.TempDir(), "out.tar.gz")); err == nil {
		t.Fatal("a cancelled context must stop the backup")
	}
}
