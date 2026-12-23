// Package dispatcher classifies URLs, routes them to the correct extractor, and manages batch and single-URL download workflows.
package dispatcher

import (
	"bufio"
	"context"
	"crypto/sha1"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sk3y04/tansu/internal/config"
	"github.com/sk3y04/tansu/internal/cookies"
	"github.com/sk3y04/tansu/internal/downloader"
	"github.com/sk3y04/tansu/internal/engineerr"
	"github.com/sk3y04/tansu/internal/event"
	"github.com/sk3y04/tansu/internal/extractor"
	"github.com/sk3y04/tansu/internal/manifest"
	"github.com/sk3y04/tansu/internal/ratelimit"
	"github.com/sk3y04/tansu/internal/resolve"
	"github.com/sk3y04/tansu/internal/worker"
)

// Options bundles the serializable config with runtime-only fields.
// The embedded Config is the single source of truth for fields that can be
// persisted in sessions, watches, and history.
type Options struct {
	config.Config

	DryRun bool
	// NoHistory suppresses the durable CLI history entry for this operation. It
	// is deliberately separate from DryRun: a real run performed on behalf of
	// another product (the desktop shell, a hosted worker) moves bytes and must
	// still leave the CLI user's own history file alone.
	NoHistory   bool
	Reporter    Reporter
	RateLimiter *ratelimit.Manager
	// FileProgress, when set, receives per-file lifecycle events from the
	// HTTP downloader and yt-dlp structured progress output.
	FileProgress downloader.ProgressReporter
	// Events, when set, receives presentation-neutral structured events. When
	// set, the generic/yt-dlp execution path does not write to the terminal.
	Events event.Sink
	Deps   *extractor.Deps
}

// Reporter receives user-visible URL lifecycle events. It is intentionally tiny
// so callers can persist resumable sessions without coupling dispatcher to the
// CLI package.
type Reporter interface {
	Queue(url, source string)
	Start(url string)
	Success(url string)
	Failure(url string, err error)
	Skip(url, reason string)
}

// Counts holds atomic URL lifecycle totals for a run.
type Counts struct {
	Discovered atomic.Int64
	Succeeded  atomic.Int64
	Failed     atomic.Int64
	Skipped    atomic.Int64
}

// CountsReporter wraps a Reporter and increments Counts for each lifecycle
// event.
type CountsReporter struct {
	Inner  Reporter
	Counts Counts
}

// NewCountsReporter returns a CountsReporter that forwards to inner.
func NewCountsReporter(inner Reporter) *CountsReporter {
	return &CountsReporter{Inner: inner}
}

// Queue records a discovered URL and forwards it to the inner reporter.
func (r *CountsReporter) Queue(url, source string) {
	if r.Inner != nil {
		r.Inner.Queue(url, source)
	}
	r.Counts.Discovered.Add(1)
}

// Start forwards a URL start event to the inner reporter.
func (r *CountsReporter) Start(url string) {
	if r.Inner != nil {
		r.Inner.Start(url)
	}
}

// Success records a succeeded URL and forwards it to the inner reporter.
func (r *CountsReporter) Success(url string) {
	if r.Inner != nil {
		r.Inner.Success(url)
	}
	r.Counts.Succeeded.Add(1)
}

// Failure records a failed URL and forwards it to the inner reporter.
func (r *CountsReporter) Failure(url string, err error) {
	if r.Inner != nil {
		r.Inner.Failure(url, err)
	}
	r.Counts.Failed.Add(1)
}

// Skip records a skipped URL and forwards it to the inner reporter.
func (r *CountsReporter) Skip(url, reason string) {
	if r.Inner != nil {
		r.Inner.Skip(url, reason)
	}
	r.Counts.Skipped.Add(1)
}

// PrintSummary writes the count summary to w. It is a presentation adapter: the
// reusable paths emit an EventSummary instead of writing to a terminal, and only
// the CLI adapter calls this with its own writer.
func PrintSummary(w io.Writer, c *Counts, outputDir, sessionName string) {
	if w == nil || c == nil {
		return
	}
	_, _ = fmt.Fprintf(w, "\n")
	_, _ = fmt.Fprintf(w, "discovered: %d\n", c.Discovered.Load())
	_, _ = fmt.Fprintf(w, "downloaded: %d\n", c.Succeeded.Load())
	_, _ = fmt.Fprintf(w, "skipped:    %d\n", c.Skipped.Load())
	_, _ = fmt.Fprintf(w, "failed:     %d\n", c.Failed.Load())
	_, _ = fmt.Fprintf(w, "output:     %s\n", outputDir)
	if sessionName != "" {
		_, _ = fmt.Fprintf(w, "session:    %s\n", sessionName)
	}
}

// Site identifies the destination extractor.
type Site int

// Site values identify the destination extractor.
const (
	SiteUnknown Site = iota
	SitePatreon
	SiteTwitter
	SiteReddit
	SiteInstagram
	SiteAlbum
	SiteGeneric
)

