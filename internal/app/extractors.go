package app

import (
	"fmt"
	"strings"

	"github.com/sk3y04/tansu/internal/extractor"
)

// Supported capture extractor identifiers. The general extractor preserves
// the URL-routed capture path (native extractors where supported, yt-dlp for
// everything else); the remaining identifiers select a native extractor.
const (
	ExtractorGeneral   = "general"
	ExtractorTwitter   = "twitter"
	ExtractorReddit    = "reddit"
	ExtractorInstagram = "instagram"
	ExtractorAlbum     = "album"
)

// ExtractorOptionChoiceDTO is one choice of a select extractor option.
type ExtractorOptionChoiceDTO struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// ExtractorOptionDTO describes an option accepted by a specific extractor.
// Key matches the request field name so clients can bind and submit options
// generically.
type ExtractorOptionDTO struct {
	Key         string                     `json:"key"`
	Label       string                     `json:"label"`
	Type        string                     `json:"type"`
	Help        string                     `json:"help,omitempty"`
	Placeholder string                     `json:"placeholder,omitempty"`
	Min         int                        `json:"min,omitempty"`
	Max         int                        `json:"max,omitempty"`
	Choices     []ExtractorOptionChoiceDTO `json:"choices,omitempty"`
}

// ExtractorDTO describes one selectable capture extractor: its URL forms,
// authentication requirements, required tools, and available options.
type ExtractorDTO struct {
	ID                string               `json:"id"`
	Label             string               `json:"label"`
	Summary           string               `json:"summary"`
	Description       string               `json:"description"`
	URLPlaceholder    string               `json:"urlPlaceholder"`
	URLHelp           string               `json:"urlHelp,omitempty"`
	URLExamples       []string             `json:"urlExamples,omitempty"`
	CookieRequirement string               `json:"cookieRequirement"`
	CookieDomains     []string             `json:"cookieDomains,omitempty"`
	CookieNames       []string             `json:"cookieNames,omitempty"`
	CookieHint        string               `json:"cookieHint,omitempty"`
	RequiredTools     []string             `json:"requiredTools,omitempty"`
	Options           []ExtractorOptionDTO `json:"options"`
}

// ExtractorListDTO is the extractor catalog response.
type ExtractorListDTO struct {
	Extractors []ExtractorDTO `json:"extractors"`
}

