package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sk3y04/provenance-engine/engine"
	"github.com/sk3y04/provenance-engine/internal/slskd"
)

// SoulseekHealthDTO is the four-state slskd health probe response.
type SoulseekHealthDTO struct {
	State    string   `json:"state"`
	Warnings []string `json:"warnings,omitempty"`
	Detail   string   `json:"detail,omitempty"`
}

// SoulseekSettingsDTO is the redacted slskd connection settings view.
type SoulseekSettingsDTO struct {
	BaseURL          string `json:"baseUrl"`
	APIKeyConfigured bool   `json:"apiKeyConfigured"`
	DownloadsRoot    string `json:"downloadsRoot,omitempty"`
	Enabled          bool   `json:"enabled"`
}

// SoulseekSettingsInput is the partial slskd settings update payload.
type SoulseekSettingsInput struct {
	BaseURL       *string `json:"baseUrl,omitempty"`
	APIKey        *string `json:"apiKey,omitempty"`
	DownloadsRoot *string `json:"downloadsRoot,omitempty"`
	Enabled       *bool   `json:"enabled,omitempty"`
}

// SoulseekSearchRequest is the search request payload.
type SoulseekSearchRequest struct {
	Query string `json:"query"`
	Room  string `json:"room,omitempty"`
}

// SoulseekSearchFileDTO is one search result file.
type SoulseekSearchFileDTO struct {
	FileID     string `json:"fileId"`
	Username   string `json:"username,omitempty"`
	Filename   string `json:"filename"`
	Size       int64  `json:"size"`
	BitRate    int    `json:"bitRate,omitempty"`
	Extensions string `json:"extensions,omitempty"`
}

// SoulseekSearchResultsDTO is the search response.
type SoulseekSearchResultsDTO struct {
	Query     string                  `json:"query"`
	ElapsedMs int64                   `json:"elapsedMs,omitempty"`
	Coalesced bool                    `json:"coalesced,omitempty"`
	Files     []SoulseekSearchFileDTO `json:"files"`
}

// SoulseekJobDTO is one durable Soulseek job record.
type SoulseekJobDTO struct {
	ID         string `json:"id"`
	State      string `json:"state"`
	Query      string `json:"query,omitempty"`
	FileCount  int    `json:"fileCount,omitempty"`
	BytesTotal int64  `json:"bytesTotal,omitempty"`
	CreatedAt  string `json:"createdAt,omitempty"`
	Error      string `json:"error,omitempty"`
}

// SoulseekJobListDTO is the Soulseek jobs response.
type SoulseekJobListDTO struct {
	Jobs []SoulseekJobDTO `json:"jobs"`
}

// SoulseekShareDTO is one curated share summary.
type SoulseekShareDTO struct {
	Name      string `json:"name"`
	Directory string `json:"directory,omitempty"`
	FileCount int    `json:"fileCount,omitempty"`
}

// SoulseekShareListDTO is the shares response.
type SoulseekShareListDTO struct {
	Shares []SoulseekShareDTO `json:"shares"`
}

// SoulseekWatchDTO is the in-memory watch settings view.
type SoulseekWatchDTO struct {
	Enabled         bool   `json:"enabled"`
	IntervalSeconds int    `json:"intervalSeconds"`
	LastReconcileAt string `json:"lastReconcileAt,omitempty"`
}

// SoulseekWatchInput is the watch settings update payload.
type SoulseekWatchInput struct {
	Enabled         *bool `json:"enabled,omitempty"`
	IntervalSeconds *int  `json:"intervalSeconds,omitempty"`
}

type soulseekSearchCall struct {
	done    chan struct{}
	results engine.SoulseekResults
	err     error
}

func healthStateFor(state string) string {
	switch state {
	case "HEALTHY":
		return "reachable"
	case "SLSKD_UNREACHABLE":
		return "unreachable"
	case "AUTH_OR_CONFIG_ERROR":
		return "auth_error"
	case "SOULSEEK_DISCONNECTED":
		return "disconnected"
	default:
		return "disconnected"
	}
}

func (s *Service) soulseekProfile() (engine.SoulseekProfile, error) {
	settings, err := s.loadSoulseekSettings()
	if err != nil {
		return engine.SoulseekProfile{}, err
	}
	profile := engine.SoulseekProfile{
		BaseURL:            settings.BaseURL,
		URLBase:            settings.URLBase,
		InsecureSkipVerify: settings.InsecureSkipVerify,
		Enabled:            settings.Enabled,
		SlskdDownloadsRoot: settings.SlskdDownloadsRoot,
		DownloadsMount:     settings.ProvenanceDownloadsMount,
		PostImportCleanup:  settings.PostImportCleanup,
	}
	profile.APIKey = settings.APIKey
	return profile, nil
}

