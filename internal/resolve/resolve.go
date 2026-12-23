// Package resolve defines the shared result types that all extractors map into.
// These are used by scan --json and will later feed collection and archive pipelines.
package resolve

import (
	"encoding/json"
	"time"
)

// SourceKind describes how a source expands into items.
type SourceKind string

// Source kinds reported on Source.Kind.
const (
	KindFeed     SourceKind = "feed"
	KindSingle   SourceKind = "single"
	KindPlaylist SourceKind = "playlist"
)

// Source is a resolved input URL and the items discovered from it.
type Source struct {
	URL          string     `json:"url"`
	CanonicalURL string     `json:"canonical_url"`
	Kind         SourceKind `json:"kind"`
	Extractor    string     `json:"extractor"`
	Title        string     `json:"title,omitempty"`
	Author       string     `json:"author,omitempty"`
	Items        []Item     `json:"items"`
}

// Item is one media or text item discovered from a source.
type Item struct {
	ExternalID  string          `json:"external_id"`
	URL         string          `json:"url"`
	Title       string          `json:"title,omitempty"`
	Author      string          `json:"author,omitempty"`
	PublishedAt *time.Time      `json:"published_at,omitempty"`
	Media       []MediaAsset    `json:"media,omitempty"`
	Text        *TextContent    `json:"text,omitempty"`
	RawMetadata json.RawMessage `json:"raw_metadata,omitempty"`
}

// MediaAsset describes one downloadable media file for an item.
type MediaAsset struct {
	URL       string    `json:"url"`
	Filename  string    `json:"filename,omitempty"`
	Extension string    `json:"extension,omitempty"`
	Size      int64     `json:"size,omitempty"`
	Kind      MediaKind `json:"kind,omitempty"`
}

// MediaKind classifies a media asset.
type MediaKind string

// Media kinds reported on MediaAsset.Kind.
const (
	MediaImage MediaKind = "image"
	MediaVideo MediaKind = "video"
	MediaAudio MediaKind = "audio"
)

// TextContent holds text content associated with an item.
type TextContent struct {
	Body   string     `json:"body"`
	Format TextFormat `json:"format"`
}

// TextFormat identifies the format of a TextContent body.
type TextFormat string

// Text formats reported on TextContent.Format.
const (
	FormatPlain    TextFormat = "plain"
	FormatMarkdown TextFormat = "markdown"
	FormatHTML     TextFormat = "html"
)

// NewSource returns a Source, defaulting canonicalURL to url when empty.
func NewSource(url, canonicalURL string, kind SourceKind, extractor string) Source {
	if canonicalURL == "" {
		canonicalURL = url
	}
	return Source{
		URL:          url,
		CanonicalURL: canonicalURL,
		Kind:         kind,
		Extractor:    extractor,
	}
}

// NewItem returns an Item with the given external ID and URL.
func NewItem(externalID, url string) Item {
	return Item{
		ExternalID: externalID,
		URL:        url,
	}
}

// NewMediaAsset returns a MediaAsset with the given URL and kind.
func NewMediaAsset(url string, kind MediaKind) MediaAsset {
	return MediaAsset{
		URL:  url,
		Kind: kind,
	}
}

// NewTextContent returns a TextContent with the given body and format.
func NewTextContent(body string, format TextFormat) *TextContent {
	return &TextContent{Body: body, Format: format}
}