func (s Site) String() string {
	switch s {
	case SitePatreon:
		return "patreon"
	case SiteTwitter:
		return "twitter"
	case SiteReddit:
		return "reddit"
	case SiteInstagram:
		return "instagram"
	case SiteAlbum:
		return "album"
	case SiteGeneric:
		return "generic"
	}
	return "unknown"
}

// Classify returns the Site for a URL based on the hostname.
func Classify(rawURL string) (Site, error) {
	// Twitter/X hashtag sources (#tag, x:#tag, /hashtag/tag) are recognized
	// before generic URL classification so bare hashtags are never routed
	// through url.Parse host logic (a bare "#tag" parses as a URL fragment).
	if extractor.IsTwitterHashtagSource(rawURL) {
		return SiteTwitter, nil
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return SiteUnknown, fmt.Errorf("parse url: %w", err)
	}
	// Exact host or subdomain only: substring matching would route lookalike
	// hosts (instagram.com.example.net) to a native extractor that resolves a
	// different resource than the URL names.
	host := strings.ToLower(u.Hostname())
	switch {
	case extractor.HostMatchesDomain(host, "patreon.com"):
		return SitePatreon, nil
	case extractor.HostMatchesDomain(host, "x.com") || extractor.HostMatchesDomain(host, "twitter.com"):
		return SiteTwitter, nil
	case extractor.HostMatchesDomain(host, "reddit.com"):
		return SiteReddit, nil
	case extractor.HostMatchesDomain(host, "instagram.com"):
		return SiteInstagram, nil
	case extractor.IsAlbumURL(rawURL):
		return SiteAlbum, nil
	default:
		return SiteGeneric, nil
	}
}

// Dispatch routes `rawURL` to the appropriate extractor based on its hostname.
func Dispatch(ctx context.Context, rawURL string, opts Options) (err error) {
	d := depsFor(opts.Deps)
	ctx = event.WithSink(ctx, opts.Events)
	if opts.Reporter != nil {
		opts.Reporter.Queue(rawURL, "input")
		opts.Reporter.Start(rawURL)
		defer func() {
			if err != nil {
				opts.Reporter.Failure(rawURL, err)
			} else {
				opts.Reporter.Success(rawURL)
			}
		}()
	}

	site, err := Classify(rawURL)
	if err != nil {
		return engineerr.New(engineerr.Validation, "classify", rawURL, err)
	}

	cookiePath, cleanupCookies, cerr := resolveCookiesForURL(opts.CookiesFile, rawURL)
	if cerr != nil {
		return engineerr.New(engineerr.Validation, "cookies", rawURL, cerr)
	}
	defer cleanupCookies()
	opts.CookiesFile = cookiePath

	// The success hook is independent of the reporter and of retries: it fires
	// once per successfully dispatched URL, after the retry budget is spent.
	defer func() {
		if err != nil || opts.DryRun || opts.OnSuccess == "" {
			return
		}
		runSuccessHook(ctx, rawURL, opts, site)
	}()

	emitEvent(ctx, opts.Events, event.Event{
		Kind: event.KindStageChanged, Stage: event.StageResolving, URL: rawURL,
	})

	ytOpts := extractor.YtdlpOptions{
		OutputDir:          opts.OutputDir,
		CookiesFile:        opts.CookiesFile,
		CookiesFromBrowser: opts.CookiesFromBrowser,
		Quality:            opts.Quality,
		AudioOnly:          opts.AudioOnly,
		DryRun:             opts.DryRun,
		OutputLayout:       opts.OutputLayout,
		OutputTemplate:     opts.OutputTemplate,
		SpeedLimit:         opts.SpeedLimit,
		Progress:           opts.FileProgress,
		Events:             opts.Events,
		AutoInstall:        d.AutoInstall,
		ProxyURL:           opts.ProxyURL,
		WriteSubs:          opts.WriteSubs,
		SubLangs:           opts.SubLangs,
	}

	// A single dispatched URL gets the same retry budget a batch media file
	// gets: transient, throttled and uncategorized failures retry with the
	// pool's doubling backoff; permanent, invalid, unsupported and
	// cancellation never do. Config.RetryAttempts overrides the default.
	attempts := opts.RetryAttempts
	if attempts <= 0 {
		attempts = defaultRetryAttempts
	}
	err = retryTransient(ctx, attempts,
		func() error { return dispatchSite(ctx, d, rawURL, opts, site, ytOpts) },
		func(attempt int, retryErr error, wait time.Duration) {
			narratef(ctx, kindWarn, event.ReasonRetry, rawURL,
				fmt.Sprintf("transient failure, retrying (%d/%d) after %s: %v", attempt, attempts, wait, retryErr),
				"[tansu] transient failure, retrying (%d/%d) after %s: %v\n", attempt, attempts, wait, retryErr)
		})
	return err
}

