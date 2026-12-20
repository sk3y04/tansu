package webapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
)

// Settings (M5): a typed, curated view of the server's download configuration.
// The API never round-trips unknown config-file keys — GET exposes only the
// typed fields below and PATCH rejects anything else with the validation code.
// Settings live in memory for the server's lifetime (a config-file write-back
// is a follow-up); engine jobs read the startup SessionConfig.

type settingsDTO struct {
	Quality               string `json:"quality"`
	Concurrency           int    `json:"concurrency"`
	MaxItems              int    `json:"maxItems,omitempty"`
	ProxyURL              string `json:"proxyUrl,omitempty"`
	WriteSubs             bool   `json:"writeSubs,omitempty"`
	SubLangs              string `json:"subLangs,omitempty"`
	RetryAttempts         int    `json:"retryAttempts,omitempty"`
	TimeoutSeconds        int    `json:"timeoutSeconds,omitempty"`
	SpeedLimitBytesPerSec int64  `json:"speedLimitBytesPerSec,omitempty"`
	AudioOnly             bool   `json:"audioOnly,omitempty"`
	OutputLayout          string `json:"outputLayout,omitempty"`
	AutoInstall           bool   `json:"autoInstall,omitempty"`
	CookiesFile           string `json:"cookiesFile,omitempty"`
	DatabaseURLConfigured bool   `json:"databaseUrlConfigured"`
}

// settingsPatch mirrors SettingsPatch; every field is a pointer so an omitted
// field keeps its current value (PATCH applies a subset).
type settingsPatch struct {
	Quality        *string `json:"quality,omitempty"`
	Concurrency    *int    `json:"concurrency,omitempty"`
	MaxItems       *int    `json:"maxItems,omitempty"`
	ProxyURL       *string `json:"proxyUrl,omitempty"`
	WriteSubs      *bool   `json:"writeSubs,omitempty"`
	SubLangs       *string `json:"subLangs,omitempty"`
	RetryAttempts  *int    `json:"retryAttempts,omitempty"`
	TimeoutSeconds *int    `json:"timeoutSeconds,omitempty"`
	SpeedLimit     *int64  `json:"speedLimitBytesPerSec,omitempty"`
	AudioOnly      *bool   `json:"audioOnly,omitempty"`
	OutputLayout   *string `json:"outputLayout,omitempty"`
	AutoInstall    *bool   `json:"autoInstall,omitempty"`
}

// knownSettingsKeys are the only fields PATCH accepts; anything else is a
// validation error, never silently dropped.
var knownSettingsKeys = map[string]bool{
	"quality": true, "concurrency": true, "maxItems": true, "proxyUrl": true,
	"writeSubs": true, "subLangs": true, "retryAttempts": true, "timeoutSeconds": true,
	"speedLimitBytesPerSec": true, "audioOnly": true, "outputLayout": true, "autoInstall": true,
}

var qualityValues = map[string]bool{"best": true, "1080": true, "720": true, "480": true}
var outputLayoutValues = map[string]bool{"": true, "flat": true, "site": true, "creator": true, "date": true}

func (s *Server) settingsView() settingsDTO {
	s.settingsMu.Lock()
	cfg := s.settings
	timeout := s.settingsTimeout
	s.settingsMu.Unlock()
	dto := settingsDTO{
		Quality:               cfg.Quality,
		Concurrency:           cfg.Concurrency,
		MaxItems:              cfg.PostLimit,
		ProxyURL:              cfg.ProxyURL,
		WriteSubs:             cfg.WriteSubs,
		SubLangs:              cfg.SubLangs,
		RetryAttempts:         cfg.RetryAttempts,
		TimeoutSeconds:        timeout,
		SpeedLimitBytesPerSec: cfg.SpeedLimit,
		AudioOnly:             cfg.AudioOnly,
		OutputLayout:          cfg.OutputLayout,
		AutoInstall:           false, // the server engine never auto-installs
		CookiesFile:           cookiesFileHandle(cfg.CookiesFile),
		DatabaseURLConfigured: strings.TrimSpace(os.Getenv("PROVENANCE_DATABASE_URL")) != "",
	}
	if dto.Quality == "" {
		dto.Quality = "best"
	}
	if dto.Concurrency <= 0 {
		dto.Concurrency = 1
	}
	return dto
}

// cookiesFileHandle returns an opaque handle for the cookie file, never the raw
// path. An empty/unset file has no handle.
func cookiesFileHandle(path string) string {
	if strings.TrimSpace(path) == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(path))
	return "cookies:" + hex.EncodeToString(sum[:6])
}

