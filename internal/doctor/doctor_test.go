package doctor

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

var (
	fakeExeMu    sync.Mutex
	fakeExeCache = map[string][]byte{}
	// Captured before any test narrows PATH to a fake-tool directory.
	fakeGoBinary = func() string {
		p, err := exec.LookPath("go")
		if err != nil {
			return "go"
		}
		return p
	}()
)

func windowsFakeExe(t *testing.T, source string) []byte {
	t.Helper()
	fakeExeMu.Lock()
	defer fakeExeMu.Unlock()
	if b, ok := fakeExeCache[source]; ok {
		return b
	}
	dir, err := os.MkdirTemp("", "prov-faketool-")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	src := filepath.Join(dir, "main.go")
	if err := os.WriteFile(src, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "fake.exe")
	if b, err := exec.Command(fakeGoBinary, "build", "-o", out, src).CombinedOutput(); err != nil {
		t.Fatalf("build fake tool: %v\n%s", err, b)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	fakeExeCache[source] = b
	return b
}

func fakeToolProgram(t *testing.T, pathDir, name, shellBody, goSource string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		p := filepath.Join(pathDir, name+".exe")
		if err := os.WriteFile(p, windowsFakeExe(t, goSource), 0o755); err != nil {
			t.Fatal(err)
		}
		return
	}
	p := filepath.Join(pathDir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+shellBody), 0o755); err != nil {
		t.Fatal(err)
	}
}

func fakeTool(t *testing.T, pathDir, name string) {
	t.Helper()
	fakeToolProgram(t, pathDir, name, "exit 0\n", "package main\nfunc main() {}\n")
}

// hermeticHome points HOME and XDG_CACHE_HOME at an empty temp dir so the
// probe cannot resolve tools from the user's real go-ytdlp cache.
func hermeticHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
	t.Setenv("LOCALAPPDATA", home)
	t.Setenv("TANSU_DATABASE_URL", "")
	return home
}

func toolPath(t *testing.T) string {
	t.Helper()
	p := t.TempDir()
	for _, n := range []string{"yt-dlp", "ffmpeg", "ffprobe", "google-chrome"} {
		fakeTool(t, p, n)
	}
	t.Setenv("PATH", p)
	return p
}

func findCheck(rep Report, name string) (Check, bool) {
	for _, c := range rep.Checks {
		if c.Name == name {
			return c, true
		}
	}
	return Check{}, false
}

func TestRunReportsRequiredToolsOK(t *testing.T) {
	hermeticHome(t)
	toolPath(t)

	rep := Run(context.Background(), Options{PingTimeout: 2 * time.Second})
	if !rep.OK {
		t.Fatalf("expected OK with all required tools present, got %#v", rep.Checks)
	}
	for _, name := range []string{"yt-dlp", "ffmpeg", "ffprobe"} {
		c, ok := findCheck(rep, name)
		if !ok {
			t.Fatalf("check %q missing from report", name)
		}
		if c.Status != OK {
			t.Fatalf("check %q: status = %s, want ok", name, c.Status)
		}
		if !c.Required {
			t.Fatalf("check %q must be marked required", name)
		}
	}
	db, ok := findCheck(rep, "database")
	if !ok || db.Status != NotConfigured {
		t.Fatalf("database check = %#v, want not_configured", db)
	}
	ck, ok := findCheck(rep, "cookies")
	if !ok || ck.Status != NotConfigured {
		t.Fatalf("cookies check = %#v, want not_configured", ck)
	}
}

func TestRunFailsWhenRequiredToolMissing(t *testing.T) {
	home := hermeticHome(t)
	p := t.TempDir()
	fakeTool(t, p, "ffmpeg")
	fakeTool(t, p, "ffprobe")
	t.Setenv("PATH", p)

	rep := Run(context.Background(), Options{PingTimeout: 2 * time.Second})
	if rep.OK {
		t.Fatal("expected not OK when yt-dlp is missing")
	}
	c, ok := findCheck(rep, "yt-dlp")
	if !ok || c.Status != Missing {
		t.Fatalf("yt-dlp check = %#v, want missing", c)
	}
	ca, ok := findCheck(rep, "cache")
	if !ok || ca.Status != OK || !strings.Contains(ca.Detail, home) {
		t.Fatalf("cache check = %#v", ca)
	}
}

