package dispatcher

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/sk3y04/provenance-engine/internal/engineerr"
	"github.com/sk3y04/provenance-engine/internal/worker"
)

func TestSiteString(t *testing.T) {
	tests := map[Site]string{
		SiteUnknown:   "unknown",
		SitePatreon:   "patreon",
		SiteTwitter:   "twitter",
		SiteReddit:    "reddit",
		SiteInstagram: "instagram",
		SiteGeneric:   "generic",
		Site(99):      "unknown",
	}
	for site, want := range tests {
		if got := site.String(); got != want {
			t.Errorf("Site(%d).String() = %q, want %q", site, got, want)
		}
	}
}

func TestClassify(t *testing.T) {
	tests := []struct {
		url  string
		want Site
	}{
		{"https://www.patreon.com/creator", SitePatreon},
		{"https://x.com/user/status/123", SiteTwitter},
		{"https://twitter.com/user", SiteTwitter},
		{"#golang", SiteTwitter},
		{"x:#golang", SiteTwitter},
		{"X:#Golang", SiteTwitter},
		{"https://x.com/hashtag/golang", SiteTwitter},
		{"https://twitter.com/hashtag/golang", SiteTwitter},
		{"https://www.reddit.com/r/golang", SiteReddit},
		{"https://old.reddit.com/user/foo", SiteReddit},
		{"https://www.instagram.com/p/ABC/", SiteInstagram},
		{"https://instagram.com/username/", SiteInstagram},
		{"https://www.youtube.com/watch?v=dQw4w9WgXcQ", SiteGeneric},
		{"https://example.com/file.mp4", SiteGeneric},
	}
	for _, tt := range tests {
		got, err := Classify(tt.url)
		if err != nil {
			t.Errorf("Classify(%q) unexpected error: %v", tt.url, err)
			continue
		}
		if got != tt.want {
			t.Errorf("Classify(%q) = %s, want %s", tt.url, got, tt.want)
		}
	}
}

func TestClassifyInvalidURL(t *testing.T) {
	_, err := Classify("not a valid :// url")
	if err == nil {
		t.Error("Classify on invalid URL should return error")
	}
}

func TestShouldBrowserFallback(t *testing.T) {
	tests := []struct {
		haystack string
		want     bool
	}{
		{"", false},
		{"some random error about ffmpeg", false},
		{"unsupported url: cannot download", true},
		{"no video formats found for this page", true},
		{"unable to extract video data", true},
		{"no suitable extractor found", true},
		{"error: is not a valid url", true},
		{"this is a valid URL but something else failed", false},
	}
	for _, tt := range tests {
		if got := shouldBrowserFallback(tt.haystack); got != tt.want {
			t.Errorf("shouldBrowserFallback(%q) = %v, want %v", tt.haystack, got, tt.want)
		}
	}
}

func TestIsPermanentYtdlpFailure(t *testing.T) {
	tests := []struct {
		err    error
		stderr string
		want   bool
	}{
		{nil, "", false},
		{errors.New("http error 410: gone"), "", true},
		{errors.New("http error 404: not found"), "", true},
		{errors.New("requested format is not available"), "", true},
		{errors.New("unsupported url"), "", true},
		{errors.New("this video is unavailable"), "", true},
		{errors.New("video unavailable"), "", true},
		{errors.New("private video"), "", true},
		{errors.New("members-only"), "", true},
		{errors.New("connection timed out"), "", false},
		{errors.New("download failed"), "ERROR: private video\n", true},
		{errors.New("download failed"), "some transient network error", false},
	}
	for _, tt := range tests {
		if got := isPermanentYtdlpFailure(tt.err, tt.stderr); got != tt.want {
			t.Errorf("isPermanentYtdlpFailure(%q, %q) = %v, want %v", tt.err, tt.stderr, got, tt.want)
		}
	}
}

