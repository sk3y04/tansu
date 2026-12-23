package extractor

// InspectCookies tests over a Netscape export fixture that exercises every
// parser branch: comments, #HttpOnly_, expiry classes and malformed lines.

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestInspectCookies(t *testing.T) {
	now := time.Now().Unix()
	body := "# a comment\n" +
		"#HttpOnly_.x.com\tTRUE\t/\tTRUE\t9999999999\tauth_token\tkeep\n" +
		".x.com\tTRUE\t/\tFALSE\t1000000000\texpired_cookie\told\n" +
		".x.com\tTRUE\t/\tFALSE\t" + strconv.FormatInt(now+3600, 10) + "\tsoon_cookie\tnew\n" +
		".instagram.com\tTRUE\t/\tTRUE\t0\tsession_cookie\tpersistent\n" +
		"malformed-line\n"
	path := filepath.Join(t.TempDir(), "cookies.txt")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	summary, err := InspectCookies(path, 168*time.Hour)
	if err != nil {
		t.Fatalf("InspectCookies: %v", err)
	}
	if summary.Total != 4 {
		t.Errorf("total = %d, want 4 (malformed lines are skipped by the parser)", summary.Total)
	}
	if summary.Expired != 1 {
		t.Errorf("expired = %d, want 1", summary.Expired)
	}
	if summary.ExpiringSoon != 1 {
		t.Errorf("expiring soon = %d, want 1", summary.ExpiringSoon)
	}
	if summary.Window != 168*time.Hour {
		t.Errorf("window = %v", summary.Window)
	}
	if len(summary.Domains) != 2 {
		t.Fatalf("domains = %+v, want 2", summary.Domains)
	}
	if summary.Domains[0].Domain != ".x.com" || summary.Domains[0].Count != 3 {
		t.Errorf("top domain = %+v, want .x.com x3", summary.Domains[0])
	}
	if summary.Domains[1].Domain != ".instagram.com" || summary.Domains[1].Count != 1 {
		t.Errorf("second domain = %+v", summary.Domains[1])
	}
}

func TestInspectCookiesExpiredOutsideWindow(t *testing.T) {
	now := time.Now().Unix()
	body := ".x.com\tTRUE\t/\tFALSE\t" + strconv.FormatInt(now+3600, 10) + "\tsoon\tv\n"
	path := filepath.Join(t.TempDir(), "cookies.txt")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	// A 30-minute window does not reach an hour ahead.
	summary, err := InspectCookies(path, 30*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if summary.ExpiringSoon != 0 || summary.Expired != 0 {
		t.Fatalf("summary = %+v, want neither class counted", summary)
	}
}

func TestInspectCookiesMissingFile(t *testing.T) {
	if _, err := InspectCookies(filepath.Join(t.TempDir(), "nope.txt"), time.Hour); err == nil {
		t.Fatal("a missing cookie file must fail")
	}
}

func TestInspectCookiesDirectory(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "reddit.txt"),
		[]byte(".reddit.com\tTRUE\t/\tFALSE\t0\treddit_session\tv\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "instagram.txt"),
		[]byte(".instagram.com\tTRUE\t/\tFALSE\t0\tsessionid\tv\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	summary, err := InspectCookies(dir, time.Hour)
	if err != nil {
		t.Fatalf("InspectCookies(dir): %v", err)
	}
	if summary.Total != 2 || len(summary.Domains) != 2 {
		t.Fatalf("summary = %+v, want 2 cookies across 2 domains", summary)
	}
}
