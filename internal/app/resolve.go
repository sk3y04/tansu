package app

import (
	"context"
	"strings"

	"github.com/sk3y04/tansu/engine"
)

// ResolveRequestDTO is the resolve preview payload.
type ResolveRequestDTO struct {
	URL          string `json:"url"`
	Limit        int    `json:"limit,omitempty"`
	Extractor    string `json:"extractor,omitempty"`
	IncludePosts bool   `json:"includePosts,omitempty"`
}

// ResolvedSourceDTO is the resolve preview response.
type ResolvedSourceDTO struct {
	URL       string           `json:"url"`
	Kind      string           `json:"kind"`
	Title     string           `json:"title,omitempty"`
	Extractor string           `json:"extractor,omitempty"`
	ItemCount int              `json:"itemCount"`
	Items     []map[string]any `json:"items"`
}

// ResolveSource runs a scan preview without downloading.
func (s *Service) ResolveSource(ctx context.Context, req ResolveRequestDTO) (ResolvedSourceDTO, error) {
	if s.engine == nil {
		return ResolvedSourceDTO{}, NewErrorStatus("internal", "no engine configured", 503)
	}
	rawURL := strings.TrimSpace(req.URL)
	if rawURL == "" {
		return ResolvedSourceDTO{}, NewError("validation", "url is required")
	}
	extractorID, err := NormalizeExtractor(req.Extractor)
	if err != nil {
		return ResolvedSourceDTO{}, err
	}
	if err := ValidateExtractorURL(extractorID, rawURL); err != nil {
		return ResolvedSourceDTO{}, err
	}
	limit := req.Limit
	if limit <= 0 {
		limit = engine.DefaultMaxItems
	}
	src, err := s.engine.Resolve(ctx, engine.ResolveRequest{
		URL:          rawURL,
		Limit:        limit,
		IncludePosts: req.IncludePosts,
	}, engine.NopSink())
	if err != nil {
		return ResolvedSourceDTO{}, err
	}
	items := make([]map[string]any, 0, len(src.Items))
	for _, it := range src.Items {
		entry := map[string]any{}
		if it.URL != "" {
			entry["url"] = it.URL
		}
		if it.Title != "" {
			entry["title"] = it.Title
		}
		if it.Author != "" {
			entry["author"] = it.Author
		}
		if it.ExternalID != "" {
			entry["externalId"] = it.ExternalID
		}
		if len(it.Media) > 0 {
			entry["mediaCount"] = len(it.Media)
		}
		items = append(items, entry)
	}
	return ResolvedSourceDTO{
		URL:       src.URL,
		Kind:      string(src.Kind),
		Title:     src.Title,
		Extractor: src.Extractor,
		ItemCount: len(src.Items),
		Items:     items,
	}, nil
}
