package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"strings"
)

// SettingsDTO is the curated, typed view of server download settings.
type SettingsDTO struct {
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

// SettingsPatch mirrors the PATCH body; pointer fields preserve omissions.
type SettingsPatch struct {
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

var knownSettingsKeys = map[string]bool{
	"quality": true, "concurrency": true, "maxItems": true, "proxyUrl": true,
	"writeSubs": true, "subLangs": true, "retryAttempts": true, "timeoutSeconds": true,
	"speedLimitBytesPerSec": true, "audioOnly": true, "outputLayout": true, "autoInstall": true,
}

var qualityValues = map[string]bool{"best": true, "1080": true, "720": true, "480": true}
var outputLayoutValues = map[string]bool{"": true, "flat": true, "site": true, "creator": true, "date": true}

// SettingsView returns the effective settings DTO.
func (s *Service) SettingsView() SettingsDTO {
	s.settingsMu.Lock()
	cfg := s.settings
	timeout := s.settingsTimeout
	s.settingsMu.Unlock()
	dto := SettingsDTO{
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
		AutoInstall:           false,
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

func cookiesFileHandle(path string) string {
	if strings.TrimSpace(path) == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(path))
	return "cookies:" + hex.EncodeToString(sum[:6])
}

// PatchSettings validates and applies a partial settings update.
func (s *Service) PatchSettings(body []byte) (SettingsDTO, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		return SettingsDTO{}, NewErrorStatus("invalid_json", "malformed request body", http.StatusBadRequest)
	}
	for key := range raw {
		if !knownSettingsKeys[key] {
			return SettingsDTO{}, NewErrorStatus("validation", "unknown settings key: "+key, http.StatusBadRequest)
		}
	}
	var patch SettingsPatch
	if err := json.Unmarshal(body, &patch); err != nil {
		return SettingsDTO{}, NewErrorStatus("validation", "malformed settings patch: "+err.Error(), http.StatusBadRequest)
	}
	if patch.Quality != nil && !qualityValues[*patch.Quality] {
		return SettingsDTO{}, NewErrorStatus("validation", "quality must be one of best, 1080, 720, 480", http.StatusUnprocessableEntity)
	}
	if patch.Concurrency != nil && *patch.Concurrency < 1 {
		return SettingsDTO{}, NewErrorStatus("validation", "concurrency must be at least 1", http.StatusUnprocessableEntity)
	}
	if patch.MaxItems != nil && *patch.MaxItems < 1 {
		return SettingsDTO{}, NewErrorStatus("validation", "maxItems must be at least 1", http.StatusUnprocessableEntity)
	}
	if patch.RetryAttempts != nil && *patch.RetryAttempts < 0 {
		return SettingsDTO{}, NewErrorStatus("validation", "retryAttempts must not be negative", http.StatusUnprocessableEntity)
	}
	if patch.TimeoutSeconds != nil && *patch.TimeoutSeconds < 0 {
		return SettingsDTO{}, NewErrorStatus("validation", "timeoutSeconds must not be negative", http.StatusUnprocessableEntity)
	}
	if patch.SpeedLimit != nil && *patch.SpeedLimit < 0 {
		return SettingsDTO{}, NewErrorStatus("validation", "speedLimitBytesPerSec must not be negative", http.StatusUnprocessableEntity)
	}
	if patch.OutputLayout != nil && !outputLayoutValues[*patch.OutputLayout] {
		return SettingsDTO{}, NewErrorStatus("validation", "outputLayout must be one of flat, site, creator, date", http.StatusUnprocessableEntity)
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
	s.settingsMu.Unlock()
	return s.SettingsView(), nil
}
