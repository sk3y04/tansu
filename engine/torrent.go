package engine

import (
	"context"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"time"

	"github.com/sk3y04/provenance-engine/internal/transfer/bittorrent"
)

// Torrent inspection
// -----------------------------------------------------------------------------
//
// InspectTorrent answers "what is in this torrent?" without joining a job: it
// downloads no payload, takes no staging lock and writes nothing outside a
// private temporary directory. It is the read-only half of `provenance torrent`
// and the only half a UI should call before the user has chosen files.
//
// The public surface deliberately carries no raw client options: a caller can
// pick a discovery profile, name explicit peers for a private swarm, and bound
// the metadata wait. Everything else (trackers, DHT, PEX, port mapping, storage)
// stays on the engine's security-reviewed defaults.

// Errors a caller can distinguish without parsing strings.
var (
	// ErrTorrentSource rejects a source that is neither a magnet URI nor a
	// .torrent file path.
	ErrTorrentSource = errors.New("engine: unsupported torrent source")
	// ErrTorrentDiscovery rejects an unknown discovery profile. It is never
	// treated as a fallback to public.
	ErrTorrentDiscovery = errors.New("engine: unknown torrent discovery profile")
	// ErrTorrentPeers rejects a peer list that is too long or malformed.
	ErrTorrentPeers = errors.New("engine: invalid torrent peer list")
	// ErrTorrentFetchOptions rejects a fetch bound that cannot be honoured.
	ErrTorrentFetchOptions = errors.New("engine: invalid torrent fetch options")
)

// Torrent discovery profiles, mirrored from the CLI's --discovery vocabulary.
const (
	TorrentDiscoveryPublic  = "public"
	TorrentDiscoveryTracker = "tracker"
	TorrentDiscoveryDirect  = "direct"
)

const (
	// maxTorrentPeers bounds an explicit peer list. A private swarm needs a
	// handful of addresses; hundreds is a sign the caller meant something else.
	maxTorrentPeers = 16
	// defaultTorrentInspectTimeout matches the CLI's metadata wait.
	defaultTorrentInspectTimeout = 2 * time.Minute
	// maxTorrentInspectTimeout caps what a caller may request.
	maxTorrentInspectTimeout = 10 * time.Minute
	// defaultTorrentFetchTimeout bounds a payload transfer when the caller sets
	// no timeout. The client treats zero as "no deadline", so a caller that
	// forgets one would otherwise hold a job open indefinitely.
	defaultTorrentFetchTimeout = 30 * time.Minute
	// maxTorrentFetchTimeout caps what a caller may request for a fetch.
	maxTorrentFetchTimeout = 2 * time.Hour
)

// TorrentInspectOptions bounds an inspection.
type TorrentInspectOptions struct {
	// Discovery is one of TorrentDiscoveryPublic (default), Tracker or Direct.
	Discovery string
	// Peers are explicit "host:port" addresses, used by a private swarm. In the
	// Direct profile they are the only peer source.
	Peers []string
	// Timeout bounds the metadata exchange with a magnet. Zero uses two minutes.
	Timeout time.Duration
}

// TorrentFile is one selectable file inside a torrent. The path is
// slash-separated and relative to the torrent root, exactly as the CLI prints
// it, so a selection made in a UI is the same string `torrent fetch --select`
// expects.
type TorrentFile struct {
	Path      string `json:"path"`
	SizeBytes int64  `json:"sizeBytes"`
}

// TorrentInfo is metadata-only torrent information.
type TorrentInfo struct {
	Name       string        `json:"name"`
	InfoHash   string        `json:"infoHash"`
	Private    bool          `json:"private"`
	TotalBytes int64         `json:"totalBytes"`
	Files      []TorrentFile `json:"files"`
	// Source is the sanitised reference: a magnet carrying only the infohash,
	// never trackers or passkeys.
	Source string `json:"source"`
}

// InspectTorrent reads a torrent's file layout without downloading payload.
//
// A .torrent path is parsed in memory with no client; a magnet is resolved
// through a short-lived client whose storage is a private temporary directory
// that is removed before InspectTorrent returns.
func InspectTorrent(ctx context.Context, source string, opts TorrentInspectOptions) (TorrentInfo, error) {
	src, err := normalizeTorrentSource(source)
	if err != nil {
		return TorrentInfo{}, err
	}
	cfg, err := inspectConfig(opts)
	if err != nil {
		return TorrentInfo{}, err
	}

	info, err := bittorrent.Inspect(ctx, src, cfg)
	if err != nil {
		return TorrentInfo{}, err
	}

	out := TorrentInfo{
		Name:       info.Name,
		InfoHash:   info.InfoHash,
		Private:    info.Private,
		TotalBytes: info.TotalLength,
		Source:     info.Source,
		Files:      make([]TorrentFile, 0, len(info.Files)),
	}
	for _, file := range info.Files {
		out.Files = append(out.Files, TorrentFile{Path: file.Path, SizeBytes: file.Length})
	}
	return out, nil
}