func (s *Service) loadSoulseekSettings() (slskd.Settings, error) {
	settings, err := slskd.LoadSettings(s.soulseekSettingsPath)
	if err != nil {
		if os.IsNotExist(err) {
			return slskd.DefaultSettings(), nil
		}
		return slskd.Settings{}, err
	}
	return settings, nil
}

func (s *Service) saveSoulseekSettings(settings slskd.Settings) error {
	if settings.Format == "" {
		settings.Format = slskd.SettingsFormat
	}
	if err := ensureDataDirs(filepath.Dir(s.soulseekSettingsPath)); err != nil {
		return err
	}
	return slskd.SaveSettings(s.soulseekSettingsPath, settings)
}

// SoulseekHealth probes the configured slskd instance.
func (s *Service) SoulseekHealth(ctx context.Context) (SoulseekHealthDTO, error) {
	profile, err := s.soulseekProfile()
	if err != nil {
		return SoulseekHealthDTO{}, fmt.Errorf("soulseek profile: %w", err)
	}
	status, err := engine.CheckSoulseek(ctx, profile)
	if err != nil {
		return SoulseekHealthDTO{State: "disconnected", Detail: err.Error()}, nil
	}
	return SoulseekHealthDTO{
		State:    healthStateFor(status.State),
		Warnings: status.Warnings,
		Detail:   status.Version,
	}, nil
}

// GetSoulseekSettings returns the redacted connection settings.
func (s *Service) GetSoulseekSettings() (SoulseekSettingsDTO, error) {
	settings, err := s.loadSoulseekSettings()
	if err != nil {
		return SoulseekSettingsDTO{}, fmt.Errorf("load settings: %w", err)
	}
	return soulseekSettingsDTO(settings), nil
}

// PutSoulseekSettings applies a partial settings update (API key write-only).
func (s *Service) PutSoulseekSettings(in SoulseekSettingsInput) (SoulseekSettingsDTO, error) {
	settings, err := s.loadSoulseekSettings()
	if err != nil {
		return SoulseekSettingsDTO{}, fmt.Errorf("load settings: %w", err)
	}
	if in.BaseURL != nil {
		settings.BaseURL = strings.TrimSpace(*in.BaseURL)
	}
	if in.APIKey != nil {
		settings.APIKey = *in.APIKey
	}
	if in.DownloadsRoot != nil {
		settings.SlskdDownloadsRoot = strings.TrimSpace(*in.DownloadsRoot)
	}
	if in.Enabled != nil {
		settings.Enabled = *in.Enabled
	}
	if err := s.saveSoulseekSettings(settings); err != nil {
		return SoulseekSettingsDTO{}, fmt.Errorf("save settings: %w", err)
	}
	return soulseekSettingsDTO(settings), nil
}

func soulseekSettingsDTO(settings slskd.Settings) SoulseekSettingsDTO {
	return SoulseekSettingsDTO{
		BaseURL:          settings.BaseURL,
		APIKeyConfigured: strings.TrimSpace(settings.APIKey) != "",
		DownloadsRoot:    settings.SlskdDownloadsRoot,
		Enabled:          settings.Enabled,
	}
}

// SoulseekSearch runs a single-flight search, coalescing concurrent identical
// queries into one slskd round trip.
func (s *Service) SoulseekSearch(ctx context.Context, query, room string) (SoulseekSearchResultsDTO, error) {
	_ = room
	query = strings.TrimSpace(query)
	if query == "" {
		return SoulseekSearchResultsDTO{}, NewError("validation", "query is required")
	}
	profile, err := s.soulseekProfile()
	if err != nil {
		return SoulseekSearchResultsDTO{}, fmt.Errorf("soulseek profile: %w", err)
	}
	if !profile.Enabled {
		return SoulseekSearchResultsDTO{}, NewError("validation", "soulseek is disabled")
	}
	sq := engine.SoulseekQuery{Text: query, WallClock: 60 * time.Second, MaxResults: 100}

	s.ssearchMu.Lock()
	call, inflight := s.ssearchInflight[query]
	leader := !inflight
	if leader {
		call = &soulseekSearchCall{done: make(chan struct{})}
		s.ssearchInflight[query] = call
	}
	s.ssearchMu.Unlock()

	if leader {
		results, serr := engine.SoulseekSearch(ctx, profile, sq)
		call.results, call.err = results, serr
		close(call.done)
		s.ssearchMu.Lock()
		delete(s.ssearchInflight, query)
		s.ssearchMu.Unlock()
		if serr != nil {
			return SoulseekSearchResultsDTO{}, NewError("temporary", "search: "+serr.Error())
		}
		return searchResultsDTO(query, &call.results, false), nil
	}
	<-call.done
	if call.err != nil {
		return SoulseekSearchResultsDTO{}, NewError("temporary", "search: "+call.err.Error())
	}
	return searchResultsDTO(query, &call.results, true), nil
}