// resolveCookiesForURL turns a configured cookie file or cookie directory into
// the concrete file for this request. Directory entries scoped to other sites
// are left out; multiple applicable jars are merged into a short-lived file.
func resolveCookiesForURL(cookiesFile, rawURL string) (string, func(), error) {
	if strings.TrimSpace(cookiesFile) == "" {
		return "", func() {}, nil
	}
	host := ""
	if u, err := url.Parse(rawURL); err == nil {
		host = u.Hostname()
	}
	if host == "" && extractor.IsTwitterHashtagSource(rawURL) {
		host = "x.com"
	}
	return cookies.ResolveForHost(cookiesFile, host)
}

// defaultRetryAttempts matches the worker pool's fixed retry budget, so a
// single dispatched URL and a batch media file fail the same number of times.
const defaultRetryAttempts = 3

// retryBackoffBase is the first retry wait; it doubles after every attempt up
// to maxRetryBackoff. Both are variables so tests can compress the schedule.
var (
	retryBackoffBase = time.Second
	maxRetryBackoff  = 30 * time.Second
)

// retryTransient runs op until it succeeds, the attempt budget is spent, or the
// failure stops being retryable. onRetry narrates each retry before its wait.
// A cancelled context ends the wait between attempts without swallowing the
// error the last op produced.
func retryTransient(ctx context.Context, attempts int, op func() error, onRetry func(attempt int, err error, wait time.Duration)) error {
	err := op()
	for attempt := 1; err != nil && attempt < attempts && retryableDispatchError(err); attempt++ {
		wait := retryBackoffBase << (attempt - 1)
		if wait <= 0 || wait > maxRetryBackoff {
			// The shift overflows for absurd attempt counts; clamp to the cap
			// rather than timer a negative duration, which fires immediately.
			wait = maxRetryBackoff
		}
		if onRetry != nil {
			onRetry(attempt, err, wait)
		}
		timer := time.NewTimer(wait)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return err
		}
		err = op()
	}
	return err
}

// retryableDispatchError reports whether another attempt can change the outcome.
func retryableDispatchError(err error) bool {
	if worker.IsPermanent(err) {
		return false
	}
	switch engineerr.KindOf(err) {
	case engineerr.Permanent, engineerr.Validation, engineerr.UnsupportedSource, engineerr.Canceled:
		return false
	default:
		return true
	}
}

// dispatchSite routes one classified URL to its extractor. It is the unit the
// retry loop re-runs: classification, option building and the reporter
// lifecycle stay outside it.
func dispatchSite(ctx context.Context, d *extractor.Deps, rawURL string, opts Options, site Site, ytOpts extractor.YtdlpOptions) error {
	switch site {
	case SitePatreon:
		return extractor.RunYtdlp(ctx, d, rawURL, ytOpts)

	case SiteTwitter:
		return extractor.DownloadTwitter(ctx, rawURL, opts.OutputDir, opts.CookiesFile, extractor.TwOptions{
			Filter:       opts.Filter,
			SpeedLimit:   opts.SpeedLimit,
			Progress:     opts.FileProgress,
			Limit:        opts.PostLimit,
			RateLimiter:  opts.RateLimiter,
			IncludePosts: opts.IncludePosts,
			ProxyURL:     opts.ProxyURL,
		}, opts.DryRun)

	case SiteReddit:
		return extractor.DownloadReddit(ctx, rawURL, opts.OutputDir, opts.CookiesFile, extractor.RdOptions{
			Filter:          opts.Filter,
			SpeedLimit:      opts.SpeedLimit,
			Progress:        opts.FileProgress,
			RateLimiter:     opts.RateLimiter,
			IncludePosts:    opts.IncludePosts,
			IncludeComments: opts.IncludeComments,
			CommentLimit:    opts.CommentLimit,
			Limit:           opts.PostLimit,
			ProxyURL:        opts.ProxyURL,
		}, opts.DryRun)

	case SiteInstagram:
		return extractor.DownloadInstagram(ctx, rawURL, opts.OutputDir, opts.CookiesFile, extractor.IgOptions{
			Filter:       opts.Filter,
			SpeedLimit:   opts.SpeedLimit,
			Progress:     opts.FileProgress,
			Limit:        opts.PostLimit,
			RateLimiter:  opts.RateLimiter,
			IncludePosts: opts.IncludePosts,
			ProxyURL:     opts.ProxyURL,
		}, opts.DryRun)

	case SiteAlbum:
		return extractor.DownloadAlbum(ctx, rawURL, opts.OutputDir, opts.CookiesFile, extractor.AlbumOptions{
			Filter:      opts.Filter,
			SpeedLimit:  opts.SpeedLimit,
			Progress:    opts.FileProgress,
			Limit:       opts.PostLimit,
			RateLimiter: opts.RateLimiter,
			ProxyURL:    opts.ProxyURL,
		}, opts.DryRun)

	case SiteGeneric:
		emitEvent(ctx, opts.Events, event.Event{
			Kind: event.KindStageChanged, Stage: event.StageDownloading, URL: rawURL,
		})
		stderr, err := extractor.RunYtdlpCaptured(ctx, d, rawURL, ytOpts)
		if err == nil {
			return nil
		}
		combined := strings.ToLower(err.Error() + "\n" + stderr)
		if !shouldBrowserFallback(combined) {
			return err
		}
		return browserFallback(ctx, d, rawURL, opts, ytOpts, err)
	}
	return engineerr.New(engineerr.UnsupportedSource, "dispatch", rawURL,
		fmt.Errorf("no extractor for url: %s", rawURL))
}