// normalizeTorrentSource accepts the two source shapes the queue accepts and
// rejects everything else before any network work starts.
func normalizeTorrentSource(source string) (string, error) {
	src := strings.TrimSpace(source)
	if src == "" {
		return "", fmt.Errorf("%w: empty source", ErrTorrentSource)
	}
	lower := strings.ToLower(src)
	switch {
	case strings.HasPrefix(lower, "magnet:"):
		if !strings.Contains(lower, "urn:btih:") && !strings.Contains(lower, "urn:btmh:") {
			return "", fmt.Errorf("%w: magnet has no btih or btmh infohash", ErrTorrentSource)
		}
		return src, nil
	case strings.HasSuffix(lower, ".torrent"):
		if strings.ContainsRune(src, 0) {
			return "", fmt.Errorf("%w: path contains a NUL byte", ErrTorrentSource)
		}
		// A URL that merely ends in .torrent is not a local file; refusing it
		// here keeps a caller from expecting a download.
		if strings.Contains(src, "://") {
			return "", fmt.Errorf("%w: expected a local .torrent path, not a URL", ErrTorrentSource)
		}
		return src, nil
	default:
		return "", fmt.Errorf("%w: expected a magnet URI or a .torrent file", ErrTorrentSource)
	}
}

// inspectConfig validates the caller's bounds. Defaults are applied here rather
// than in the internal package so the public contract owns its own policy.
func inspectConfig(opts TorrentInspectOptions) (bittorrent.InspectConfig, error) {
	discovery := strings.TrimSpace(opts.Discovery)
	if discovery == "" {
		discovery = TorrentDiscoveryPublic
	}
	switch discovery {
	case TorrentDiscoveryPublic, TorrentDiscoveryTracker, TorrentDiscoveryDirect:
	default:
		return bittorrent.InspectConfig{}, fmt.Errorf("%w: %q", ErrTorrentDiscovery, opts.Discovery)
	}
	if len(opts.Peers) > maxTorrentPeers {
		return bittorrent.InspectConfig{}, fmt.Errorf("%w: at most %d addresses", ErrTorrentPeers, maxTorrentPeers)
	}
	peers := make([]string, 0, len(opts.Peers))
	for _, peer := range opts.Peers {
		host, port, err := net.SplitHostPort(strings.TrimSpace(peer))
		if err != nil || host == "" || port == "" {
			return bittorrent.InspectConfig{}, fmt.Errorf("%w: %q is not host:port", ErrTorrentPeers, peer)
		}
		peers = append(peers, strings.TrimSpace(peer))
	}

	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultTorrentInspectTimeout
	}
	if timeout > maxTorrentInspectTimeout {
		timeout = maxTorrentInspectTimeout
	}

	return bittorrent.InspectConfig{
		Peers:           peers,
		MetadataTimeout: timeout,
		Discovery:       bittorrent.Discovery(discovery),
	}, nil
}

// Torrent fetching
// -----------------------------------------------------------------------------
//
// FetchTorrent downloads exactly the selected files of one torrent into a
// staging directory the caller owns, and returns an asset for each one with its
// SHA-256 already computed. It is the payload half of `provenance torrent fetch`:
// the caller supplies the destination, the source and the selection, and nothing
// else.

// maxTorrentSelection bounds how many files one fetch may select.
const maxTorrentSelection = 500

// Errors a caller can distinguish without parsing strings.
var (
	// ErrTorrentSelection rejects an empty, oversized or unsafe selection.
	ErrTorrentSelection = errors.New("engine: invalid torrent selection")
	// ErrTorrentStaging rejects a staging directory that is empty or relative.
	ErrTorrentStaging = errors.New("engine: torrent staging directory must be absolute")
)

// TorrentFetchOptions bounds a fetch.
type TorrentFetchOptions struct {
	// Selection lists the exact torrent-relative paths to download. It is
	// required: there is no "download everything" switch.
	Selection []string
	// Discovery, Peers and Timeout behave as in TorrentInspectOptions.
	Discovery string
	Peers     []string
	Timeout   time.Duration
	// MaxBytes rejects a selection larger than this before any payload is read.
	MaxBytes int64
}

// TorrentAsset is one verified file produced by a fetch. Path is relative to the
// staging directory the caller supplied.
type TorrentAsset struct {
	Path      string `json:"path"`
	SizeBytes int64  `json:"sizeBytes"`
	SHA256    string `json:"sha256"`
}

