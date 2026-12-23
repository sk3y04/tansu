package dispatcher

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveCookiesForURLUsesSiteScopedDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "reddit.txt"),
		[]byte(".reddit.com\tTRUE\t/\tFALSE\t0\treddit_session\tred\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "instagram.txt"),
		[]byte(".instagram.com\tTRUE\t/\tFALSE\t0\tsessionid\tig\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cookies.txt"),
		[]byte(".youtube.com\tTRUE\t/\tFALSE\t0\tSID\tyt\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		url  string
		want string
		not  string
	}{
		{"https://www.reddit.com/r/wallpapers", "reddit_session", "sessionid"},
		{"https://www.instagram.com/user/", "sessionid", "reddit_session"},
		{"https://www.youtube.com/watch?v=x", "SID", "reddit_session"},
	} {
		path, cleanup, err := resolveCookiesForURL(dir, tc.url)
		if err != nil {
			t.Fatalf("resolveCookiesForURL(%s): %v", tc.url, err)
		}
		data, rerr := os.ReadFile(path)
		cleanup()
		if rerr != nil {
			t.Fatalf("read resolved cookies for %s: %v", tc.url, rerr)
		}
		if !strings.Contains(string(data), tc.want) {
			t.Errorf("%s resolved cookies missing %q:\n%s", tc.url, tc.want, data)
		}
		if tc.not != "" && strings.Contains(string(data), tc.not) {
			t.Errorf("%s resolved cookies leaked %q:\n%s", tc.url, tc.not, data)
		}
	}

	path, cleanup, err := resolveCookiesForURL(dir, "x:#golang")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	cleanup()
	if err != nil {
		t.Fatalf("read x hashtag cookies: %v", err)
	}
	if strings.Contains(string(data), "sessionid") || strings.Contains(string(data), "reddit_session") {
		t.Errorf("x hashtag cookies leaked site-scoped jars:\n%s", data)
	}

	scopedOnly := t.TempDir()
	if err := os.WriteFile(filepath.Join(scopedOnly, "reddit.txt"),
		[]byte(".reddit.com\tTRUE\t/\tFALSE\t0\treddit_session\tred\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	path, cleanup, err = resolveCookiesForURL(scopedOnly, "x:#golang")
	if err != nil {
		t.Fatal(err)
	}
	cleanup()
	if path != "" {
		t.Errorf("x hashtag with only a reddit jar resolved to %q, want empty", path)
	}
}
