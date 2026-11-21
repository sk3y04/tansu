package engine

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/sk3y04/provenance-engine/internal/slskd"
)

// Soulseek
// -----------------------------------------------------------------------------
//
// Provenance talks to an external, unmodified slskd. It never stores Soulseek
// credentials of its own: the login, listen port, quotas and share list stay in
// slskd, and the only secret here is the slskd API key that an operator put in
// the connection profile.
//
// This facade is the read half — health and search. Enqueueing a download job,
// reconciling transfers and importing a capture need the durable job store and
// the capture pipeline, so they are not reachable from here yet.

// Errors a caller can distinguish without parsing strings.
var (
	// ErrSoulseekProfile rejects a connection profile: no scheme, no key.
	ErrSoulseekProfile = errors.New("engine: invalid soulseek profile")
	// ErrSoulseekQuery rejects an empty or overlong query.
	ErrSoulseekQuery = errors.New("engine: invalid soulseek query")
)

// Soulseek bounds.
const (
	// MaxSoulseekQueryLen bounds the search text.
	MaxSoulseekQueryLen = 256
	// MaxSoulseekResults bounds the ranked groups returned.
	MaxSoulseekResults = 500
	// MaxSoulseekIgnore bounds the peer blocklist.
	MaxSoulseekIgnore = 50
	// MinSoulseekTimeoutMS and MaxSoulseekTimeoutMS bound slskd's own timeout.
	MinSoulseekTimeoutMS = 1000
	MaxSoulseekTimeoutMS = 60000
)

// SoulseekProfile is the slskd connection profile. APIKey is a secret: it is
// never logged, never echoed in an error, and never serialized by this package.
type SoulseekProfile struct {
	// BaseURL is the slskd origin, e.g. "http://127.0.0.1:5030".
	BaseURL string
	// URLBase is an optional reverse-proxy prefix such as "/slskd".
	URLBase string
	// APIKey is sent as X-API-Key.
	APIKey string
	// InsecureSkipVerify relaxes TLS verification for a self-signed proxy.
	InsecureSkipVerify bool
	// Enabled mirrors the profile's own switch: a disabled profile renders
	// history but refuses live actions.
	Enabled bool
	// SlskdDownloadsRoot is slskd's own view of its download root; it is used for
	// diagnostics, never to open a file.
	SlskdDownloadsRoot string
	// DownloadsMount is that same root as this process sees it. Ingest reads
	// completed files from here.
	DownloadsMount string
	// PostImportCleanup deletes the staging copy after a verified import.
	PostImportCleanup bool
}

// LoadSoulseekProfile reads a slskd settings file and returns its connection
// profile.
//
// The file is the CLI's format. Reusing it is deliberate: the desktop must not
// become a second place where a secret lives, and an operator who configured
// slskd for the CLI gets the same profile in the app without copying a key.
func LoadSoulseekProfile(path string) (SoulseekProfile, error) {
	settings, err := slskd.LoadSettings(path)
	if err != nil {
		return SoulseekProfile{}, err
	}
	return SoulseekProfile{
		BaseURL:            settings.BaseURL,
		URLBase:            settings.URLBase,
		APIKey:             settings.APIKey,
		InsecureSkipVerify: settings.InsecureSkipVerify,
		Enabled:            settings.Enabled,
		SlskdDownloadsRoot: settings.SlskdDownloadsRoot,
		DownloadsMount:     settings.ProvenanceDownloadsMount,
		PostImportCleanup:  settings.PostImportCleanup,
	}, nil
}

// DefaultSoulseekProfilePath returns the CLI's default settings path.
func DefaultSoulseekProfilePath() (string, error) {
	return slskd.DefaultSettingsPath()
}

// SoulseekQuery is one search request.
type SoulseekQuery struct {
	// Text is the search string.
	Text string
	// TimeoutMS is slskd's own timeout in milliseconds (the binary's unit).
	TimeoutMS int
	// WallClock bounds the whole search regardless of peer responses.
	WallClock time.Duration
	// MinPeerSpeed drops peers slower than this, in bytes per second.
	MinPeerSpeed int
	// IgnorePeers drops these usernames entirely.
	IgnorePeers []string
	// MaxResults bounds the ranked groups returned; zero means all.
	MaxResults int
}