func TestArchiveEntry(t *testing.T) {
	tests := []struct {
		line       string
		wantURL    string
		wantStatus string
	}{
		{"ok:https://example.com/video.mp4", "https://example.com/video.mp4", archiveStatusOK},
		{"perm-fail:https://example.com/bad.mp4", "https://example.com/bad.mp4", archiveStatusPermFail},
		{"https://example.com/bare.mp4", "https://example.com/bare.mp4", archiveStatusOK},
		{"http://example.com/bare.mp4", "http://example.com/bare.mp4", archiveStatusOK},
		{"# this is a comment", "", ""},
		{"", "", ""},
		{"garbage line", "", ""},
	}
	for _, tt := range tests {
		gotURL, gotStatus := archiveEntry(tt.line)
		if gotURL != tt.wantURL || gotStatus != tt.wantStatus {
			t.Errorf("archiveEntry(%q) = (%q, %q), want (%q, %q)", tt.line, gotURL, gotStatus, tt.wantURL, tt.wantStatus)
		}
	}
}

func TestDedupeLinks(t *testing.T) {
	tests := []struct {
		in   []string
		want []string
	}{
		{[]string{"a", "b", "a", "c"}, []string{"a", "b", "c"}},
		{[]string{"  dup  ", "dup", "unique"}, []string{"dup", "unique"}},
		{[]string{"", "a", "", "b", ""}, []string{"a", "b"}},
		{[]string{"a", "b", "c"}, []string{"a", "b", "c"}},
		{nil, nil},
	}
	for _, tt := range tests {
		got := dedupeLinks(tt.in)
		if len(got) != len(tt.want) {
			t.Errorf("dedupeLinks(%v) = %v (len=%d), want %v (len=%d)", tt.in, got, len(got), tt.want, len(tt.want))
			continue
		}
		for i := range got {
			if got[i] != tt.want[i] {
				t.Errorf("dedupeLinks(%v)[%d] = %q, want %q", tt.in, i, got[i], tt.want[i])
			}
		}
	}
}

func TestSanitizeFilename(t *testing.T) {
	tests := map[string]string{
		"hello/world":     "hello_world",
		"file:name":       "file_name",
		"a*b?c<d>e|f":     "a_b_c_d_e_f",
		`has"quotes`:      "has_quotes",
		"normal_file.txt": "normal_file.txt",
		`c:\path\to\file`: "c__path_to_file",
	}
	for in, want := range tests {
		if got := sanitizeFilename(in); got != want {
			t.Errorf("sanitizeFilename(%q) = %q, want %q", in, got, want)
		}
	}
}

// compressBackoff shrinks the retry schedule for tests and restores it.
func compressBackoff(t *testing.T) {
	t.Helper()
	orig := retryBackoffBase
	retryBackoffBase = time.Millisecond
	t.Cleanup(func() { retryBackoffBase = orig })
}

func TestRetryTransientSucceedsAfterRetry(t *testing.T) {
	compressBackoff(t)
	calls := 0
	retries := 0
	err := retryTransient(context.Background(), 3, func() error {
		calls++
		if calls < 2 {
			return errors.New("transient boom")
		}
		return nil
	}, func(int, error, time.Duration) { retries++ })
	if err != nil {
		t.Fatalf("err = %v, want success on the second attempt", err)
	}
	if calls != 2 || retries != 1 {
		t.Fatalf("calls = %d, retries = %d, want 2 and 1", calls, retries)
	}
}

func TestRetryTransientStopsAtBudget(t *testing.T) {
	compressBackoff(t)
	calls := 0
	err := retryTransient(context.Background(), 3, func() error {
		calls++
		return engineerr.New(engineerr.Temporary, "op", "u", errors.New("still down"))
	}, nil)
	if calls != 3 {
		t.Fatalf("calls = %d, want the budget of 3 spent", calls)
	}
	if err == nil || engineerr.KindOf(err) != engineerr.Temporary {
		t.Fatalf("err = %v, want the last Temporary failure", err)
	}
}