func browserFallback(ctx context.Context, d *extractor.Deps, rawURL string, opts Options, ytOpts extractor.YtdlpOptions, originalErr error) error {
	ctx = event.WithSink(ctx, opts.Events)
	if !extractor.IsBrowserCandidate(rawURL) {
		return engineerr.New(engineerr.UnsupportedSource, "browser-fallback", rawURL,
			fmt.Errorf("browser fallback unavailable: %w", originalErr))
	}

	if opts.Events != nil {
		emitEvent(ctx, opts.Events, event.Event{
			Kind: event.KindStageChanged, Stage: event.StageProcessing, URL: rawURL,
			Reason: "browser_crawl",
			Detail: "crawling the page (and any pagination) for video links",
		})
	} else {
		narrateOut(ctx, kindInfo, event.ReasonBrowserCrawl, rawURL, "crawling the page (and any pagination) for video links", "[tansu] crawling the page (and any pagination) for video links...\n")
	}
	links, scrapeErr := extractor.ScrapePlaylistVideoLinks(ctx, d, rawURL, opts.CookiesFile, opts.ChromePath, 30*time.Second, 500)
	if scrapeErr == nil && len(links) > 0 {
		if cachePath, cerr := writeLinkCache(opts.OutputDir, rawURL, links); cerr == nil {
			if opts.Events != nil {
				emitEvent(ctx, opts.Events, event.Event{
					Kind: event.KindWarning, URL: rawURL, Reason: "link_cache_saved",
					Detail: fmt.Sprintf("saved %d link(s) to %s", len(links), cachePath),
				})
			} else {
				narratef(ctx, kindInfo, reasonInfo, "", "", "[tansu] saved %d link(s) to %s\n", len(links), cachePath)
				narratef(ctx, kindInfo, reasonInfo, "", "", "[tansu]   (re-run later with: tansu grab --batch %q)\n", cachePath)
			}
		} else if opts.Events == nil {
			narratef(ctx, kindInfo, reasonInfo, "", "could not save link cache", "[tansu] WARNING: could not save link cache: %v\n", cerr)
		}
		return downloadVideoLinks(ctx, d, links, opts)
	}
	if scrapeErr != nil {
		if opts.Events != nil {
			emitEvent(ctx, opts.Events, event.Event{
				Kind: event.KindWarning, URL: rawURL, Reason: "link_scrape_failed",
				Detail: "link scrape failed, falling back to media-URL sniffer",
			})
		} else {
			narrateOut(ctx, kindInfo, reasonInfo, "", "link scrape failed, falling back to media-URL sniffer", "[tansu] link scrape failed: %v - falling back to media-URL sniffer\n", scrapeErr)
		}
	} else if opts.Events == nil {
		narrateOut(ctx, kindInfo, event.ReasonLinkScrapeFailed, rawURL, "no video links found on page - falling back to media-URL sniffer", "[tansu] no video links found on page - falling back to media-URL sniffer\n")
	}

	resolved, berr := extractor.SniffOrFallback(ctx, d, rawURL, opts.CookiesFile, opts.ChromePath)
	if berr != nil {
		return engineerr.New(engineerr.ExternalTool, "browser-fallback", rawURL,
			fmt.Errorf("browser fallback: %w (original error: %v)", berr, originalErr))
	}
	if opts.Events != nil {
		emitEvent(ctx, opts.Events, event.Event{
			Kind: event.KindWarning, URL: rawURL, Reason: "sniffed_media_url",
			Detail: resolved.MediaURL,
		})
	} else {
		narrateOut(ctx, kindInfo, reasonInfo, "", "", "[tansu] sniffed media URL: %s\n", resolved.MediaURL)
	}
	return extractor.RunYtdlp(ctx, d, resolved.MediaURL, ytOpts)
}

