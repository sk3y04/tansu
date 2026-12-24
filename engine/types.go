package engine

import "time"

// Defaults applied by New when a Config field is left at its zero value.
const (
	// DefaultQuality is the video quality used when Config.Quality is empty.
	DefaultQuality = "best"
	// DefaultConcurrency is the parallel download count used when
	// Config.Concurrency is below 1.
	DefaultConcurrency = 4
	// DefaultMaxItems bounds a request when neither the request nor Config
	// set a positive limit.
	DefaultMaxItems = 1000
)

// Config configures an Engine. New fills documented zero values with safe
// defaults; WorkDir is required.
type Config struct {
	// WorkDir is the required scratch/output root for downloaded artifacts.
	// A hosted caller should use a fresh, dedicated directory per operation.
	WorkDir string

	// CookiesFile is an optional path to a Netscape-format cookies file or a
	// directory of per-site cookie files. Directory files may have any name;
	// site/domain scopes are inferred from filenames (reddit.txt,
	// instagram-cookies.txt, ...) or a "# tansu-site:" header comment.
	CookiesFile string
	// CookiesFromBrowser asks the extractor to load cookies from an installed
	// browser (for example "chrome" or "firefox").
	CookiesFromBrowser string

	// Quality is one of "best", "1080", "720", or "480". Empty defaults to
	// DefaultQuality.
	Quality string
	// AudioOnly extracts audio instead of video and requires ffmpeg.
	AudioOnly bool

	// Concurrency bounds parallel downloads. Values below 1 default to
	// DefaultConcurrency.
	Concurrency int
	// SpeedLimit caps download speed in bytes per second; 0 is unlimited.
	SpeedLimit int64

	// MaxItems is the hard upper bound applied to a request's Limit. Values
	// below 1 default to DefaultMaxItems. Hosted callers must set an explicit
	// policy-appropriate bound.
	MaxItems int

	// Timeout, when positive, bounds each Resolve and Download call.
	Timeout time.Duration

	// NoArchive disables the engine's own URL archive.
	NoArchive bool

	// OutputLayout selects an output layout preset: "" (default), "flat",
	// "site", "creator", or "date".
	OutputLayout string

	// ChromePath optionally overrides the Chrome/Chromium executable used by
	// the browser fallback.
	ChromePath string

	// ProxyURL routes native HTTP downloads and yt-dlp through an explicit
	// proxy (for example "http://127.0.0.1:8080"). Empty keeps the default
	// HTTP_PROXY/HTTPS_PROXY environment behavior. Setting it also lifts the
	// private-network guards for that operation, because a caller who
	// configures a proxy has declared local and internal destinations
	// intentional. An unparseable or relative value is rejected by New.
	ProxyURL string

	// WriteSubs asks yt-dlp to download subtitle sidecars alongside the media.
	WriteSubs bool

	// SubLangs is the optional comma-separated subtitle language selection
	// (yt-dlp --sub-langs syntax); empty means every available language.
	SubLangs string

	// RetryAttempts bounds one dispatched URL: how many times a transient
	// failure is retried before the error surfaces. Zero keeps the product
	// default (3 attempts, matching the batch pool); one disables retrying;
	// values above that retry Temporary, RateLimited and uncategorized
	// failures with doubling backoff. Permanent, Validation, UnsupportedSource
	// and cancellation never retry.
	RetryAttempts int

	// OnSuccess is an operator command run after each successfully dispatched
	// operation (never for dry runs, never blocking the operation's outcome).
	// It executes through the system shell with TANSU_URL,
	// TANSU_OUTPUT_DIR and TANSU_SITE added to the environment.
	OnSuccess string

	// AutoInstall permits a missing tool to be downloaded into the local cache.
	// It is false by default so a hosted operation cannot mutate the filesystem;
	// the CLI keeps its historical auto-install behavior.
	AutoInstall bool

	// IsolatedWorkspace gives each operation its own subdirectory under WorkDir.
	// A long-lived agent or worker running concurrent jobs on one Engine must set
	// it (or use one Engine per job): two concurrent jobs sharing one work
	// directory cannot otherwise be separated, and an operation would report
	// files created by another job. It is left false for single-job CLI use,
	// where outputs land directly in WorkDir.
	IsolatedWorkspace bool

	// DisableHistory suppresses the CLI history entry a Download otherwise
	// appends to ~/.cache/tansu/history.json (or TANSU_HISTORY_FILE).
	// The history file records the CLI user's own runs, so an embedded caller
	// acting on that user's behalf (the desktop shell, a hosted worker) must set
	// this rather than pollute it. The zero value keeps the documented CLI
	// behavior for every existing caller.
	DisableHistory bool
}

// ToolStatus is the read-only result of probing one external tool.
type ToolStatus struct {
	Name      string
	Required  bool
	Available bool
	Path      string
}

// FilterOptions narrows which items an operation considers.
type FilterOptions struct {
	IncludeExt  []string
	ExcludeExt  []string
	MinSize     int64
	MaxSize     int64
	TitleMatch  string
	TitleReject string
}

// SourceKind classifies a resolved source.
type SourceKind string

// SourceKind values classify a resolved source.
const (
	SourceFeed     SourceKind = "feed"
	SourceSingle   SourceKind = "single"
	SourcePlaylist SourceKind = "playlist"
)

// MediaKind classifies a media asset.
type MediaKind string

// MediaKind values classify a media asset.
const (
	MediaImage MediaKind = "image"
	MediaVideo MediaKind = "video"
	MediaAudio MediaKind = "audio"
)

// TextFormat identifies how TextContent.Body is encoded.
type TextFormat string

// TextFormat values identify how TextContent.Body is encoded.
const (
	TextPlain    TextFormat = "plain"
	TextMarkdown TextFormat = "markdown"
	TextHTML     TextFormat = "html"
)

// MediaAsset is a downloadable media file referenced by an Item.
type MediaAsset struct {
	URL       string
	Filename  string
	Extension string
	Size      int64
	Kind      MediaKind
}

// TextContent is optional post body text attached to an Item.
type TextContent struct {
	Body   string
	Format TextFormat
}

// Item is a single discovered post or media entry.
type Item struct {
	ExternalID  string
	URL         string
	Title       string
	Author      string
	PublishedAt *time.Time
	Media       []MediaAsset
	Text        *TextContent
}

// Source is a resolved source and its discovered items.
type Source struct {
	URL          string
	CanonicalURL string
	Kind         SourceKind
	Extractor    string
	Title        string
	Author       string
	Items        []Item
}

// Artifact is a file produced by Download. Path is absolute and refers to a
// file inside Config.WorkDir. A hosted caller should treat Path as engine-local
// and not expose it as a public identifier. ItemRef is best-effort: it is set
// only when the engine can associate the file with a resolved item.
type Artifact struct {
	Path     string
	Filename string
	Size     int64
	SHA256   string
	MIMEType string
	ItemRef  string
}

// Counts tallies an operation.
type Counts struct {
	Discovered int64
	Succeeded  int64
	Failed     int64
	Skipped    int64
}

// Result is the outcome of Download.
type Result struct {
	Source    Source
	Artifacts []Artifact
	Counts    Counts
	Warnings  []string
}

// ResolveRequest describes a Resolve operation.
type ResolveRequest struct {
	URL             string
	Limit           int
	Filter          FilterOptions
	IncludePosts    bool
	IncludeComments bool
	CommentLimit    int
}

// DownloadRequest describes a Download operation.
type DownloadRequest struct {
	URL             string
	Limit           int
	Filter          FilterOptions
	IncludePosts    bool
	IncludeComments bool
	CommentLimit    int
}
