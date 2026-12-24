package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sk3y04/tansu/internal/config"
)

func newFilesService(t *testing.T) (*Service, string) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "downloads")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	return NewService(ServiceConfig{
		SessionConfig: config.Config{OutputDir: root},
		VaultRoot:     filepath.Join(t.TempDir(), "vault"),
	}), root
}

func TestCreateAndResolveDownloadFolder(t *testing.T) {
	s, root := newFilesService(t)

	resolved, err := s.ResolveDownloadFolder("")
	if err != nil || resolved != root {
		t.Fatalf("root resolve = %q, %v; want %q", resolved, err, root)
	}
	resolved, err = s.ResolveDownloadFolder(FileRootDownloads)
	if err != nil || resolved != root {
		t.Fatalf("named root resolve = %q, %v; want %q", resolved, err, root)
	}

	movies, err := s.CreateDownloadFolder("", "movies")
	if err != nil {
		t.Fatalf("create movies: %v", err)
	}
	if !movies.IsDir || movies.Name != "movies" || movies.ID == "" {
		t.Fatalf("movies = %+v", movies)
	}
	if _, err := os.Stat(filepath.Join(root, "movies")); err != nil {
		t.Fatalf("movies not created: %v", err)
	}
	resolved, err = s.ResolveDownloadFolder(movies.ID)
	if err != nil || resolved != filepath.Join(root, "movies") {
		t.Fatalf("resolve movies = %q, %v", resolved, err)
	}

	clips, err := s.CreateDownloadFolder(movies.ID, "clips")
	if err != nil {
		t.Fatalf("create clips: %v", err)
	}
	resolved, err = s.ResolveDownloadFolder(clips.ID)
	if err != nil || resolved != filepath.Join(root, "movies", "clips") {
		t.Fatalf("resolve clips = %q, %v", resolved, err)
	}

	if _, err := s.CreateDownloadFolder("", "movies"); err == nil {
		t.Fatal("duplicate folder accepted")
	} else if appErr, ok := err.(*Error); !ok || appErr.Code != "conflict" {
		t.Fatalf("duplicate error = %#v, want conflict", err)
	}
}

func TestNamedDownloadRoots(t *testing.T) {
	root := filepath.Join(t.TempDir(), "downloads")
	media := filepath.Join(t.TempDir(), "media")
	s := NewService(ServiceConfig{
		SessionConfig: config.Config{OutputDir: root},
		DownloadRoots: map[string]string{"media": media, "bad name": filepath.Join(t.TempDir(), "bad")},
		VaultRoot:     filepath.Join(t.TempDir(), "vault"),
	})
	if info, err := os.Stat(media); err != nil || !info.IsDir() {
		t.Fatalf("named root not created: %v", err)
	}

	roots := s.ListFileRoots().Roots
	if len(roots) != 2 || roots[0].ID != FileRootDownloads || !roots[0].Default || roots[1].ID != "media" || roots[1].Label != "media" {
		t.Fatalf("roots = %+v", roots)
	}

	resolved, err := s.ResolveDownloadFolder("media")
	if err != nil || resolved != media {
		t.Fatalf("resolve named root = %q, %v; want %q", resolved, err, media)
	}
	listing, err := s.ListFilesInRoot("media", "")
	if err != nil || listing.Root != "media" || len(listing.Entries) != 0 {
		t.Fatalf("named root listing = %+v, %v", listing, err)
	}
	clips, err := s.CreateDownloadFolder("media", "clips")
	if err != nil {
		t.Fatalf("create in named root: %v", err)
	}
	if _, err := os.Stat(filepath.Join(media, "clips")); err != nil {
		t.Fatalf("named root folder not created: %v", err)
	}
	resolved, err = s.ResolveDownloadFolder(clips.ID)
	if err != nil || resolved != filepath.Join(media, "clips") {
		t.Fatalf("resolve named folder = %q, %v", resolved, err)
	}
	listing, err = s.ListFilesInRoot("media", clips.ID)
	if err != nil || listing.Root != "media" || listing.Dir != clips.ID || len(listing.Entries) != 0 {
		t.Fatalf("named folder listing = %+v, %v", listing, err)
	}
	listing, err = s.ListFiles(clips.ID)
	if err != nil || listing.Root != "media" {
		t.Fatalf("root inferred from dir id = %+v, %v", listing, err)
	}
	if _, err := s.ListFilesInRoot("media", EncodeFileID(FileRootDownloads, "clips")); err == nil {
		t.Fatal("directory from another root accepted")
	}
	if _, err := s.ListFilesInRoot("missing", ""); err == nil {
		t.Fatal("unknown root listing accepted")
	}
	if _, err := s.ResolveDownloadFolder("missing"); err == nil {
		t.Fatal("unknown root accepted")
	}
}