// Scan discovers downloadable items without writing media files. Native
// extractors return richer metadata; generic URLs use yt-dlp's JSON simulation
// where possible and fall back to a single URL item.
func Scan(ctx context.Context, rawURL string, opts Options) (manifest.Manifest, error) {
	d := depsFor(opts.Deps)
	ctx = event.WithSink(ctx, opts.Events)
	site, err := Classify(rawURL)
	if err != nil {
		return manifest.Manifest{}, engineerr.New(engineerr.Validation, "classify", rawURL, err)
	}
	emitEvent(ctx, opts.Events, event.Event{
		Kind: event.KindStageChanged, Stage: event.StageResolving, URL: rawURL,
	})
	cookiePath, cleanupCookies, cerr := resolveCookiesForURL(opts.CookiesFile, rawURL)
	if cerr != nil {
		return manifest.Manifest{}, engineerr.New(engineerr.Validation, "cookies", rawURL, cerr)
	}
	defer cleanupCookies()
	opts.CookiesFile = cookiePath
	var m manifest.Manifest
	switch site {
	case SiteTwitter:
		m, err = extractor.ScanTwitter(ctx, rawURL, opts.OutputDir, opts.CookiesFile, extractor.TwOptions{
			Filter:       opts.Filter,
			Limit:        opts.PostLimit,
			RateLimiter:  opts.RateLimiter,
			IncludePosts: opts.IncludePosts,
		})
	case SiteReddit:
		m, err = extractor.ScanReddit(ctx, rawURL, opts.OutputDir, opts.CookiesFile, extractor.RdOptions{
			Filter:          opts.Filter,
			RateLimiter:     opts.RateLimiter,
			IncludePosts:    opts.IncludePosts,
			IncludeComments: opts.IncludeComments,
			CommentLimit:    opts.CommentLimit,
			Limit:           opts.PostLimit,
		})
	case SiteInstagram:
		m, err = extractor.ScanInstagram(ctx, rawURL, opts.OutputDir, opts.CookiesFile, extractor.IgOptions{
			Filter:       opts.Filter,
			Limit:        opts.PostLimit,
			RateLimiter:  opts.RateLimiter,
			IncludePosts: opts.IncludePosts,
		})
	case SiteAlbum:
		m, err = extractor.ScanAlbum(ctx, rawURL, opts.OutputDir, opts.CookiesFile, extractor.AlbumOptions{
			Filter:      opts.Filter,
			Limit:       opts.PostLimit,
			RateLimiter: opts.RateLimiter,
		})
	default:
		m, err = extractor.ScanYtdlp(ctx, d, rawURL, extractor.YtdlpOptions{
			OutputDir:          opts.OutputDir,
			CookiesFile:        opts.CookiesFile,
			CookiesFromBrowser: opts.CookiesFromBrowser,
			Quality:            opts.Quality,
			AudioOnly:          opts.AudioOnly,
			OutputLayout:       opts.OutputLayout,
			OutputTemplate:     opts.OutputTemplate,
			SpeedLimit:         opts.SpeedLimit,
			Events:             opts.Events,
			AutoInstall:        d.AutoInstall,
		})
	}
	if err != nil {
		return manifest.Manifest{}, err
	}
	return m.Filter(opts.Filter)
}

// ScanResolved resolves a URL into a source without downloading.
func ScanResolved(ctx context.Context, rawURL string, opts Options) (resolve.Source, error) {
	d := depsFor(opts.Deps)
	ctx = event.WithSink(ctx, opts.Events)
	site, err := Classify(rawURL)
	if err != nil {
		return resolve.Source{}, engineerr.New(engineerr.Validation, "classify", rawURL, err)
	}
	emitEvent(ctx, opts.Events, event.Event{
		Kind: event.KindStageChanged, Stage: event.StageResolving, URL: rawURL,
	})
	cookiePath, cleanupCookies, cerr := resolveCookiesForURL(opts.CookiesFile, rawURL)
	if cerr != nil {
		return resolve.Source{}, engineerr.New(engineerr.Validation, "cookies", rawURL, cerr)
	}
	defer cleanupCookies()
	opts.CookiesFile = cookiePath
	switch site {
	case SiteTwitter:
		return extractor.ScanTwitterResolved(ctx, rawURL, opts.OutputDir, opts.CookiesFile, extractor.TwOptions{
			Filter:       opts.Filter,
			Limit:        opts.PostLimit,
			RateLimiter:  opts.RateLimiter,
			IncludePosts: opts.IncludePosts,
		})
	case SiteReddit:
		return extractor.ScanRedditResolved(ctx, rawURL, opts.OutputDir, opts.CookiesFile, extractor.RdOptions{
			Filter:          opts.Filter,
			RateLimiter:     opts.RateLimiter,
			Limit:           opts.PostLimit,
			IncludePosts:    opts.IncludePosts,
			IncludeComments: opts.IncludeComments,
			CommentLimit:    opts.CommentLimit,
		})
	case SiteInstagram:
		return extractor.ScanInstagramResolved(ctx, rawURL, opts.OutputDir, opts.CookiesFile, extractor.IgOptions{
			Filter:       opts.Filter,
			Limit:        opts.PostLimit,
			RateLimiter:  opts.RateLimiter,
			IncludePosts: opts.IncludePosts,
		})
	case SiteAlbum:
		return extractor.ScanAlbumResolved(ctx, rawURL, opts.OutputDir, opts.CookiesFile, extractor.AlbumOptions{
			Filter:      opts.Filter,
			Limit:       opts.PostLimit,
			RateLimiter: opts.RateLimiter,
		})
	default:
		return extractor.ScanYtdlpResolved(ctx, d, rawURL, extractor.YtdlpOptions{
			OutputDir:          opts.OutputDir,
			CookiesFile:        opts.CookiesFile,
			CookiesFromBrowser: opts.CookiesFromBrowser,
			Quality:            opts.Quality,
			AudioOnly:          opts.AudioOnly,
			OutputLayout:       opts.OutputLayout,
			OutputTemplate:     opts.OutputTemplate,
			SpeedLimit:         opts.SpeedLimit,
			Events:             opts.Events,
			AutoInstall:        d.AutoInstall,
		})
	}
}

