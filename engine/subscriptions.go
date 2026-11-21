package engine

import (
	"context"
	"time"

	"github.com/sk3y04/provenance-engine/internal/collection"
	"github.com/sk3y04/provenance-engine/internal/watch"
)

// Subscriptions
// -----------------------------------------------------------------------------
//
// Collections and watch subscriptions are the CLI's own recurring sources. Each
// entry stores the output directory it was added with, and syncing or running one
// downloads straight into that directory under a file lock — it does not go
// through a job, a folder approval, or any destination the caller could check.
//
// So this facade only reads: an embedded caller can show what is configured and
// when it last ran, but it cannot start a sync that would write outside the
// folders it is allowed to touch. Running them stays a CLI action.

// SubscriptionRun is the last recorded run of a source.
type SubscriptionRun struct {
	At         time.Time `json:"at"`
	DurationMS int64     `json:"durationMs,omitempty"`
	// Status is empty for collections, and slskd-style words ("ok", "failed",
	// "interrupted") for watch subscriptions.
	Status string `json:"status,omitempty"`
}

// CollectionSummary is one configured collection feed.
type CollectionSummary struct {
	Name    string          `json:"name"`
	URL     string          `json:"url"`
	Site    string          `json:"site,omitempty"`
	Seen    int             `json:"seen"`
	LastRun SubscriptionRun `json:"lastRun"`
	// Counts describes the last sync.
	Total   int `json:"total,omitempty"`
	New     int `json:"new,omitempty"`
	Skipped int `json:"skipped,omitempty"`
	Failed  int `json:"failed,omitempty"`
}

// WatchSummary is one configured watch subscription.
type WatchSummary struct {
	Name    string          `json:"name"`
	URL     string          `json:"url"`
	LastRun SubscriptionRun `json:"lastRun"`
}

// Collections lists the configured collection feeds and their last sync.
func Collections(ctx context.Context) ([]CollectionSummary, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	entries, err := collection.List()
	if err != nil {
		return nil, err
	}
	out := make([]CollectionSummary, 0, len(entries))
	for _, entry := range entries {
		summary := CollectionSummary{
			Name: entry.Name,
			URL:  entry.URL,
			Site: entry.Site,
			Seen: len(entry.SeenIDs),
		}
		if !entry.LastSync.IsZero() {
			summary.LastRun.At = entry.LastSync
		}
		if entry.LastResult != nil {
			summary.LastRun.At = entry.LastResult.At
			summary.Total = entry.LastResult.Total
			summary.New = entry.LastResult.New
			summary.Skipped = entry.LastResult.Skipped
			summary.Failed = entry.LastResult.Failed
		}
		out = append(out, summary)
	}
	return out, nil
}

// Watches lists the configured watch subscriptions and their last run.
func Watches(ctx context.Context) ([]WatchSummary, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	entries, err := watch.List()
	if err != nil {
		return nil, err
	}
	out := make([]WatchSummary, 0, len(entries))
	for _, entry := range entries {
		summary := WatchSummary{
			Name: entry.Name,
			URL:  entry.URL,
			LastRun: SubscriptionRun{
				At:         entry.LastRunAt,
				DurationMS: entry.LastRunDuration.Milliseconds(),
				Status:     entry.LastRunStatus,
			},
		}
		out = append(out, summary)
	}
	return out, nil
}
