package webapi

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sk3y04/provenance-engine/engine"
	"github.com/sk3y04/provenance-engine/internal/slskd"
)

// Soulseek (M4). serve manages its own job/share roots under the download root
// and reads/writes the slskd settings file (CLI-shared in production, a temp
// file in tests). The four health states map onto the contract vocabulary; the
// search endpoint surfaces a single-flight coordinator so concurrent identical
// queries coalesce into one slskd round trip.

type soulseekHealthDTO struct {
	State    string   `json:"state"`
	Warnings []string `json:"warnings,omitempty"`
	Detail   string   `json:"detail,omitempty"`
}

type soulseekSettingsDTO struct {
	BaseURL          string `json:"baseUrl"`
	APIKeyConfigured bool   `json:"apiKeyConfigured"`
	DownloadsRoot    string `json:"downloadsRoot,omitempty"`
	Enabled          bool   `json:"enabled"`
}

type soulseekSettingsInput struct {
	BaseURL       *string `json:"baseUrl,omitempty"`
	APIKey        *string `json:"apiKey,omitempty"`
	DownloadsRoot *string `json:"downloadsRoot,omitempty"`
	Enabled       *bool   `json:"enabled,omitempty"`
}

type soulseekSearchRequest struct {
	Query string `json:"query"`
	Room  string `json:"room,omitempty"`
}

type soulseekSearchFileDTO struct {
	FileID     string `json:"fileId"`
	Username   string `json:"username,omitempty"`
	Filename   string `json:"filename"`
	Size       int64  `json:"size"`
	BitRate    int    `json:"bitRate,omitempty"`
	Extensions string `json:"extensions,omitempty"`
}

type soulseekSearchResultsDTO struct {
	Query     string                  `json:"query"`
	ElapsedMs int64                   `json:"elapsedMs,omitempty"`
	Coalesced bool                    `json:"coalesced,omitempty"`
	Files     []soulseekSearchFileDTO `json:"files"`
}

type soulseekJobDTO struct {
	ID         string `json:"id"`
	State      string `json:"state"`
	Query      string `json:"query,omitempty"`
	FileCount  int    `json:"fileCount,omitempty"`
	BytesTotal int64  `json:"bytesTotal,omitempty"`
	CreatedAt  string `json:"createdAt,omitempty"`
	Error      string `json:"error,omitempty"`
}

type soulseekJobListDTO struct {
	Jobs []soulseekJobDTO `json:"jobs"`
}

type soulseekShareDTO struct {
	Name      string `json:"name"`
	Directory string `json:"directory,omitempty"`
	FileCount int    `json:"fileCount,omitempty"`
}

type soulseekShareListDTO struct {
	Shares []soulseekShareDTO `json:"shares"`
}

type soulseekWatchDTO struct {
	Enabled         bool   `json:"enabled"`
	IntervalSeconds int    `json:"intervalSeconds"`
	LastReconcileAt string `json:"lastReconcileAt,omitempty"`
}

type soulseekWatchInput struct {
	Enabled         *bool `json:"enabled,omitempty"`
	IntervalSeconds *int  `json:"intervalSeconds,omitempty"`
}

// healthStateFor maps the engine's four states onto the contract vocabulary.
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

// soulseekProfile loads the settings-backed connection profile.
func (s *Server) soulseekProfile() (engine.SoulseekProfile, error) {
	settings, err := s.loadSoulseekSettings()
	if err != nil {
		return engine.SoulseekProfile{}, err
	}
	auth := settings.APIKey
	profile := engine.SoulseekProfile{
		BaseURL:            settings.BaseURL,
		URLBase:            settings.URLBase,
		InsecureSkipVerify: settings.InsecureSkipVerify,
		Enabled:            settings.Enabled,
		SlskdDownloadsRoot: settings.SlskdDownloadsRoot,
		DownloadsMount:     settings.ProvenanceDownloadsMount,
		PostImportCleanup:  settings.PostImportCleanup,
	}
	profile.APIKey = auth
	return profile, nil
}

func (s *Server) loadSoulseekSettings() (slskd.Settings, error) {
	settings, err := slskd.LoadSettings(s.soulseekSettingsPath)
	if err != nil {
		// A missing file is an unconfigured profile, not a failure.
		if os.IsNotExist(err) {
			return slskd.DefaultSettings(), nil
		}
		return slskd.Settings{}, err
	}
	return settings, nil
}

func (s *Server) saveSoulseekSettings(settings slskd.Settings) error {
	if settings.Format == "" {
		settings.Format = slskd.SettingsFormat
	}
	if err := os.MkdirAll(filepath.Dir(s.soulseekSettingsPath), 0o755); err != nil {
		return err
	}
	return slskd.SaveSettings(s.soulseekSettingsPath, settings)
}