// shouldBrowserFallback returns true when yt-dlp's error/stderr suggests the
// site simply isn't supported, as opposed to a real download/post-processing
// failure (in which case we want to surface the original error). The caller
// passes a single lower-cased haystack containing both the Go error string and
// the captured yt-dlp stderr.
func shouldBrowserFallback(haystack string) bool {
	if haystack == "" {
		return false
	}
	indicators := []string{
		"unsupported url",
		"no video formats found",
		"unable to extract",
		"no suitable extractor",
		"is not a valid url",
	}
	for _, s := range indicators {
		if strings.Contains(haystack, s) {
			return true
		}
	}
	return false
}

// downloadVideoLinks downloads each link via yt-dlp using a worker pool sized
// by opts.Concurrency. Each link is fed straight to RunYtdlp (NOT through the
// full Dispatch path) because we already know yt-dlp's generic extractor can
// handle individual video pages - going through Dispatch again would risk a
// recursive browser crawl on a transient yt-dlp failure.
func downloadVideoLinks(ctx context.Context, d *extractor.Deps, links []string, opts Options) error {
	ctx = event.WithSink(ctx, opts.Events)
	links = dedupeLinks(links)
	if len(links) > 0 {
		items := make([]manifest.Item, 0, len(links))
		for _, link := range links {
			items = append(items, manifest.Item{URL: link, Filename: filepath.Base(strings.Split(link, "?")[0]), Source: "links", Kind: "video"})
		}
		filtered, err := manifest.FilterItems(items, opts.Filter)
		if err != nil {
			return err
		}
		links = links[:0]
		for _, it := range filtered {
			links = append(links, it.URL)
		}
	}
	concurrency := opts.Concurrency
	if concurrency < 1 {
		concurrency = 1
	}

	outDir := opts.OutputDir
	if outDir == "" {
		outDir = "downloads"
	}

	// 1. tansu URL archive: skips URLs that already succeeded, across runs.
	//    Permanent failures are recorded for visibility but retried by default
	//    on future runs (sites can restore removed files).
	// 2. yt-dlp download archive: tells yt-dlp not to re-download a video ID
	//    even if it's reached via a different URL.
	var grabArch *urlArchive
	var ytdlpArchivePath string
	if !opts.DryRun && !opts.NoArchive {
		cacheDir := filepath.Join(outDir, "_tansu_cache")
		_ = os.MkdirAll(cacheDir, 0o755)

		var err error
		grabArch, err = openURLArchive(filepath.Join(cacheDir, "archive.txt"))
		if err != nil {
			narratef(ctx, kindInfo, reasonInfo, "", "could not open URL archive", "[tansu] WARNING: could not open URL archive: %v\n", err)
			grabArch = nil
		}
		ytdlpArchivePath = filepath.Join(cacheDir, "ytdlp_archive.txt")
	}
	if grabArch != nil {
		defer grabArch.close()
	}

	if grabArch != nil {
		before := len(links)
		var filtered []string
		for _, l := range links {
			if grabArch.hasSuccessful(l) {
				narratef(ctx, kindInfo, reasonInfo, "", "", "[tansu] skip (already downloaded): %s\n", l)
				if opts.Reporter != nil {
					opts.Reporter.Skip(l, "already downloaded")
				}
			} else {
				filtered = append(filtered, l)
			}
		}
		if skipped := before - len(filtered); skipped > 0 {
			narratef(ctx, kindInfo, reasonInfo, "", "", "[tansu] skipped %d already-downloaded URL(s)\n", skipped)
		}
		links = filtered
	}

	total := len(links)
	if total == 0 {
		narratef(ctx, kindInfo, event.ReasonNothing, "", "", "[tansu] nothing to download (all URLs already in archive)\n")
		return nil
	}
	narratef(ctx, kindInfo, reasonInfo, "", "", "[tansu] downloading %d item(s) with concurrency=%d\n", total, concurrency)

	ytOpts := batchYtOpts(d, opts, ytdlpArchivePath)

	pool := worker.NewPool(ctx, concurrency)

	var (
		started   atomic.Int64
		completed atomic.Int64
		failed    atomic.Int64
		firstErr  error
		errMu     sync.Mutex
	)

	for _, link := range links {
		link := link
		var attempt int64
		if opts.Reporter != nil {
			opts.Reporter.Queue(link, "discovered")
		}
		pool.SubmitWithHooks(func() error {
			a := atomic.AddInt64(&attempt, 1)
			if a == 1 {
				n := started.Add(1)
				narratef(ctx, kindInfo, reasonInfo, "", "", "[tansu] (%d/%d) starting: %s\n", n, total, link)
				if opts.Reporter != nil {
					opts.Reporter.Start(link)
				}
			} else {
				narratef(ctx, kindInfo, reasonInfo, "", "", "[tansu] retry %d/3 for %s\n", a, link)
			}

			linkOpts := ytOpts
			linkCookies, cleanupCookies, cerr := resolveCookiesForURL(opts.CookiesFile, link)
			if cerr != nil {
				return worker.Permanent(cerr)
			}
			defer cleanupCookies()
			linkOpts.CookiesFile = linkCookies
			stderr, err := extractor.RunYtdlpCaptured(ctx, d, link, linkOpts)
			if err == nil {
				return nil
			}
			if isPermanentYtdlpFailure(err, stderr) {
				return worker.Permanent(err)
			}
			return err
		}, func() {
			c := completed.Add(1)
			narratef(ctx, kindInfo, reasonInfo, link, "", "[tansu] OK (%d/%d done, %d failed): %s\n",
				c, total, failed.Load(), link)
			if opts.Reporter != nil {
				opts.Reporter.Success(link)
			}
			if grabArch != nil {
				grabArch.recordStatus(link, archiveStatusOK)
			}
		}, func(err error) {
			failed.Add(1)
			errMu.Lock()
			if firstErr == nil {
				firstErr = err
			}
			errMu.Unlock()
			narratef(ctx, kindInfo, reasonInfo, "", fmt.Sprintf("FAILED %s", link), "[tansu] FAILED %s: %v\n", link, err)
			if opts.Reporter != nil {
				opts.Reporter.Failure(link, err)
			}
			if worker.IsPermanent(err) && grabArch != nil {
				grabArch.recordStatus(link, archiveStatusPermFail)
			}
		})
	}
	pool.Wait()

	narratef(ctx, kindInfo, reasonInfo, "", "", "[tansu] batch complete: %d/%d succeeded, %d failed\n",
		completed.Load(), total, failed.Load())
	return firstErr
}