func TestRunChecksCookiesFile(t *testing.T) {
	hermeticHome(t)
	toolPath(t)

	good := filepath.Join(t.TempDir(), "cookies.txt")
	if err := os.WriteFile(good, []byte("# Netscape HTTP Cookie File\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rep := Run(context.Background(), Options{CookiesFile: good, PingTimeout: time.Second})
	c, _ := findCheck(rep, "cookies")
	if c.Status != OK {
		t.Fatalf("existing cookies file must be ok, got %#v", c)
	}

	rep = Run(context.Background(), Options{CookiesFile: filepath.Join(t.TempDir(), "absent.txt"), PingTimeout: time.Second})
	c, _ = findCheck(rep, "cookies")
	if c.Status != Missing {
		t.Fatalf("absent cookies file must be missing, got %#v", c)
	}
	if c.Required {
		t.Fatal("cookies must not be a required check")
	}

	cookieDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(cookieDir, "reddit.txt"), []byte(".reddit.com\tTRUE\t/\tFALSE\t0\ta\tb\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rep = Run(context.Background(), Options{CookiesFile: cookieDir, PingTimeout: time.Second})
	c, _ = findCheck(rep, "cookies")
	if c.Status != OK || !strings.Contains(c.Detail, "1 file") {
		t.Fatalf("cookie directory with a file must be ok, got %#v", c)
	}
}

func TestRunDatabaseUnreachable(t *testing.T) {
	hermeticHome(t)
	toolPath(t)
	t.Setenv("TANSU_DATABASE_URL", "postgres://user:***@127.0.0.1:1/tansu?connect_timeout=2")

	rep := Run(context.Background(), Options{PingTimeout: 2 * time.Second})
	if !rep.OK {
		t.Fatalf("an unreachable optional database must not fail the report, got %#v", rep.Checks)
	}
	c, ok := findCheck(rep, "database")
	if !ok || c.Status != Missing {
		t.Fatalf("database check = %#v, want missing", c)
	}
	if !strings.Contains(c.Detail, "127.0.0.1") {
		t.Fatalf("detail should name the target, got %q", c.Detail)
	}
}

func TestRenderListsChecksAndResult(t *testing.T) {
	hermeticHome(t)
	toolPath(t)

	rep := Run(context.Background(), Options{PingTimeout: time.Second})
	var sb strings.Builder
	Render(&sb, rep)
	out := sb.String()

	for _, want := range []string{"yt-dlp", "ffmpeg", "ffprobe", "cookies", "cache", "database"} {
		if !strings.Contains(out, want) {
			t.Fatalf("rendered output missing %q:\n%s", want, out)
		}
	}
	if !strings.Contains(out, "result: ok") {
		t.Fatalf("rendered output missing result line:\n%s", out)
	}
}

func TestRunReportsToolVersionsWithoutLeakingSecrets(t *testing.T) {
	hermeticHome(t)
	p := toolPath(t)
	shellBody := "if [ \"$1\" = \"--version\" ]; then\n" +
		"  echo \"yt-dlp 2026.01.01 token=SECRET https://cdn.example/x?token=SECRET\"\n" +
		"  exit 0\n" +
		"fi\n" +
		"exit 0\n"
	goSource := `package main

import "fmt"

func main() {
	fmt.Println("yt-dlp 2026.01.01 token=SECRET https://cdn.example/x?token=SECRET")
}
`
	fakeToolProgram(t, p, "yt-dlp", shellBody, goSource)

	rep := Run(context.Background(), Options{PingTimeout: time.Second, ToolVersionTimeout: 500 * time.Millisecond})
	c, ok := findCheck(rep, "yt-dlp")
	if !ok || c.Status != OK {
		t.Fatalf("yt-dlp check = %#v", c)
	}
	if !strings.Contains(c.Detail, "2026.01.01") {
		t.Fatalf("version missing from detail: %q", c.Detail)
	}
	if strings.Contains(c.Detail, "SECRET") {
		t.Fatalf("secret leaked from a version banner: %q", c.Detail)
	}
	if strings.Contains(c.Detail, "?token=") {
		t.Fatalf("signed URL query leaked from a version banner: %q", c.Detail)
	}
}

func TestRunInvalidDSNDoesNotLeakPassword(t *testing.T) {
	hermeticHome(t)
	toolPath(t)
	t.Setenv("TANSU_DATABASE_URL", "postgres://user:s3cret@[bad")

	rep := Run(context.Background(), Options{PingTimeout: 200 * time.Millisecond, ToolVersionTimeout: 200 * time.Millisecond})
	c, ok := findCheck(rep, "database")
	if !ok || c.Status != Missing {
		t.Fatalf("database check = %#v", c)
	}
	if strings.Contains(c.Detail, "s3cret") {
		t.Fatalf("DSN password leaked: %q", c.Detail)
	}
}

func TestToolVersionTimeoutIsBounded(t *testing.T) {
	hermeticHome(t)
	p := toolPath(t)
	shellBody := "if [ \"$1\" = \"--version\" ]; then sleep 2; fi\nexit 0\n"
	goSource := `package main

import "time"

func main() { time.Sleep(2 * time.Second) }
`
	fakeToolProgram(t, p, "yt-dlp", shellBody, goSource)
	start := time.Now()
	rep := Run(context.Background(), Options{PingTimeout: time.Second, ToolVersionTimeout: 50 * time.Millisecond})
	if elapsed := time.Since(start); elapsed > 1500*time.Millisecond {
		t.Fatalf("tool version probe was not bounded: %s", elapsed)
	}
	if !rep.OK {
		t.Fatalf("a slow version banner failed the required check: %#v", rep.Checks)
	}
}
