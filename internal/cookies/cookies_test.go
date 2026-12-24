package cookies

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func writeCookieFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestParseAndEncodeRoundTrip(t *testing.T) {
	now := time.Now().Unix()
	body := "# Netscape HTTP Cookie File\n" +
		"# tansu-site: reddit\n" +
		"#HttpOnly_.reddit.com\tTRUE\t/\tTRUE\t" + strconv.FormatInt(now+3600, 10) + "\tsession\tsecret\n" +
		"# comment\n" +
		"malformed\n" +
		".instagram.com\tTRUE\t/\tFALSE\t0\tcsrftoken\tig\n"
	parsed := Parse([]byte(body))
	if !parsed.SiteExplicit || parsed.Site != "reddit" {
		t.Fatalf("site = %q explicit=%v, want reddit", parsed.Site, parsed.SiteExplicit)
	}
	if len(parsed.Cookies) != 2 {
		t.Fatalf("cookies = %+v, want 2", parsed.Cookies)
	}
	if !parsed.Cookies[0].HTTPOnly || parsed.Cookies[0].Domain != ".reddit.com" {
		t.Errorf("first cookie = %+v", parsed.Cookies[0])
	}
	encoded := string(Encode(parsed.Cookies, "reddit"))
	again := Parse([]byte(encoded))
	if again.Site != "reddit" || len(again.Cookies) != 2 {
		t.Fatalf("round trip = %+v", again)
	}
}