// batchYtOpts builds the yt-dlp options for the batch/crawler fast path.
// It must carry the same runtime fields as the single-URL Dispatch path.
func batchYtOpts(d *extractor.Deps, opts Options, archivePath string) extractor.YtdlpOptions {
	return extractor.YtdlpOptions{
		OutputDir:          opts.OutputDir,
		CookiesFile:        opts.CookiesFile,
		CookiesFromBrowser: opts.CookiesFromBrowser,
		Quality:            opts.Quality,
		AudioOnly:          opts.AudioOnly,
		DryRun:             opts.DryRun,
		DownloadArchive:    archivePath,
		OutputLayout:       opts.OutputLayout,
		OutputTemplate:     opts.OutputTemplate,
		SpeedLimit:         opts.SpeedLimit,
		Progress:           opts.FileProgress,
		Events:             opts.Events,
		AutoInstall:        d.AutoInstall,
		ProxyURL:           opts.ProxyURL,
		WriteSubs:          opts.WriteSubs,
		SubLangs:           opts.SubLangs,
	}
}

// splitBatchURLs routes batch URLs: native-extractor hosts (and URLs that
// fail classification, so the error gets typed at the Dispatch boundary)
// take the slow full-Dispatch path; everything else takes the yt-dlp fast
// path. Order within each group is preserved.
func splitBatchURLs(urls []string) (fast, slow []string) {
	for _, u := range urls {
		site, err := Classify(u)
		if err != nil {
			slow = append(slow, u)
			continue
		}
		switch site {
		case SiteTwitter, SiteReddit, SiteInstagram, SiteAlbum:
			slow = append(slow, u)
		default:
			fast = append(fast, u)
		}
	}
	return fast, slow
}