func TestCreateDownloadFolderValidation(t *testing.T) {
	s, root := newFilesService(t)
	if err := os.WriteFile(filepath.Join(root, "file.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"", " ", ".", "..", ".hidden", "a/b", `a\b`} {
		if _, err := s.CreateDownloadFolder("", name); err == nil {
			t.Errorf("CreateDownloadFolder(%q) succeeded, want validation error", name)
		} else if appErr, ok := err.(*Error); !ok || appErr.Code != "validation" {
			t.Errorf("CreateDownloadFolder(%q) error = %#v, want validation", name, err)
		}
	}
	if _, err := s.CreateDownloadFolder("", "file.txt"); err == nil {
		t.Fatal("creating over a file succeeded")
	}
	if _, err := s.CreateDownloadFolder("not-an-id", "sub"); err == nil {
		t.Fatal("unknown parent accepted")
	}

	listing, err := s.ListFiles("")
	if err != nil {
		t.Fatal(err)
	}
	var fileID string
	for _, entry := range listing.Entries {
		if entry.Name == "file.txt" {
			fileID = entry.ID
		}
	}
	if fileID == "" {
		t.Fatal("file.txt not listed")
	}
	if _, err := s.ResolveDownloadFolder(fileID); err == nil {
		t.Fatal("file id resolved as a download folder")
	}
	if _, err := s.CreateDownloadFolder(fileID, "sub"); err == nil {
		t.Fatal("file id accepted as a parent folder")
	}

	escape := EncodeFileID(FileRootDownloads, "../outside")
	if _, err := s.ResolveDownloadFolder(escape); err == nil {
		t.Fatal("traversal folder id accepted")
	}
	if _, err := s.ResolveDownloadFolder("nope"); err == nil {
		t.Fatal("garbage folder id accepted")
	}
}

func TestIsWithinRootHandlesFilesystemRoot(t *testing.T) {
	sep := string(os.PathSeparator)
	if !isWithinRoot(sep, filepath.Join(sep, "mnt", "media")) {
		t.Fatal("subdirectory under filesystem root was rejected")
	}
	if !isWithinRoot(sep, sep) {
		t.Fatal("filesystem root itself was rejected")
	}
	if isWithinRoot("/data/downloads", "/data/downloads2/file.mp4") {
		t.Fatal("sibling prefix escaped root check")
	}
}

func TestListFileRootsOrdersHostRoots(t *testing.T) {
	base := t.TempDir()
	downloads := filepath.Join(base, "downloads")
	movies := filepath.Join(base, "movies")
	home := filepath.Join(base, "home")
	host := filepath.Join(base, "host")
	s := NewService(ServiceConfig{
		SessionConfig: config.Config{OutputDir: downloads},
		DownloadRoots: map[string]string{
			"movies":     movies,
			FileRootHome: home,
			FileRootHost: host,
		},
		VaultRoot: filepath.Join(base, "vault"),
	})

	roots := s.ListFileRoots().Roots
	wantIDs := []string{FileRootDownloads, "movies", FileRootHome, FileRootHost}
	wantLabels := []string{"Downloads", "movies", "Home", "Host"}
	if len(roots) != len(wantIDs) {
		t.Fatalf("roots = %+v", roots)
	}
	for i := range wantIDs {
		if roots[i].ID != wantIDs[i] || roots[i].Label != wantLabels[i] {
			t.Fatalf("root[%d] = %+v, want %s/%s", i, roots[i], wantIDs[i], wantLabels[i])
		}
	}
}

func TestListFilesFollowsInRootDirSymlinkAndConfinesEscape(t *testing.T) {
	s, root := newFilesService(t)
	realSub := filepath.Join(root, "real")
	if err := os.MkdirAll(realSub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(realSub, "clip.mp4"), []byte("v"), 0o644); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.Symlink(realSub, filepath.Join(root, "linked-in")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "linked-out")); err != nil {
		t.Fatal(err)
	}

	listing, err := s.ListFiles("")
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]FileEntryDTO{}
	for _, e := range listing.Entries {
		byName[e.Name] = e
	}
	if !byName["linked-in"].IsDir {
		t.Fatalf("in-root directory symlink should be browsable: %+v", byName["linked-in"])
	}
	if byName["linked-out"].IsDir {
		t.Fatalf("escaping directory symlink must not be browsable: %+v", byName["linked-out"])
	}
	subListing, err := s.ListFiles(byName["linked-in"].ID)
	if err != nil || len(subListing.Entries) != 1 || subListing.Entries[0].Name != "clip.mp4" {
		t.Fatalf("in-root symlink listing = %+v, %v", subListing, err)
	}
	if _, err := s.ListFiles(byName["linked-out"].ID); err == nil {
		t.Fatal("escaping symlink directory listing accepted")
	}
}