func TestInferSite(t *testing.T) {
	cases := map[string]string{
		"cookies.txt":             "",
		"reddit.txt":              "reddit",
		"reddit-cookies.txt":      "reddit",
		"cookies_instagram.txt":   "instagram",
		"x.com_cookies.txt":       "x.com",
		"my-instagram-export.txt": "instagram",
		"ig.txt":                  "instagram",
		"my-export.txt":           "",
		"example.org.txt":         "example.org",
		"example.org":             "example.org",
	}
	for name, want := range cases {
		if got := InferSite(name); got != want {
			t.Errorf("InferSite(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestSiteMatchesHost(t *testing.T) {
	cases := []struct {
		site, host string
		want       bool
	}{
		{"reddit", "www.reddit.com", true},
		{"reddit", "old.reddit.com", true},
		{"reddit", "instagram.com", false},
		{"instagram", "i.instagram.com", true},
		{"twitter", "x.com", true},
		{"twitter", "www.twitter.com", true},
		{"twitter", "instagram.com", false},
		{"x.com", "x.com", true},
		{"x.com", "twitter.com", true},
		{"twitter.com", "x.com", true},
		{"youtube.com", "youtu.be", true},
		{"x.com", "notx.com", false},
		{"", "anything.example", true},
		{"all", "anything.example", true},
	}
	for _, tc := range cases {
		if got := SiteMatchesHost(tc.site, tc.host); got != tc.want {
			t.Errorf("SiteMatchesHost(%q, %q) = %v, want %v", tc.site, tc.host, got, tc.want)
		}
	}
}

func TestDirectoryScopedResolution(t *testing.T) {
	dir := t.TempDir()
	writeCookieFile(t, filepath.Join(dir, "reddit.txt"),
		".reddit.com\tTRUE\t/\tFALSE\t0\treddit_session\tred\n")
	writeCookieFile(t, filepath.Join(dir, "instagram-cookies.txt"),
		".instagram.com\tTRUE\t/\tFALSE\t0\tsessionid\tig\n")
	writeCookieFile(t, filepath.Join(dir, "cookies.txt"),
		".youtube.com\tTRUE\t/\tFALSE\t0\tSID\textra\n")

	for _, tc := range []struct {
		host string
		want string
	}{
		{"www.reddit.com", "reddit_session=red"},
		{"www.instagram.com", "sessionid=ig"},
		{"www.youtube.com", "SID=extra"},
	} {
		cks, err := ReadForHosts(dir, tc.host)
		if err != nil {
			t.Fatalf("ReadForHosts(%s): %v", tc.host, err)
		}
		var names []string
		for _, ck := range cks {
			names = append(names, ck.Name+"="+ck.Value)
		}
		if strings.Join(names, ";") != tc.want {
			t.Errorf("%s cookies = %v, want %s", tc.host, names, tc.want)
		}
	}

	// With only site-scoped jars present, a matching host gets that file directly.
	singleDir := t.TempDir()
	writeCookieFile(t, filepath.Join(singleDir, "reddit.txt"),
		".reddit.com\tTRUE\t/\tFALSE\t0\treddit_session\tred\n")
	writeCookieFile(t, filepath.Join(singleDir, "instagram-cookies.txt"),
		".instagram.com\tTRUE\t/\tFALSE\t0\tsessionid\tig\n")
	path, cleanup, err := ResolveForHost(singleDir, "www.reddit.com")
	if err != nil {
		t.Fatalf("ResolveForHost: %v", err)
	}
	defer cleanup()
	if path != filepath.Join(singleDir, "reddit.txt") {
		t.Errorf("resolved path = %q, want reddit.txt directly", path)
	}

	// A merged file is used when a generic jar and a scoped jar both apply.
	writeCookieFile(t, filepath.Join(dir, "cookies-reddit.txt"),
		".reddit.com\tTRUE\t/\tFALSE\t0\textra_red\t1\n")
	path, cleanup, err = ResolveForHost(dir, "www.reddit.com")
	if err != nil {
		t.Fatalf("ResolveForHost merge: %v", err)
	}
	if path == "" {
		t.Fatal("merged path is empty")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	cleanup()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("cleanup did not remove merged file %s", path)
	}
	if !strings.Contains(string(data), "reddit_session") || !strings.Contains(string(data), "extra_red") {
		t.Errorf("merged file missing cookies: %s", data)
	}
	if strings.Contains(string(data), "sessionid") {
		t.Errorf("merged file leaked instagram cookies: %s", data)
	}
}

func TestExplicitSiteHeaderOverridesFilename(t *testing.T) {
	dir := t.TempDir()
	writeCookieFile(t, filepath.Join(dir, "reddit.txt"),
		"# tansu-site: instagram\n.instagram.com\tTRUE\t/\tFALSE\t0\tsessionid\tig\n")
	cks, err := ReadForHosts(dir, "www.reddit.com")
	if err != nil {
		t.Fatal(err)
	}
	if len(cks) != 0 {
		t.Fatalf("header scope should hide instagram jar from reddit: %+v", cks)
	}
	cks, err = ReadForHosts(dir, "www.instagram.com")
	if err != nil {
		t.Fatal(err)
	}
	if len(cks) != 1 || cks[0].Name != "sessionid" {
		t.Fatalf("instagram cookies = %+v", cks)
	}
}

func TestResolveForgedHostNoApplicableFiles(t *testing.T) {
	dir := t.TempDir()
	writeCookieFile(t, filepath.Join(dir, "reddit.txt"),
		".reddit.com\tTRUE\t/\tFALSE\t0\tsession\t1\n")
	path, cleanup, err := ResolveForHost(dir, "www.instagram.com")
	if err != nil {
		t.Fatal(err)
	}
	cleanup()
	if path != "" {
		t.Errorf("path = %q, want empty when no jar applies", path)
	}
}

func TestWriteFilePreservesModeAndScope(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "my-export.txt")
	if err := WriteFile(path, []Cookie{{Domain: ".reddit.com", Name: "session", Value: "v", Path: "/"}}, "reddit"); err != nil {
		t.Fatal(err)
	}
	f, err := ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if f.Site != "reddit" || !f.SiteExplicit {
		t.Fatalf("site = %q explicit=%v", f.Site, f.SiteExplicit)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %o, want 600", info.Mode().Perm())
	}
}

func TestNormalizeSite(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"", ""}, {"all", ""}, {"*", ""}, {"Reddit", "reddit"}, {"X", "twitter"},
		{"x.com", "x.com"}, {"www.instagram.com", "instagram.com"},
	} {
		got, err := NormalizeSite(tc.in)
		if err != nil {
			t.Errorf("NormalizeSite(%q): %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("NormalizeSite(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if _, err := NormalizeSite("bad site/with slash"); err == nil {
		t.Error("invalid site accepted")
	}
}