// BatchDispatch reads URLs (one per line, blanks/# comments allowed) from
// `path` and downloads each in parallel using opts.Concurrency. It uses the
// same fast path as the playlist crawler: each URL is sent straight to yt-dlp.
// Non-yt-dlp-friendly URLs still go through the full Dispatch path so
// their custom extractors run.
func BatchDispatch(ctx context.Context, path string, opts Options) error {
	d := depsFor(opts.Deps)
	ctx = event.WithSink(ctx, opts.Events)
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open batch file: %w", err)
	}
	defer func() { _ = f.Close() }()

	var urls []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1024*1024), 16*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		urls = append(urls, line)
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("read batch file: %w", err)
	}
	if len(urls) == 0 {
		return fmt.Errorf("batch file %q contained no URLs", path)
	}
	narratef(ctx, kindInfo, reasonInfo, "", "", "[tansu] batch: %d URL(s) loaded from %s\n", len(urls), path)

	fast, slow := splitBatchURLs(urls)

	var firstErr error
	if len(fast) > 0 {
		if err := downloadVideoLinks(ctx, d, fast, opts); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	for _, u := range slow {
		if err := Dispatch(ctx, u, opts); err != nil {
			narratef(ctx, kindInfo, reasonInfo, "", fmt.Sprintf("failed: %s", u), "[tansu] %s: %v\n", u, err)
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

func dedupeLinks(links []string) []string {
	seen := make(map[string]struct{}, len(links))
	out := make([]string, 0, len(links))
	for _, link := range links {
		link = strings.TrimSpace(link)
		if link == "" {
			continue
		}
		if _, ok := seen[link]; ok {
			continue
		}
		seen[link] = struct{}{}
		out = append(out, link)
	}
	return out
}

func isPermanentYtdlpFailure(err error, stderr string) bool {
	if err == nil {
		return false
	}
	haystack := strings.ToLower(err.Error() + "\n" + stderr)
	permanentIndicators := []string{
		"http error 410: gone",
		"http error 404: not found",
		"requested format is not available",
		"unsupported url",
		"this video is unavailable",
		"video unavailable",
		"private video",
		"members-only",
	}
	for _, indicator := range permanentIndicators {
		if strings.Contains(haystack, indicator) {
			return true
		}
	}
	return false
}

// writeLinkCache persists a discovered link list under
// `<outDir>/_tansu_cache/<host>__<short-hash>.txt` so the user can reuse it
// later via `tansu download --batch <file>`. Returns the absolute path of the
// written file.
func writeLinkCache(outDir, sourceURL string, links []string) (string, error) {
	if outDir == "" {
		outDir = "downloads"
	}
	dir := filepath.Join(outDir, "_tansu_cache")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	host := "links"
	if u, err := url.Parse(sourceURL); err == nil && u.Host != "" {
		// Sanitize the whole host: ports and IPv6 brackets are not portable
		// filename characters.
		host = sanitizeFilename(strings.ReplaceAll(u.Host, ".", "_"))
		// Append a tail of the path to disambiguate multiple playlists per host.
		tail := strings.TrimRight(u.Path, "/")
		if i := strings.LastIndex(tail, "/"); i >= 0 {
			tail = tail[i+1:]
		}
		if tail != "" {
			host += "_" + sanitizeFilename(tail)
		}
	}
	sum := sha1.Sum([]byte(sourceURL))
	name := fmt.Sprintf("%s__%x.txt", host, sum[:4])
	full := filepath.Join(dir, name)

	header := fmt.Sprintf("# tansu link cache\n# source: %s\n# count:  %d\n", sourceURL, len(links))
	body := strings.Join(links, "\n") + "\n"
	if err := os.WriteFile(full, []byte(header+body), 0o644); err != nil {
		return "", err
	}
	abs, err := filepath.Abs(full)
	if err != nil {
		return full, nil
	}
	return abs, nil
}

// Kept local to avoid dragging in the extractor package.
func sanitizeFilename(s string) string {
	repl := strings.NewReplacer(
		"/", "_", "\\", "_", ":", "_", "*", "_", "?", "_",
		"\"", "_", "<", "_", ">", "_", "|", "_", "[", "_", "]", "_",
	)
	return repl.Replace(s)
}

// urlArchive is a thread-safe URL archive persisted to a plain-text file:
// file format (one entry per line):
//
//	ok:<url>        - successfully downloaded
//	perm-fail:<url> - permanently failed in this run (record only)
//
// Every line not matching these prefixes is treated as "ok:<line>" for
// compatibility with manually edited files or old formats.
const (
	archiveStatusOK       = "ok"
	archiveStatusPermFail = "perm-fail"
)

type urlArchive struct {
	mu     sync.Mutex
	status map[string]string
	f      *os.File
	w      *bufio.Writer
}

func openURLArchive(path string) (*urlArchive, error) {
	a := &urlArchive{status: make(map[string]string)}

	if data, err := os.ReadFile(path); err == nil {
		for _, raw := range strings.Split(string(data), "\n") {
			line := strings.TrimSpace(raw)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			u, st := archiveEntry(line)
			if u != "" {
				a.status[u] = st
			}
		}
	}

	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	a.f = f
	a.w = bufio.NewWriter(f)
	return a, nil
}

// Backward compatibility:
//   - bare URL lines are treated as successful downloads.
//   - perm-fail lines remain perm-fail (retryable by default).
func archiveEntry(line string) (string, string) {
	if strings.HasPrefix(line, archiveStatusOK+":") {
		return strings.TrimPrefix(line, archiveStatusOK+":"), archiveStatusOK
	}
	if strings.HasPrefix(line, archiveStatusPermFail+":") {
		u := strings.TrimPrefix(line, archiveStatusPermFail+":")
		return u, archiveStatusPermFail
	}
	if strings.HasPrefix(line, "http://") || strings.HasPrefix(line, "https://") {
		return line, archiveStatusOK
	}
	return "", ""
}

func (a *urlArchive) hasSuccessful(u string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.status[u] == archiveStatusOK
}

func (a *urlArchive) recordStatus(u, status string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.status[u] = status
	_, _ = fmt.Fprintf(a.w, "%s:%s\n", status, u)
	_ = a.w.Flush()
}

func (a *urlArchive) close() {
	a.mu.Lock()
	defer a.mu.Unlock()
	_ = a.w.Flush()
	_ = a.f.Close()
}
