package extractor

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/sk3y04/provenance-engine/internal/resolve"
)

const fakeYtdlpSource = `package main

import (
	"os"
	"strings"
)

func main() {
	var b strings.Builder
	for _, a := range os.Args[1:] {
		b.WriteString(a)
		b.WriteByte('\n')
	}
	if p := os.Getenv("FAKE_YTDLP_ARGV"); p != "" {
		_ = os.WriteFile(p, []byte(b.String()), 0o600)
	}
	data, _ := os.ReadFile(os.Getenv("FAKE_YTDLP_FIXTURE"))
	_, _ = os.Stdout.Write(data)
}
`

func writeFakeYtdlpWindows(t *testing.T, binDir string) {
	t.Helper()
	src := filepath.Join(t.TempDir(), "main.go")
	if err := os.WriteFile(src, []byte(fakeYtdlpSource), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(binDir, "yt-dlp.exe")
	cmd := exec.Command("go", "build", "-o", out, src)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build fake yt-dlp: %v\n%s", err, b)
	}
}

// TestScanYtdlpResolvedUsesFlatPlaylist pins the resolve-preview contract:
// the yt-dlp scan runs with --flat-playlist (a large playlist such as a radio
// mix took minutes under full extraction), flat entries still map to items
// with title/author/url, and more than one item marks the source as a
// playlist (a flat scan never emits the playlist object the old
// first-entry extractor check keyed on).
func TestScanYtdlpResolvedUsesFlatPlaylist(t *testing.T) {
	dir := t.TempDir()
	binDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		writeFakeYtdlpWindows(t, binDir)
	} else {
		script := filepath.Join(binDir, "yt-dlp")
		scriptBody := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$FAKE_YTDLP_ARGV\"\ncat \"$FAKE_YTDLP_FIXTURE\"\n"
		if err := os.WriteFile(script, []byte(scriptBody), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	fixture := filepath.Join(dir, "flat.json")
	fixtureBody := `{"_type":"url","ie_key":"Youtube","id":"aaa","url":"https://www.youtube.com/watch?v=aaa","title":"Alpha","duration":10,"uploader":"Author A","extractor":"youtube"}
{"_type":"url","ie_key":"Youtube","id":"bbb","url":"https://www.youtube.com/watch?v=bbb","title":"Beta","duration":20,"uploader":"Author B","extractor":"youtube"}
`
	if err := os.WriteFile(fixture, []byte(fixtureBody), 0o644); err != nil {
		t.Fatal(err)
	}
	argvFile := filepath.Join(dir, "argv.txt")

	// Pin PATH to the fake binary (first, so it wins even on hosts that have
	// a real yt-dlp) while keeping the rest of PATH for the script's own
	// external commands, and HOME to an empty cache so go-ytdlp's resolution
	// falls through to PATH instead of the host cache or a download.
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	isolateCache(t)
	t.Setenv("FAKE_YTDLP_ARGV", argvFile)
	t.Setenv("FAKE_YTDLP_FIXTURE", fixture)

	d := NewDeps()
	if !d.ToolAvailable("yt-dlp") {
		t.Fatal("precondition: fake yt-dlp should resolve from PATH")
	}
	src, err := ScanYtdlpResolved(context.Background(), d, "https://www.youtube.com/watch?v=aaa&list=RLaaa", YtdlpOptions{})
	if err != nil {
		t.Fatalf("ScanYtdlpResolved: %v", err)
	}
	argv, aerr := os.ReadFile(argvFile)
	if aerr != nil {
		t.Fatalf("read argv: %v", aerr)
	}
	if len(src.Items) != 2 {
		t.Fatalf("items = %d, want 2", len(src.Items))
	}
	if src.Kind != resolve.KindPlaylist {
		t.Errorf("Kind = %q, want playlist", src.Kind)
	}
	if src.Items[0].Title != "Alpha" || src.Items[0].Author != "Author A" {
		t.Errorf("item 0 = %+v, want Alpha/Author A", src.Items[0])
	}
	if src.Items[0].URL != "https://www.youtube.com/watch?v=aaa" {
		t.Errorf("item 0 URL = %q, want the flat entry url", src.Items[0].URL)
	}
	if !strings.Contains(string(argv), "--flat-playlist") {
		t.Errorf("yt-dlp argv missing --flat-playlist:\n%s", argv)
	}
}