// SoulseekFile is one file in a peer's folder.
type SoulseekFile struct {
	Path      string `json:"path"`
	SizeBytes int64  `json:"sizeBytes"`
	Extension string `json:"extension,omitempty"`
	Bitrate   int    `json:"bitrate,omitempty"`
	Locked    bool   `json:"locked,omitempty"`
}

// SoulseekGroup is one peer's folder of matching files.
type SoulseekGroup struct {
	Username          string         `json:"username"`
	Directory         string         `json:"directory"`
	Files             []SoulseekFile `json:"files"`
	TotalBytes        int64          `json:"totalBytes"`
	UploadSpeed       int            `json:"uploadSpeed"`
	HasFreeUploadSlot bool           `json:"hasFreeUploadSlot"`
	QueueLength       int            `json:"queueLength"`
	LockedFiles       int            `json:"lockedFiles"`
	Score             float64        `json:"score"`
}

// SoulseekResults is the outcome of one search.
type SoulseekResults struct {
	SearchID        string          `json:"searchId"`
	Query           string          `json:"query"`
	DurationMS      int64           `json:"durationMs"`
	RawFileCount    int             `json:"rawFileCount"`
	LockedFileCount int             `json:"lockedFileCount"`
	Stopped         bool            `json:"stopped"`
	Groups          []SoulseekGroup `json:"groups"`
}

// SoulseekStatus is the four-state health report plus its advisories.
type SoulseekStatus struct {
	// State is HEALTHY, SLSKD_UNREACHABLE, AUTH_OR_CONFIG_ERROR or
	// SOULSEEK_DISCONNECTED.
	State string `json:"state"`
	// Version is slskd's reported version, when it answered.
	Version string `json:"version,omitempty"`
	// LiveActionsAllowed reports whether search and download may be offered.
	LiveActionsAllowed bool `json:"liveActionsAllowed"`
	// Warnings are non-blocking advisories.
	Warnings []string `json:"warnings,omitempty"`
}

// CheckSoulseek probes the slskd instance.
//
// An unreachable instance is a state, not an error: the caller still has to
// render whatever it knows locally.
func CheckSoulseek(ctx context.Context, profile SoulseekProfile) (SoulseekStatus, error) {
	client, err := soulseekClient(profile)
	if err != nil {
		return SoulseekStatus{}, err
	}
	health := slskd.CheckHealth(ctx, client, slskd.HealthPaths{})
	status := SoulseekStatus{
		State:              string(health.State),
		Version:            health.VersionRaw,
		LiveActionsAllowed: health.LiveActionsAllowed(),
		Warnings:           make([]string, 0, len(health.Warnings)),
	}
	for _, warning := range health.Warnings {
		status.Warnings = append(status.Warnings, warning.Code+": "+warning.Message)
	}
	return status, nil
}