// TorrentFetchResult is the outcome of a successful fetch.
type TorrentFetchResult struct {
	InfoHash   string         `json:"infoHash"`
	Assets     []TorrentAsset `json:"assets"`
	TotalBytes int64          `json:"totalBytes"`
	Warnings   []string       `json:"warnings,omitempty"`
}

// FetchTorrent downloads the selected files into stagingDir.
//
// The staging directory is the caller's: it must be absolute and it is the root
// every returned asset path is relative to. The client's payload, piece database
// and capture workspace live inside it, so one fetch owns one directory.
func FetchTorrent(ctx context.Context, stagingDir, source string, opts TorrentFetchOptions) (TorrentFetchResult, error) {
	if !filepath.IsAbs(stagingDir) {
		return TorrentFetchResult{}, fmt.Errorf("%w: %q", ErrTorrentStaging, stagingDir)
	}
	src, err := normalizeTorrentSource(source)
	if err != nil {
		return TorrentFetchResult{}, err
	}
	selection, err := normalizeTorrentSelection(opts.Selection)
	if err != nil {
		return TorrentFetchResult{}, err
	}
	// The metadata wait keeps its own (inspection) bounds; the payload transfer has
	// its own, wider ones. Passing the caller's fetch timeout through the
	// inspection validator would have rejected anything over ten minutes.
	cfg, err := inspectConfig(TorrentInspectOptions{
		Discovery: opts.Discovery,
		Peers:     opts.Peers,
	})
	if err != nil {
		return TorrentFetchResult{}, err
	}
	fetchTimeout, err := normalizeFetchTimeout(opts.Timeout)
	if err != nil {
		return TorrentFetchResult{}, err
	}

	capture, err := bittorrent.FetchIsolated(ctx, bittorrent.Config{
		StagingDir:       stagingDir,
		Peers:            cfg.Peers,
		Discovery:        cfg.Discovery,
		MetadataTimeout:  cfg.MetadataTimeout,
		Timeout:          fetchTimeout,
		MaxSelectedBytes: opts.MaxBytes,
		// Never seed: an embedded caller stops at the capture, and a client that
		// kept uploading after the job finished would outlive the job's budget.
		KeepSeeding: false,
	}, src, selection)
	if err != nil {
		return TorrentFetchResult{}, err
	}

	out := TorrentFetchResult{
		InfoHash: capture.InfoHash,
		Warnings: capture.Warnings,
		Assets:   make([]TorrentAsset, 0, len(capture.Assets)),
	}
	for _, asset := range capture.Assets {
		out.Assets = append(out.Assets, TorrentAsset{
			Path:      asset.Path,
			SizeBytes: asset.Length,
			SHA256:    asset.SHA256,
		})
		out.TotalBytes += asset.Length
	}
	return out, nil
}

// normalizeTorrentSelection validates the exact-path selection. The paths are
// torrent-relative names, not filesystem paths: their only job is to match a
// metainfo entry, so the rules here are shape checks, not existence checks.
func normalizeTorrentSelection(selection []string) ([]string, error) {
	if len(selection) == 0 {
		return nil, fmt.Errorf("%w: a selection is required", ErrTorrentSelection)
	}
	if len(selection) > maxTorrentSelection {
		return nil, fmt.Errorf("%w: at most %d files", ErrTorrentSelection, maxTorrentSelection)
	}
	out := make([]string, 0, len(selection))
	seen := make(map[string]bool, len(selection))
	for _, raw := range selection {
		path := strings.TrimSpace(raw)
		if path == "" || len(path) > 4096 {
			return nil, fmt.Errorf("%w: empty or overlong entry", ErrTorrentSelection)
		}
		if strings.ContainsRune(path, 0) || strings.HasPrefix(path, "/") || strings.Contains(path, "\\") {
			return nil, fmt.Errorf("%w: %q is not a torrent-relative path", ErrTorrentSelection, path)
		}
		for _, part := range strings.Split(path, "/") {
			if part == "" || part == "." || part == ".." {
				return nil, fmt.Errorf("%w: %q is not a torrent-relative path", ErrTorrentSelection, path)
			}
		}
		if seen[path] {
			continue
		}
		seen[path] = true
		out = append(out, path)
	}
	return out, nil
}

// normalizeFetchTimeout applies the fetch's own bounds: a zero value gets the
// default, an overlong one is clamped, and a negative one is refused.
func normalizeFetchTimeout(timeout time.Duration) (time.Duration, error) {
	if timeout < 0 {
		return 0, fmt.Errorf("%w: negative timeout %s", ErrTorrentFetchOptions, timeout)
	}
	if timeout == 0 {
		return defaultTorrentFetchTimeout, nil
	}
	if timeout > maxTorrentFetchTimeout {
		return maxTorrentFetchTimeout, nil
	}
	return timeout, nil
}
