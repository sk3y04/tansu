// Package config holds the serializable download configuration shared across
// the dispatcher, session, watch, and history packages.
package config

import "github.com/sk3y04/tansu/internal/manifest"

// Config is the serializable download configuration shared across packages.
type Config struct {
	OutputDir          string                 `json:"output_dir"`
	Extractor          string                 `json:"extractor,omitempty"`
	CookiesFile        string                 `json:"cookies_file,omitempty"`
	Concurrency        int                    `json:"concurrency"`
	Quality            string                 `json:"quality"`
	AudioOnly          bool                   `json:"audio_only"`
	NoArchive          bool                   `json:"no_archive"`
	Filter             manifest.FilterOptions `json:"filter,omitempty"`
	PostLimit          int                    `json:"post_limit,omitempty"`
	IncludePosts       bool                   `json:"include_posts,omitempty"`
	IncludeComments    bool                   `json:"include_comments,omitempty"`
	CommentLimit       int                    `json:"comment_limit,omitempty"`
	CookiesFromBrowser string                 `json:"cookies_from_browser,omitempty"`
	OutputLayout       string                 `json:"output_layout,omitempty"`
	OutputTemplate     string                 `json:"output_template,omitempty"`
	SpeedLimit         int64                  `json:"speed_limit,omitempty"`
	ChromePath         string                 `json:"chrome_path,omitempty"`
	// ProxyURL routes native HTTP downloads and yt-dlp through an explicit
	// proxy (for example http://127.0.0.1:8080). Empty keeps the default:
	// HTTP_PROXY/HTTPS_PROXY environment variables. Setting it also lifts the
	// private-network guards, because an operator who configures a proxy has
	// declared local and internal destinations intentional.
	ProxyURL string `json:"proxy_url,omitempty"`
	// WriteSubs asks yt-dlp to download subtitle sidecars alongside the media.
	WriteSubs bool `json:"write_subs,omitempty"`
	// SubLangs is the optional comma-separated subtitle language selection
	// (yt-dlp --sub-langs syntax); empty means every available language.
	SubLangs string `json:"sub_langs,omitempty"`
	// RetryAttempts bounds one dispatched URL: how many times a transient
	// failure is retried before the error surfaces. Zero keeps the product
	// default (3 attempts, matching the batch pool); one disables retrying;
	// values above that retry Temporary, RateLimited and uncategorized
	// failures with doubling backoff. Permanent, Validation, UnsupportedSource
	// and cancellation never retry.
	RetryAttempts int `json:"retry_attempts,omitempty"`
	// OnSuccess is an operator command run after each successfully dispatched
	// URL (never for dry runs, never blocking the run's outcome). It executes
	// through the system shell with TANSU_URL, TANSU_OUTPUT_DIR and
	// TANSU_SITE added to the environment.
	OnSuccess string `json:"on_success,omitempty"`
}

// CaptureOptionsFromConfig projects Config onto the capture manifest options.
func CaptureOptionsFromConfig(cfg Config) manifest.CaptureOptions {
	return manifest.CaptureOptions{
		OutputDir:          cfg.OutputDir,
		Concurrency:        cfg.Concurrency,
		Quality:            cfg.Quality,
		AudioOnly:          cfg.AudioOnly,
		IncludePosts:       cfg.IncludePosts,
		CookiesFile:        cfg.CookiesFile,
		CookiesFromBrowser: cfg.CookiesFromBrowser,
		OutputLayout:       cfg.OutputLayout,
		OutputTemplate:     cfg.OutputTemplate,
		Limit:              cfg.PostLimit,
		IncludeComments:    cfg.IncludeComments,
		CommentLimit:       cfg.CommentLimit,
	}
}