// SoulseekSearch runs one search and returns the ranked peer folders.
//
// slskd allows a single concurrent search per instance, so this is serialized
// inside the engine: a second call waits rather than surfacing slskd's 429.
func SoulseekSearch(ctx context.Context, profile SoulseekProfile, query SoulseekQuery) (SoulseekResults, error) {
	client, err := soulseekClient(profile)
	if err != nil {
		return SoulseekResults{}, err
	}
	text, err := normalizeSoulseekQuery(query)
	if err != nil {
		return SoulseekResults{}, err
	}
	coordinator := slskd.NewSearchCoordinator(client)
	defer func() {
		// Deferred deletes may outlive the result; wait so a short-lived process
		// does not leave orphaned searches in slskd.
		_ = coordinator.WaitCleanup(ctx)
	}()

	result, err := coordinator.Search(ctx, slskd.SearchOptions{
		Query:                  text,
		TimeoutMS:              query.TimeoutMS,
		WallClock:              query.WallClock,
		MinimumPeerUploadSpeed: query.MinPeerSpeed,
		IgnoredPeers:           query.IgnorePeers,
		MaxResults:             query.MaxResults,
	})
	if err != nil {
		return SoulseekResults{}, err
	}

	out := SoulseekResults{
		SearchID:        result.SearchID,
		Query:           result.Query,
		DurationMS:      result.Duration.Milliseconds(),
		RawFileCount:    result.RawFileCount,
		LockedFileCount: result.LockedFileCount,
		Stopped:         result.Stopped,
		Groups:          make([]SoulseekGroup, 0, len(result.Groups)),
	}
	for _, group := range result.Groups {
		mapped := SoulseekGroup{
			Username:          group.Username,
			Directory:         group.Directory,
			TotalBytes:        group.TotalBytes,
			UploadSpeed:       group.UploadSpeed,
			HasFreeUploadSlot: group.HasFreeUploadSlot,
			QueueLength:       group.QueueLength,
			LockedFiles:       group.LockedFiles,
			Score:             group.Score,
			Files:             make([]SoulseekFile, 0, len(group.Files)),
		}
		for _, file := range group.Files {
			bitrate := 0
			if file.BitRate != nil {
				bitrate = *file.BitRate
			}
			mapped.Files = append(mapped.Files, SoulseekFile{
				Path:      file.Filename,
				SizeBytes: file.Size,
				Extension: file.Extension,
				Bitrate:   bitrate,
				Locked:    file.IsLocked,
			})
		}
		out.Groups = append(out.Groups, mapped)
	}
	return out, nil
}

// soulseekClient validates the profile and builds a client.
func soulseekClient(profile SoulseekProfile) (*slskd.Client, error) {
	base := strings.TrimSpace(profile.BaseURL)
	if base == "" {
		return nil, fmt.Errorf("%w: a base URL is required", ErrSoulseekProfile)
	}
	parsed, err := url.Parse(base)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrSoulseekProfile, err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, fmt.Errorf("%w: %q must be an http or https origin", ErrSoulseekProfile, base)
	}
	if parsed.Host == "" {
		return nil, fmt.Errorf("%w: %q has no host", ErrSoulseekProfile, base)
	}
	if strings.TrimSpace(profile.APIKey) == "" {
		return nil, fmt.Errorf("%w: an API key is required", ErrSoulseekProfile)
	}
	return slskd.New(slskd.Config{
		BaseURL:            base,
		URLBase:            strings.TrimSpace(profile.URLBase),
		APIKey:             profile.APIKey,
		InsecureSkipVerify: profile.InsecureSkipVerify,
	})
}

// normalizeSoulseekQuery validates the search text and bounds the options.
func normalizeSoulseekQuery(query SoulseekQuery) (string, error) {
	text := strings.TrimSpace(query.Text)
	if text == "" || len(text) > MaxSoulseekQueryLen {
		return "", fmt.Errorf("%w: 1..%d characters", ErrSoulseekQuery, MaxSoulseekQueryLen)
	}
	if query.TimeoutMS != 0 && (query.TimeoutMS < MinSoulseekTimeoutMS || query.TimeoutMS > MaxSoulseekTimeoutMS) {
		return "", fmt.Errorf("%w: timeout %dms is outside %d..%d", ErrSoulseekQuery, query.TimeoutMS, MinSoulseekTimeoutMS, MaxSoulseekTimeoutMS)
	}
	if query.WallClock < 0 || query.WallClock > 2*time.Minute {
		return "", fmt.Errorf("%w: wall clock must be between 0 and 2m", ErrSoulseekQuery)
	}
	if query.MinPeerSpeed < 0 {
		return "", fmt.Errorf("%w: minimum peer speed cannot be negative", ErrSoulseekQuery)
	}
	if query.MaxResults < 0 || query.MaxResults > MaxSoulseekResults {
		return "", fmt.Errorf("%w: at most %d results", ErrSoulseekQuery, MaxSoulseekResults)
	}
	if len(query.IgnorePeers) > MaxSoulseekIgnore {
		return "", fmt.Errorf("%w: at most %d ignored peers", ErrSoulseekQuery, MaxSoulseekIgnore)
	}
	for _, peer := range query.IgnorePeers {
		if len(strings.TrimSpace(peer)) > 64 {
			return "", fmt.Errorf("%w: ignored peer name is too long", ErrSoulseekQuery)
		}
	}
	return text, nil
}