// ExtractorList returns the selectable capture extractors and their available
// options. The catalog is static metadata; live cookie and tool readiness is
// reported by the cookies and capabilities endpoints.
func ExtractorList() ExtractorListDTO {
	generalOptions := []ExtractorOptionDTO{
		{
			Key:   "quality",
			Label: "Quality",
			Type:  "select",
			Help:  "Target video quality for yt-dlp captures.",
			Choices: []ExtractorOptionChoiceDTO{
				{Value: "", Label: "Default"},
				{Value: "best", Label: "Best"},
				{Value: "1080", Label: "1080p"},
				{Value: "720", Label: "720p"},
				{Value: "480", Label: "480p"},
			},
		},
		{
			Key:         "maxItems",
			Label:       "Max items",
			Type:        "number",
			Min:         1,
			Placeholder: "default",
			Help:        "Item ceiling for playlists and profiles.",
		},
		{
			Key:   "audioOnly",
			Label: "Audio only",
			Type:  "boolean",
			Help:  "Extract audio as MP3 instead of video (requires ffmpeg).",
		},
	}
	limitOption := func(label, help string) ExtractorOptionDTO {
		return ExtractorOptionDTO{
			Key:         "maxItems",
			Label:       label,
			Type:        "number",
			Min:         1,
			Placeholder: "default",
			Help:        help,
		}
	}
	includePostsOption := func(label, help string) ExtractorOptionDTO {
		return ExtractorOptionDTO{
			Key:   "includePosts",
			Label: label,
			Type:  "boolean",
			Help:  help,
		}
	}
	return ExtractorListDTO{Extractors: []ExtractorDTO{
		{
			ID:                ExtractorGeneral,
			Label:             "General",
			Summary:           "yt-dlp + native routing",
			Description:       "General capture for any supported site. X, Reddit, Instagram and album URLs use their native extractors; everything else uses yt-dlp.",
			URLPlaceholder:    "https://... (any supported site)",
			URLHelp:           "Auto-selects the best extractor for the URL; yt-dlp handles the long tail of sites.",
			URLExamples:       []string{"https://www.youtube.com/watch?v=...", "https://vimeo.com/...", "https://x.com/user"},
			CookieRequirement: "none",
			RequiredTools:     []string{"yt-dlp"},
			Options:           generalOptions,
		},
		{
			ID:                ExtractorTwitter,
			Label:             "X / Twitter",
			Summary:           "Profiles, posts, hashtags",
			Description:       "Native GraphQL extractor for X profiles, hashtag media search and single posts.",
			URLPlaceholder:    "https://x.com/user or #hashtag",
			URLHelp:           "Accepts x.com/twitter.com profile URLs, post/status URLs, hashtag URLs, or #tag and x:#tag forms.",
			URLExamples:       []string{"https://x.com/user", "https://x.com/user/status/1234567890", "#golang"},
			CookieRequirement: "required",
			CookieDomains:     []string{"x.com", "twitter.com"},
			CookieNames:       []string{"auth_token", "ct0"},
			CookieHint:        "Requires an authenticated X session (auth_token and ct0 cookies).",
			Options: []ExtractorOptionDTO{
				limitOption("Post limit", "Stop after this many posts. Blank uses the server default."),
				includePostsOption("Save post text", "Write each post's text and metadata as markdown alongside its media."),
			},
		},
		{
			ID:                ExtractorReddit,
			Label:             "Reddit",
			Summary:           "Subreddits and user profiles",
			Description:       "Native Reddit JSON extractor with an HTML fallback when Reddit blocks cookie-authenticated requests.",
			URLPlaceholder:    "https://www.reddit.com/r/subreddit",
			URLHelp:           "Accepts subreddit URLs (/r/name) and user profile URLs (/user/name).",
			URLExamples:       []string{"https://www.reddit.com/r/wallpapers", "https://www.reddit.com/user/username"},
			CookieRequirement: "optional",
			CookieDomains:     []string{"reddit.com"},
			CookieHint:        "Cookies are optional but improve access when Reddit returns a network-security block.",
			Options: []ExtractorOptionDTO{
				limitOption("Post limit", "Stop after this many posts. Blank uses the server default."),
				includePostsOption("Save post text", "Write each post's title, text, and metadata as markdown alongside its media."),
			},
		},
		{
			ID:                ExtractorInstagram,
			Label:             "Instagram",
			Summary:           "Profiles, posts, reels, stories",
			Description:       "Native Instagram REST extractor for profiles, posts, reels, stories and story highlights.",
			URLPlaceholder:    "https://www.instagram.com/username/",
			URLHelp:           "Accepts profiles, posts (/p/...), reels (/reel/...), stories and story highlights.",
			URLExamples:       []string{"https://www.instagram.com/username/", "https://www.instagram.com/p/SHORTCODE/"},
			CookieRequirement: "required",
			CookieDomains:     []string{"instagram.com"},
			CookieNames:       []string{"sessionid"},
			CookieHint:        "Requires an authenticated Instagram session (sessionid cookie).",
			Options: []ExtractorOptionDTO{
				limitOption("Post limit", "Stop after this many posts. Blank uses the server default."),
				includePostsOption("Save captions", "Write each post's caption and metadata as markdown alongside its media."),
			},
		},
		{
			ID:                ExtractorAlbum,
			Label:             "Album",
			Summary:           "Album pages and listings",
			Description:       "Native extractor for supported album pages, per-file pages and index listings that link to albums.",
			URLPlaceholder:    "https://.../a/<id>",
			URLHelp:           "Accepts album pages (/a/<id>), per-file pages, or an index listing that links to albums.",
			URLExamples:       []string{"https://.../a/<id>"},
			CookieRequirement: "none",
			Options: []ExtractorOptionDTO{
				limitOption("File limit", "Stop after this many files. Blank uses the server default."),
			},
		},
	}}
}

// NormalizeExtractor maps request aliases onto a canonical extractor ID.
func NormalizeExtractor(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "auto", ExtractorGeneral, "yt-dlp", "ytdlp":
		return ExtractorGeneral, nil
	case ExtractorTwitter, "x":
		return ExtractorTwitter, nil
	case ExtractorReddit:
		return ExtractorReddit, nil
	case ExtractorInstagram, "ig":
		return ExtractorInstagram, nil
	case ExtractorAlbum:
		return ExtractorAlbum, nil
	default:
		return "", NewError("validation", fmt.Sprintf("unknown extractor %q (want general, twitter, reddit, instagram or album)", raw))
	}
}

// ValidateExtractorURL checks that rawURL is supported by the selected
// extractor so a mismatch fails synchronously instead of becoming a failed
// job. The general extractor accepts every URL (the engine validates it).
func ValidateExtractorURL(extractorID, rawURL string) error {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return NewError("validation", "url is required")
	}
	switch extractorID {
	case ExtractorGeneral:
		return nil
	case ExtractorTwitter:
		if _, err := extractor.ParseTwSource(rawURL); err != nil {
			return NewError("validation", "X/Twitter extractor: "+err.Error())
		}
	case ExtractorReddit:
		if _, err := extractor.ParseRdURL(rawURL); err != nil {
			return NewError("validation", "Reddit extractor: "+err.Error())
		}
	case ExtractorInstagram:
		if _, err := extractor.ParseIgURL(rawURL); err != nil {
			return NewError("validation", "Instagram extractor: "+err.Error())
		}
	case ExtractorAlbum:
		if !extractor.IsAlbumURL(rawURL) {
			return NewError("validation", "Album extractor: unsupported album or index URL")
		}
	default:
		return NewError("validation", "unknown extractor: "+extractorID)
	}
	return nil
}
