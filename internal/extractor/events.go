package extractor

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/sk3y04/provenance-engine/internal/downloader"
	"github.com/sk3y04/provenance-engine/internal/engineerr"
	"github.com/sk3y04/provenance-engine/internal/event"
	"github.com/sk3y04/provenance-engine/internal/redact"
)

// eventProgress adapts an event.Sink to downloader.ProgressReporter so the
// existing yt-dlp/HTTP progress machinery can feed structured events.
type eventProgress struct {
	sink event.Sink
	ctx  context.Context
}

// newEventProgress adapts an event.Sink to downloader.ProgressReporter so the
// existing yt-dlp/HTTP progress machinery can feed structured events. The
// operation context is carried so progress emission stops when the operation is
// canceled.
func newEventProgress(ctx context.Context, sink event.Sink) downloader.ProgressReporter {
	if ctx == nil {
		ctx = context.Background()
	}
	return &eventProgress{sink: sink, ctx: ctx}
}

func (p *eventProgress) OnStart(url, dest string, total int64) {
	event.Emit(p.ctx, p.sink, event.Event{
		Kind: event.KindProgress, Stage: event.StageDownloading,
		URL: redact.URL(url), ItemRef: dest, Total: total, Reason: "start",
	})
}

func (p *eventProgress) OnProgress(url string, written, total int64) {
	event.Emit(p.ctx, p.sink, event.Event{
		Kind: event.KindProgress, Stage: event.StageDownloading,
		URL: redact.URL(url), Written: written, Total: total,
	})
}

func (p *eventProgress) OnDone(url string, err error) {
	event.Emit(p.ctx, p.sink, event.Event{
		Kind: event.KindItemDone, Stage: event.StageDownloading,
		URL: redact.URL(url), Err: redact.Error(err),
	})
}

// classifyYtdlpError categorizes a yt-dlp subprocess failure using the Go error
// and captured stderr, without callers matching strings.
func classifyYtdlpError(rawURL string, err error, stderr string) error {
	if err == nil {
		return nil
	}
	// Preserve the historical "yt-dlp: ..." message while categorizing it.
	cause := fmt.Errorf("yt-dlp: %w", err)
	if errors.Is(cause, context.Canceled) || errors.Is(cause, context.DeadlineExceeded) {
		return engineerr.New(engineerr.Canceled, "yt-dlp", rawURL, cause)
	}
	h := strings.ToLower(cause.Error() + "\n" + stderr)
	switch {
	case containsAnySub(h, "unsupported url", "no suitable extractor", "unable to extract", "is not a valid url"):
		return engineerr.New(engineerr.UnsupportedSource, "yt-dlp", rawURL, cause)
	case containsAnySub(h, "http error 401", "http error 403", "forbidden", "unauthorized",
		"login required", "private video", "members-only", "sign in to confirm", "cookies"):
		return engineerr.New(engineerr.AuthRequired, "yt-dlp", rawURL, cause)
	case containsAnySub(h, "http error 429", "too many requests", "rate limit", "temporarily blocked"):
		return engineerr.New(engineerr.RateLimited, "yt-dlp", rawURL, cause)
	case containsAnySub(h, "http error 404", "http error 410", "not found", "gone",
		"video unavailable", "this video is unavailable"):
		return engineerr.New(engineerr.Permanent, "yt-dlp", rawURL, cause)
	default:
		return engineerr.New(engineerr.ExternalTool, "yt-dlp", rawURL, cause)
	}
}

func containsAnySub(s string, needles ...string) bool {
	for _, n := range needles {
		if strings.Contains(s, n) {
			return true
		}
	}
	return false
}

// classifyNativeError categorizes a failure from the API-based extractors
// (twitter, reddit, instagram, album) with the same kind vocabulary as
// classifyYtdlpError, so the engine facade's typed Kind contract holds for
// native sources too. Their messages carry the HTTP status ("twitter status
// 403"), so the needles below mirror the yt-dlp classifier's. Unknown causes
// are left uncategorized on purpose: the facade defaults those to Temporary,
// and inventing a stronger kind from a message would be worse than admitting
// ignorance. The message text is preserved - engineerr.Error returns the
// underlying cause's message unchanged.
func classifyNativeError(op, rawURL string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return engineerr.New(engineerr.Canceled, op, rawURL, err)
	}
	h := strings.ToLower(err.Error())
	switch {
	case containsAnySub(h, "status 401", "status 403", "unauthorized", "forbidden",
		"cookies file is required", "login", "challenge page", "load cookies"):
		return engineerr.New(engineerr.AuthRequired, op, rawURL, err)
	case containsAnySub(h, "status 429", "too many requests", "rate limit"):
		return engineerr.New(engineerr.RateLimited, op, rawURL, err)
	case containsAnySub(h, "status 404", "status 410", "not found", "not available", "gone"):
		return engineerr.New(engineerr.Permanent, op, rawURL, err)
	case containsAnySub(h, "not a reddit url", "not an instagram url", "not a instagram url",
		"not a valid ", "invalid instagram shortcode", "parse url"):
		return engineerr.New(engineerr.Validation, op, rawURL, err)
	default:
		return err
	}
}
