// Package externaltest is a compile-time consumer of the public engine facade.
//
// It exists to prove that an external Go module can import
// github.com/sk3y04/provenance-engine/engine using only exported identifiers.
// It is a library (not a command) so `go build ./...` leaves no binary behind,
// and it is only built, never executed by the test suite.
//
// Every exported facade surface is exercised here: the core Resolve/Download
// pair, and the Torrent, Vault, Encode, Soulseek and Subscriptions facades.
// A facade change that breaks an external consumer fails this build.
package externaltest

import (
	"context"

	"github.com/sk3y04/provenance-engine/engine"
)

// Resolve calls the facade through its exported API. The compiler verifies the
// external import; nothing here contacts a network.
func Resolve(ctx context.Context, eng *engine.Engine, rawURL string) (engine.Source, error) {
	return eng.Resolve(ctx, engine.ResolveRequest{
		URL:   rawURL,
		Limit: 10,
	}, engine.SinkFunc(func(context.Context, engine.Event) {}))
}

// Download calls the facade through its exported API.
func Download(ctx context.Context, eng *engine.Engine, rawURL string) (engine.Result, error) {
	return eng.Download(ctx, engine.DownloadRequest{URL: rawURL}, engine.NopSink())
}

// Kind reports the category of an engine error using only exported helpers.
func Kind(err error) engine.ErrorKind { return engine.ErrorKindOf(err) }

// Capabilities reads the read-only tool probe through the exported API. A hosted
// caller uses it for health checks; it has no side effects.
func Capabilities(ctx context.Context, eng *engine.Engine) []engine.ToolStatus {
	return eng.Capabilities(ctx)
}

// InspectTorrent lists a torrent's files without downloading payload.
func InspectTorrent(ctx context.Context, source string) (engine.TorrentInfo, error) {
	return engine.InspectTorrent(ctx, source, engine.TorrentInspectOptions{})
}

// FetchTorrent downloads only the selected files of a torrent.
func FetchTorrent(ctx context.Context, staging, source string, selectPaths []string) (engine.TorrentFetchResult, error) {
	return engine.FetchTorrent(ctx, staging, source, engine.TorrentFetchOptions{Selection: selectPaths})
}

// VaultBrowse reads the vault overview.
func VaultBrowse(ctx context.Context, root string) (engine.VaultOverview, error) {
	return engine.VaultBrowse(ctx, root, 20)
}

// VaultSearch runs full-text search against the vault.
func VaultSearch(ctx context.Context, root, query string) ([]engine.VaultCapture, error) {
	return engine.VaultSearch(ctx, root, query, 20)
}

// EncodeCapabilities reports the transcode backends available.
func EncodeCapabilities(ctx context.Context) (engine.EncodeBackends, error) {
	return engine.EncodeCapabilities(ctx)
}

// Encode transcodes a local file with a progress callback.
func Encode(ctx context.Context, req engine.EncodeRequest, opts engine.EncodeOptions, progress func(engine.EncodeProgress)) (engine.EncodeResult, error) {
	return engine.Encode(ctx, req, opts, progress)
}

// SoulseekHealth probes the external slskd with a loaded profile.
func SoulseekHealth(ctx context.Context, profilePath string) (engine.SoulseekStatus, error) {
	profile, err := engine.LoadSoulseekProfile(profilePath)
	if err != nil {
		return engine.SoulseekStatus{}, err
	}
	return engine.CheckSoulseek(ctx, profile)
}

// SoulseekLookup searches the external slskd.
func SoulseekLookup(ctx context.Context, profilePath, query string) (engine.SoulseekResults, error) {
	profile, err := engine.LoadSoulseekProfile(profilePath)
	if err != nil {
		return engine.SoulseekResults{}, err
	}
	return engine.SoulseekSearch(ctx, profile, engine.SoulseekQuery{Text: query})
}

// SoulseekBatch enqueues a durable download batch.
func SoulseekBatch(ctx context.Context, profilePath string, req engine.SoulseekEnqueueRequest) (engine.SoulseekJob, error) {
	profile, err := engine.LoadSoulseekProfile(profilePath)
	if err != nil {
		return engine.SoulseekJob{}, err
	}
	return engine.SoulseekEnqueue(ctx, profile, req)
}

// SoulseekState reads the durable job history and polls the external slskd.
func SoulseekState(ctx context.Context, profilePath, jobRoot string) ([]engine.SoulseekJob, error) {
	profile, err := engine.LoadSoulseekProfile(profilePath)
	if err != nil {
		return nil, err
	}
	return engine.SoulseekPoll(ctx, profile, jobRoot)
}

// SoulseekHistory lists recorded jobs without contacting slskd.
func SoulseekHistory(jobRoot string) ([]engine.SoulseekJob, error) {
	return engine.SoulseekJobs(jobRoot)
}

// SoulseekCancel cancels one durable job.
func SoulseekCancel(ctx context.Context, profilePath, jobRoot, jobID string) (engine.SoulseekJob, error) {
	profile, err := engine.LoadSoulseekProfile(profilePath)
	if err != nil {
		return engine.SoulseekJob{}, err
	}
	return engine.SoulseekCancel(ctx, profile, jobRoot, jobID)
}

// SoulseekImport imports completed jobs into a root.
func SoulseekImport(ctx context.Context, profilePath, jobRoot, importRoot string, cleanup bool) ([]engine.SoulseekJob, error) {
	profile, err := engine.LoadSoulseekProfile(profilePath)
	if err != nil {
		return nil, err
	}
	return engine.SoulseekIngest(ctx, profile, jobRoot, importRoot, cleanup)
}

// DefaultProfilePath reports the conventional profile location.
func DefaultProfilePath() (string, error) { return engine.DefaultSoulseekProfilePath() }

// Subscriptions reads the collection and watch summaries.
func Subscriptions(ctx context.Context) ([]engine.CollectionSummary, []engine.WatchSummary, error) {
	cols, err := engine.Collections(ctx)
	if err != nil {
		return nil, nil, err
	}
	watches, err := engine.Watches(ctx)
	if err != nil {
		return nil, nil, err
	}
	return cols, watches, nil
}
