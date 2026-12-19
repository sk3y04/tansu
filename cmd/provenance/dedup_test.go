package main

// dedup unit tests: grouping, waste accounting and the delete-keeps-first rule.

import (
	"os"
	"path/filepath"
	"testing"
)

func writeDedupFixture(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for rel, content := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestScanDuplicateGroups(t *testing.T) {
	root := writeDedupFixture(t, map[string]string{
		"original/a.bin":        "same-bytes",
		"copy-of/a.bin":         "same-bytes",
		"copy-of/other.bin":     "same-bytes",
		"unique/b.bin":          "different",
		".provenance/meta.json": `{"ignored":true}`,
	})
	groups, wasted, err := scanDuplicateGroups(root)
	if err != nil {
		t.Fatalf("scanDuplicateGroups: %v", err)
	}
	if len(groups) != 1 {
		t.Fatalf("groups = %d, want 1 (%+v)", len(groups), groups)
	}
	g := groups[0]
	if g.Size != int64(len("same-bytes")) {
		t.Errorf("size = %d", g.Size)
	}
	if wasted != 2*int64(len("same-bytes")) {
		t.Errorf("wasted = %d, want two duplicates' worth", wasted)
	}
	want := []string{"copy-of/a.bin", "copy-of/other.bin", "original/a.bin"}
	if len(g.Paths) != len(want) {
		t.Fatalf("paths = %v, want %v", g.Paths, want)
	}
	for i := range want {
		if g.Paths[i] != want[i] {
			t.Fatalf("paths = %v, want %v sorted", g.Paths, want)
		}
	}
}

func TestScanDuplicateGroupsSkipsProvenance(t *testing.T) {
	root := writeDedupFixture(t, map[string]string{
		".provenance/a.json": "same",
		".provenance/b.json": "same",
		"only/c.bin":         "unique",
	})
	groups, _, err := scanDuplicateGroups(root)
	if err != nil {
		t.Fatalf("scanDuplicateGroups: %v", err)
	}
	if len(groups) != 0 {
		t.Fatalf("groups = %+v, want none: .provenance must be skipped", groups)
	}
}

func TestDeleteDuplicateGroupsKeepsFirst(t *testing.T) {
	root := writeDedupFixture(t, map[string]string{
		"b-second.bin": "same",
		"a-first.bin":  "same",
		"c-third.bin":  "same",
	})
	groups, wasted, err := scanDuplicateGroups(root)
	if err != nil {
		t.Fatal(err)
	}
	removed, freed, err := deleteDuplicateGroups(root, groups)
	if err != nil {
		t.Fatalf("deleteDuplicateGroups: %v", err)
	}
	if removed != 2 || freed != 2*int64(len("same")) {
		t.Fatalf("removed=%d freed=%d, want 2 and 2 copies", removed, freed)
	}
	if wasted == 0 {
		t.Fatal("wasted accounting must be non-zero")
	}
	// The lexicographically first path survives.
	if _, err := os.Stat(filepath.Join(root, "a-first.bin")); err != nil {
		t.Fatalf("kept file missing: %v", err)
	}
	for _, gone := range []string{"b-second.bin", "c-third.bin"} {
		if _, err := os.Stat(filepath.Join(root, gone)); !os.IsNotExist(err) {
			t.Fatalf("%s survived, want deleted", gone)
		}
	}
}

func TestScanDuplicateGroupsMissingRoot(t *testing.T) {
	if _, _, err := scanDuplicateGroups(filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Fatal("a missing root must fail")
	}
}
