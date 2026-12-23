package extractor

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/sk3y04/provenance-engine/internal/engineerr"
	"github.com/sk3y04/provenance-engine/internal/event"
)

func TestClassifyYtdlpError(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		stderr string
		want   engineerr.Kind
	}{
		{"canceled", context.Canceled, "", engineerr.Canceled},
		{"deadline", context.DeadlineExceeded, "", engineerr.Canceled},
		{"unsupported", errors.New("yt-dlp: exit status 1"), "ERROR: Unsupported URL: https://x", engineerr.UnsupportedSource},
		{"auth", errors.New("yt-dlp: exit status 1"), "ERROR: HTTP Error 403: Forbidden", engineerr.AuthRequired},
		{"rate", errors.New("yt-dlp: exit status 1"), "ERROR: HTTP Error 429: Too Many Requests", engineerr.RateLimited},
		{"permanent", errors.New("yt-dlp: exit status 1"), "ERROR: HTTP Error 404: Not Found", engineerr.Permanent},
		{"other", errors.New("yt-dlp: exit status 1"), "some postprocessing failure", engineerr.ExternalTool},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := classifyYtdlpError("https://example.com/v", tc.err, tc.stderr)
			if got := engineerr.KindOf(err); got != tc.want {
				t.Fatalf("KindOf = %q, want %q (%v)", got, tc.want, err)
			}
			if !errors.Is(err, tc.err) {
				t.Fatalf("errors.Is does not reach the cause")
			}
		})
	}
}

func TestClassifyNativeError(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want engineerr.Kind // "" means deliberately left uncategorized
	}{
		{"canceled", context.Canceled, engineerr.Canceled},
		{"deadline", context.DeadlineExceeded, engineerr.Canceled},
		{"twitter 401", errors.New("twitter status 401"), engineerr.AuthRequired},
		{"reddit 403", errors.New("reddit comments status 403: forbidden"), engineerr.AuthRequired},
		{"missing cookies", errors.New("cookies file is required for Twitter/X"), engineerr.AuthRequired},
		{"challenge page", errors.New("instagram profile/pui/ top served an HTML challenge page instead of JSON: <html>"), engineerr.AuthRequired},
		{"twitter 429", errors.New("twitter status 429"), engineerr.RateLimited},
		{"album too many", errors.New("album api request failed after 3 attempts: too many requests"), engineerr.RateLimited},
		{"post not found", errors.New("twitter: post not found: 123"), engineerr.Permanent},
		{"instagram 404", errors.New("instagram status 404"), engineerr.Permanent},
		{"not a reddit url", errors.New("not a reddit url: https://example.com"), engineerr.Validation},
		{"invalid shortcode", errors.New("invalid instagram shortcode: bad"), engineerr.Validation},
		{"unknown stays uncategorized", errors.New("album page listed no files (structure may have changed): x"), ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := classifyNativeError("twitter", "https://example.com/v", tc.err)
			if got := engineerr.KindOf(err); got != tc.want {
				t.Fatalf("KindOf = %q, want %q (%v)", got, tc.want, err)
			}
			if !errors.Is(err, tc.err) {
				t.Fatalf("errors.Is does not reach the cause")
			}
			// The message must survive categorization unchanged.
			if err.Error() != tc.err.Error() {
				t.Fatalf("message changed: %q, want %q", err.Error(), tc.err.Error())
			}
		})
	}
}

func TestClassifyNativeErrorNil(t *testing.T) {
	if err := classifyNativeError("reddit", "https://example.com/r", nil); err != nil {
		t.Fatalf("nil error must stay nil, got %v", err)
	}
}

func TestEventProgressEmitsStructuredEvents(t *testing.T) {
	var got []event.Event
	ep := newEventProgress(context.Background(), event.Func(func(_ context.Context, e event.Event) {
		got = append(got, e)
	}))

	ep.OnStart("https://cdn.example.com/f?token=CANARYSTART", "file.mp4", 100)
	ep.OnProgress("https://cdn.example.com/f?token=CANARYPROGRESS", 40, 100)
	ep.OnDone("https://cdn.example.com/f?token=CANARYDONE", errors.New("auth_token=CANARYERR"))

	if len(got) != 3 {
		t.Fatalf("got %d events, want 3", len(got))
	}
	if got[0].Kind != event.KindProgress || got[0].Reason != "start" || got[0].Total != 100 || got[0].ItemRef != "file.mp4" {
		t.Fatalf("start event = %+v", got[0])
	}
	if got[1].Kind != event.KindProgress || got[1].Written != 40 || got[1].Total != 100 {
		t.Fatalf("progress event = %+v", got[1])
	}
	if got[2].Kind != event.KindItemDone || got[2].Err == nil {
		t.Fatalf("done event = %+v", got[2])
	}
	if got[0].Stage != event.StageDownloading {
		t.Fatalf("stage = %q, want downloading", got[0].Stage)
	}
	for _, secret := range []string{"CANARYSTART", "CANARYPROGRESS", "CANARYDONE", "CANARYERR"} {
		if strings.Contains(got[0].URL, secret) || strings.Contains(got[1].URL, secret) ||
			strings.Contains(got[2].URL, secret) || strings.Contains(got[2].Err.Error(), secret) {
			t.Fatalf("canary %q leaked into progress event: %+v", secret, got)
		}
	}
}