func TestRetryTransientCapsBackoff(t *testing.T) {
	origBase, origCap := retryBackoffBase, maxRetryBackoff
	retryBackoffBase, maxRetryBackoff = time.Millisecond, 2*time.Millisecond
	t.Cleanup(func() { retryBackoffBase, maxRetryBackoff = origBase, origCap })
	calls := 0
	start := time.Now()
	err := retryTransient(context.Background(), 40, func() error {
		calls++
		return errors.New("transient")
	}, nil)
	if err == nil {
		t.Fatal("err = nil, want the persistent failure")
	}
	if calls != 40 {
		t.Fatalf("calls = %d, want the full budget of 40", calls)
	}
	// Uncapped, the doubling shift reaches 2^39 ms and the loop effectively
	// never ends; capped at 2 ms the whole budget stays in milliseconds.
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("budget of 40 attempts took %v; the backoff cap is not holding", elapsed)
	}
}

func TestRetryTransientSkipsNonRetryable(t *testing.T) {
	compressBackoff(t)
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"permanent kind", engineerr.New(engineerr.Permanent, "op", "u", errors.New("gone"))},
		{"validation kind", engineerr.New(engineerr.Validation, "op", "u", errors.New("bad"))},
		{"unsupported kind", engineerr.New(engineerr.UnsupportedSource, "op", "u", errors.New("nope"))},
		{"canceled", context.Canceled},
		{"worker permanent", worker.Permanent(errors.New("doomed"))},
		{"wrapped worker permanent", fmt.Errorf("wrapped: %w", worker.Permanent(errors.New("doomed")))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			err := retryTransient(context.Background(), 3, func() error {
				calls++
				return tc.err
			}, nil)
			if calls != 1 {
				t.Fatalf("calls = %d, want exactly 1 for a non-retryable failure", calls)
			}
			if !errors.Is(err, tc.err) && !engineerr.Is(err, engineerr.KindOf(tc.err)) {
				t.Fatalf("err = %v, want the original failure", err)
			}
		})
	}
}

func TestRetryTransientCancellationEndsTheWait(t *testing.T) {
	orig := retryBackoffBase
	retryBackoffBase = 30 * time.Second // a wait long enough that only cancellation ends it
	t.Cleanup(func() { retryBackoffBase = orig })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	first := make(chan struct{})
	var once sync.Once
	go func() {
		<-first
		cancel()
	}()
	start := time.Now()
	err := retryTransient(ctx, 3, func() error {
		once.Do(func() { close(first) })
		return errors.New("transient")
	}, nil)
	if time.Since(start) > 5*time.Second {
		t.Fatalf("cancellation took %v; the wait must end promptly", time.Since(start))
	}
	if err == nil || err.Error() != "transient" {
		t.Fatalf("err = %v, want the last failure preserved", err)
	}
}

func TestRetryableDispatchError(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		{"temporary", engineerr.New(engineerr.Temporary, "op", "u", errors.New("boom")), true},
		{"rate limited", engineerr.New(engineerr.RateLimited, "op", "u", errors.New("slow")), true},
		{"external tool", engineerr.New(engineerr.ExternalTool, "yt-dlp", "u", errors.New("crash")), true},
		{"uncategorized", errors.New("raw failure"), true},
		{"permanent", engineerr.New(engineerr.Permanent, "op", "u", errors.New("gone")), false},
		{"validation", engineerr.New(engineerr.Validation, "op", "u", errors.New("bad")), false},
		{"unsupported", engineerr.New(engineerr.UnsupportedSource, "op", "u", errors.New("nope")), false},
		{"canceled", context.Canceled, false},
		{"deadline", context.DeadlineExceeded, false},
		{"worker permanent", worker.Permanent(errors.New("doomed")), false},
	} {
		if got := retryableDispatchError(tc.err); got != tc.want {
			t.Errorf("%s: retryableDispatchError = %v, want %v", tc.name, got, tc.want)
		}
	}
}