func (s *Server) handleGetSettings(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.settingsView())
}

func (s *Server) handlePatchSettings(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(nil, r.Body, defaultBodyLimit))
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, &APIError{Code: CodePayloadTooLarge, Message: "request body too large", Status: http.StatusRequestEntityTooLarge})
			return
		}
		writeError(w, &APIError{Code: CodeInvalidJSON, Message: "malformed request body", Status: http.StatusBadRequest})
		return
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		writeError(w, &APIError{Code: CodeInvalidJSON, Message: "malformed request body", Status: http.StatusBadRequest})
		return
	}
	for key := range raw {
		if !knownSettingsKeys[key] {
			writeError(w, &APIError{Code: CodeValidation, Message: "unknown settings key: " + key, Status: http.StatusBadRequest})
			return
		}
	}
	var patch settingsPatch
	if err := json.Unmarshal(body, &patch); err != nil {
		writeError(w, &APIError{Code: CodeValidation, Message: "malformed settings patch: " + err.Error(), Status: http.StatusBadRequest})
		return
	}
	// Validate before mutating so a bad value leaves the settings untouched.
	if patch.Quality != nil && !qualityValues[*patch.Quality] {
		writeError(w, &APIError{Code: CodeValidation, Message: "quality must be one of best, 1080, 720, 480", Status: http.StatusUnprocessableEntity})
		return
	}
	if patch.Concurrency != nil && *patch.Concurrency < 1 {
		writeError(w, &APIError{Code: CodeValidation, Message: "concurrency must be at least 1", Status: http.StatusUnprocessableEntity})
		return
	}
	if patch.MaxItems != nil && *patch.MaxItems < 1 {
		writeError(w, &APIError{Code: CodeValidation, Message: "maxItems must be at least 1", Status: http.StatusUnprocessableEntity})
		return
	}
	if patch.RetryAttempts != nil && *patch.RetryAttempts < 0 {
		writeError(w, &APIError{Code: CodeValidation, Message: "retryAttempts must not be negative", Status: http.StatusUnprocessableEntity})
		return
	}
	if patch.TimeoutSeconds != nil && *patch.TimeoutSeconds < 0 {
		writeError(w, &APIError{Code: CodeValidation, Message: "timeoutSeconds must not be negative", Status: http.StatusUnprocessableEntity})
		return
	}
	if patch.SpeedLimit != nil && *patch.SpeedLimit < 0 {
		writeError(w, &APIError{Code: CodeValidation, Message: "speedLimitBytesPerSec must not be negative", Status: http.StatusUnprocessableEntity})
		return
	}
	if patch.OutputLayout != nil && !outputLayoutValues[*patch.OutputLayout] {
		writeError(w, &APIError{Code: CodeValidation, Message: "outputLayout must be one of flat, site, creator, date", Status: http.StatusUnprocessableEntity})
		return
	}
	s.settingsMu.Lock()
	if patch.Quality != nil {
		s.settings.Quality = *patch.Quality
	}
	if patch.Concurrency != nil {
		s.settings.Concurrency = *patch.Concurrency
	}
	if patch.MaxItems != nil {
		s.settings.PostLimit = *patch.MaxItems
	}
	if patch.ProxyURL != nil {
		s.settings.ProxyURL = strings.TrimSpace(*patch.ProxyURL)
	}
	if patch.WriteSubs != nil {
		s.settings.WriteSubs = *patch.WriteSubs
	}
	if patch.SubLangs != nil {
		s.settings.SubLangs = strings.TrimSpace(*patch.SubLangs)
	}
	if patch.RetryAttempts != nil {
		s.settings.RetryAttempts = *patch.RetryAttempts
	}
	if patch.TimeoutSeconds != nil {
		// timeoutSeconds has no config.Config field; keep it for the view only.
		s.settingsTimeout = *patch.TimeoutSeconds
	}
	if patch.SpeedLimit != nil {
		s.settings.SpeedLimit = *patch.SpeedLimit
	}
	if patch.AudioOnly != nil {
		s.settings.AudioOnly = *patch.AudioOnly
	}
	if patch.OutputLayout != nil {
		s.settings.OutputLayout = *patch.OutputLayout
	}
	// autoInstall likewise has no config field; the view reports the server's
	// engine setting (false), so it is accepted but not stored.
	s.settingsMu.Unlock()
	writeJSON(w, http.StatusOK, s.settingsView())
}