func searchResultsDTO(query string, results *engine.SoulseekResults, coalesced bool) SoulseekSearchResultsDTO {
	out := SoulseekSearchResultsDTO{Query: query, ElapsedMs: results.DurationMS, Coalesced: coalesced, Files: []SoulseekSearchFileDTO{}}
	for _, group := range results.Groups {
		for _, f := range group.Files {
			out.Files = append(out.Files, SoulseekSearchFileDTO{
				FileID:     group.Username + "::" + group.Directory + "::" + f.Path,
				Username:   group.Username,
				Filename:   f.Path,
				Size:       f.SizeBytes,
				BitRate:    f.Bitrate,
				Extensions: f.Extension,
			})
		}
	}
	return out
}

func toSoulseekJobDTO(j engine.SoulseekJob) SoulseekJobDTO {
	return SoulseekJobDTO{
		ID:         j.ID,
		State:      j.Status,
		Query:      j.SearchText,
		FileCount:  len(j.Items),
		BytesTotal: j.TotalBytes,
		CreatedAt:  formatTimeUTC(j.CreatedAt),
		Error:      j.FailureReason,
	}
}

// ListSoulseekJobs lists durable Soulseek job records.
func (s *Service) ListSoulseekJobs() (SoulseekJobListDTO, error) {
	jobs, err := engine.SoulseekJobs(s.soulseekJobsRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return SoulseekJobListDTO{Jobs: []SoulseekJobDTO{}}, nil
		}
		return SoulseekJobListDTO{}, fmt.Errorf("list jobs: %w", err)
	}
	out := SoulseekJobListDTO{Jobs: []SoulseekJobDTO{}}
	for _, j := range jobs {
		out.Jobs = append(out.Jobs, toSoulseekJobDTO(j))
	}
	return out, nil
}

// CancelSoulseekJob cancels one durable Soulseek job.
func (s *Service) CancelSoulseekJob(ctx context.Context, id string) (SoulseekJobDTO, error) {
	profile, err := s.soulseekProfile()
	if err != nil {
		return SoulseekJobDTO{}, fmt.Errorf("soulseek profile: %w", err)
	}
	job, err := engine.SoulseekCancel(ctx, profile, s.soulseekJobsRoot, id)
	if err != nil {
		return SoulseekJobDTO{}, NewError("not_found", "no such job: "+err.Error())
	}
	return toSoulseekJobDTO(job), nil
}

// ListSoulseekShares lists curated shares.
func (s *Service) ListSoulseekShares() (SoulseekShareListDTO, error) {
	out := SoulseekShareListDTO{Shares: []SoulseekShareDTO{}}
	if err := ensureDataDirs(s.soulseekSharesRoot); err != nil {
		return SoulseekShareListDTO{}, fmt.Errorf("shares root: %w", err)
	}
	store, err := slskd.OpenShareStore(s.soulseekSharesRoot)
	if err != nil {
		return SoulseekShareListDTO{}, fmt.Errorf("open shares: %w", err)
	}
	rules, err := store.List()
	if err != nil {
		return SoulseekShareListDTO{}, fmt.Errorf("list shares: %w", err)
	}
	for _, rule := range rules {
		out.Shares = append(out.Shares, SoulseekShareDTO{
			Name:      rule.AliasFolder,
			Directory: rule.ID,
			FileCount: rule.FileCount,
		})
	}
	return out, nil
}

// GetSoulseekWatch returns the in-memory watch settings.
func (s *Service) GetSoulseekWatch() SoulseekWatchDTO {
	s.swatchMu.Lock()
	defer s.swatchMu.Unlock()
	return SoulseekWatchDTO{Enabled: s.swatchEnabled, IntervalSeconds: s.swatchInterval}
}

// PutSoulseekWatch updates the in-memory watch settings.
func (s *Service) PutSoulseekWatch(in SoulseekWatchInput) (SoulseekWatchDTO, error) {
	if in.IntervalSeconds != nil && *in.IntervalSeconds < 10 {
		return SoulseekWatchDTO{}, NewError("validation", "intervalSeconds must be at least 10")
	}
	s.swatchMu.Lock()
	defer s.swatchMu.Unlock()
	if in.Enabled != nil {
		s.swatchEnabled = *in.Enabled
	}
	if in.IntervalSeconds != nil {
		s.swatchInterval = *in.IntervalSeconds
	}
	return SoulseekWatchDTO{Enabled: s.swatchEnabled, IntervalSeconds: s.swatchInterval}, nil
}