func (s *Server) handleSoulseekHealth(w http.ResponseWriter, r *http.Request) {
	profile, err := s.soulseekProfile()
	if err != nil {
		writeError(w, internalErr("soulseek profile: "+err.Error()))
		return
	}
	status, err := engine.CheckSoulseek(r.Context(), profile)
	if err != nil {
		// A probe failure is a state, not a transport error.
		writeJSON(w, http.StatusOK, soulseekHealthDTO{State: "disconnected", Detail: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, soulseekHealthDTO{
		State:    healthStateFor(status.State),
		Warnings: status.Warnings,
		Detail:   status.Version,
	})
}

func (s *Server) handleGetSoulseekSettings(w http.ResponseWriter, _ *http.Request) {
	settings, err := s.loadSoulseekSettings()
	if err != nil {
		writeError(w, internalErr("load settings: "+err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, soulseekSettingsDTO{
		BaseURL:          settings.BaseURL,
		APIKeyConfigured: strings.TrimSpace(settings.APIKey) != "",
		DownloadsRoot:    settings.SlskdDownloadsRoot,
		Enabled:          settings.Enabled,
	})
}

func (s *Server) handlePutSoulseekSettings(w http.ResponseWriter, r *http.Request) {
	in, err := decodeJSON[soulseekSettingsInput](r, defaultBodyLimit)
	if err != nil {
		writeError(w, err)
		return
	}
	settings, err := s.loadSoulseekSettings()
	if err != nil {
		writeError(w, internalErr("load settings: "+err.Error()))
		return
	}
	// Apply only the provided fields; an omitted field keeps its stored value.
	// A null/absent apiKey keeps the stored key (write-only).
	if in.BaseURL != nil {
		settings.BaseURL = strings.TrimSpace(*in.BaseURL)
	}
	if in.APIKey != nil {
		auth := *in.APIKey
		settings.APIKey = auth
	}
	if in.DownloadsRoot != nil {
		settings.SlskdDownloadsRoot = strings.TrimSpace(*in.DownloadsRoot)
	}
	if in.Enabled != nil {
		settings.Enabled = *in.Enabled
	}
	if err := s.saveSoulseekSettings(settings); err != nil {
		writeError(w, internalErr("save settings: "+err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, soulseekSettingsDTO{
		BaseURL:          settings.BaseURL,
		APIKeyConfigured: strings.TrimSpace(settings.APIKey) != "",
		DownloadsRoot:    settings.SlskdDownloadsRoot,
		Enabled:          settings.Enabled,
	})
}

// soulseekSearchCall is one in-flight search shared by coalesced callers.
type soulseekSearchCall struct {
	done    chan struct{}
	results engine.SoulseekResults
	err     error
}

func (s *Server) handleSoulseekSearch(w http.ResponseWriter, r *http.Request) {
	req, err := decodeJSON[soulseekSearchRequest](r, defaultBodyLimit)
	if err != nil {
		writeError(w, err)
		return
	}
	query := strings.TrimSpace(req.Query)
	if query == "" {
		writeError(w, &APIError{Code: CodeValidation, Message: "query is required", Status: http.StatusBadRequest})
		return
	}
	profile, err := s.soulseekProfile()
	if err != nil {
		writeError(w, internalErr("soulseek profile: "+err.Error()))
		return
	}
	if !profile.Enabled {
		writeError(w, &APIError{Code: CodeValidation, Message: "soulseek is disabled", Status: http.StatusServiceUnavailable})
		return
	}
	sq := engine.SoulseekQuery{Text: query, WallClock: 60 * time.Second, MaxResults: 100}

	// Single-flight: the first caller for a query runs it; concurrent identical
	// queries wait and are flagged coalesced.
	key := query
	s.ssearchMu.Lock()
	call, inflight := s.ssearchInflight[key]
	leader := !inflight
	if leader {
		call = &soulseekSearchCall{done: make(chan struct{})}
		s.ssearchInflight[key] = call
	}
	s.ssearchMu.Unlock()

	if leader {
		results, serr := engine.SoulseekSearch(r.Context(), profile, sq)
		call.results, call.err = results, serr
		close(call.done)
		s.ssearchMu.Lock()
		delete(s.ssearchInflight, key)
		s.ssearchMu.Unlock()
		if serr != nil {
			writeError(w, &APIError{Code: CodeTemporary, Message: "search: " + serr.Error(), Status: http.StatusServiceUnavailable})
			return
		}
		writeJSON(w, http.StatusOK, s.toSearchResultsDTO(query, &call.results, false))
		return
	}
	<-call.done
	if call.err != nil {
		writeError(w, &APIError{Code: CodeTemporary, Message: "search: " + call.err.Error(), Status: http.StatusServiceUnavailable})
		return
	}
	writeJSON(w, http.StatusOK, s.toSearchResultsDTO(query, &call.results, true))
}

func (s *Server) toSearchResultsDTO(query string, results *engine.SoulseekResults, coalesced bool) soulseekSearchResultsDTO {
	out := soulseekSearchResultsDTO{Query: query, ElapsedMs: results.DurationMS, Coalesced: coalesced, Files: []soulseekSearchFileDTO{}}
	for _, group := range results.Groups {
		for _, f := range group.Files {
			out.Files = append(out.Files, soulseekSearchFileDTO{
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

func toSoulseekJobDTO(j engine.SoulseekJob) soulseekJobDTO {
	return soulseekJobDTO{
		ID:         j.ID,
		State:      j.Status,
		Query:      j.SearchText,
		FileCount:  len(j.Items),
		BytesTotal: j.TotalBytes,
		CreatedAt:  formatTimeUTC(j.CreatedAt),
		Error:      j.FailureReason,
	}
}

func (s *Server) handleListSoulseekJobs(w http.ResponseWriter, _ *http.Request) {
	jobs, err := engine.SoulseekJobs(s.soulseekJobsRoot)
	if err != nil {
		if os.IsNotExist(err) {
			writeJSON(w, http.StatusOK, soulseekJobListDTO{Jobs: []soulseekJobDTO{}})
			return
		}
		writeError(w, internalErr("list jobs: "+err.Error()))
		return
	}
	out := soulseekJobListDTO{Jobs: []soulseekJobDTO{}}
	for _, j := range jobs {
		out.Jobs = append(out.Jobs, toSoulseekJobDTO(j))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleCancelSoulseekJob(w http.ResponseWriter, r *http.Request) {
	profile, err := s.soulseekProfile()
	if err != nil {
		writeError(w, internalErr("soulseek profile: "+err.Error()))
		return
	}
	id := r.PathValue("id")
	job, err := engine.SoulseekCancel(r.Context(), profile, s.soulseekJobsRoot, id)
	if err != nil {
		writeError(w, &APIError{Code: CodeNotFound, Message: "no such job: " + err.Error(), Status: http.StatusNotFound})
		return
	}
	writeJSON(w, http.StatusOK, toSoulseekJobDTO(job))
}

func (s *Server) handleListSoulseekShares(w http.ResponseWriter, _ *http.Request) {
	out := soulseekShareListDTO{Shares: []soulseekShareDTO{}}
	if err := os.MkdirAll(s.soulseekSharesRoot, 0o755); err != nil {
		writeError(w, internalErr("shares root: "+err.Error()))
		return
	}
	store, err := slskd.OpenShareStore(s.soulseekSharesRoot)
	if err != nil {
		writeError(w, internalErr("open shares: "+err.Error()))
		return
	}
	rules, err := store.List()
	if err != nil {
		writeError(w, internalErr("list shares: "+err.Error()))
		return
	}
	for _, rule := range rules {
		out.Shares = append(out.Shares, soulseekShareDTO{
			Name:      rule.AliasFolder,
			Directory: rule.ID,
			FileCount: rule.FileCount,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleGetSoulseekWatch(w http.ResponseWriter, _ *http.Request) {
	s.swatchMu.Lock()
	defer s.swatchMu.Unlock()
	writeJSON(w, http.StatusOK, soulseekWatchDTO{
		Enabled:         s.swatchEnabled,
		IntervalSeconds: s.swatchInterval,
	})
}

func (s *Server) handlePutSoulseekWatch(w http.ResponseWriter, r *http.Request) {
	in, err := decodeJSON[soulseekWatchInput](r, defaultBodyLimit)
	if err != nil {
		writeError(w, err)
		return
	}
	if in.IntervalSeconds != nil && *in.IntervalSeconds < 10 {
		writeError(w, &APIError{Code: CodeValidation, Message: "intervalSeconds must be at least 10", Status: http.StatusBadRequest})
		return
	}
	s.swatchMu.Lock()
	if in.Enabled != nil {
		s.swatchEnabled = *in.Enabled
	}
	if in.IntervalSeconds != nil {
		s.swatchInterval = *in.IntervalSeconds
	}
	dto := soulseekWatchDTO{Enabled: s.swatchEnabled, IntervalSeconds: s.swatchInterval}
	s.swatchMu.Unlock()
	writeJSON(w, http.StatusOK, dto)
}
