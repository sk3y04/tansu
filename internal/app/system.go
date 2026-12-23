package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/sk3y04/provenance-engine/internal/capability"
	"github.com/sk3y04/provenance-engine/internal/doctor"
	"github.com/sk3y04/provenance-engine/internal/extractor"
	"github.com/sk3y04/provenance-engine/internal/version"
)

// DoctorCheckDTO is one prerequisite check result.
type DoctorCheckDTO struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

// DoctorReportDTO is the doctor check report.
type DoctorReportDTO struct {
	Checks []DoctorCheckDTO `json:"checks"`
}

func doctorStatusFor(status doctor.Status) string {
	switch status {
	case doctor.OK:
		return "ok"
	case doctor.Missing:
		return "fail"
	case doctor.NotConfigured:
		return "skipped"
	default:
		return "warning"
	}
}

// Doctor runs the read-only prerequisite checks.
func (s *Service) Doctor(ctx context.Context) DoctorReportDTO {
	cfg := s.cfg.SessionConfig
	rep := doctor.Run(ctx, doctor.Options{
		CookiesFile: cfg.CookiesFile,
		ChromePath:  cfg.ChromePath,
	})
	out := DoctorReportDTO{Checks: []DoctorCheckDTO{}}
	for _, c := range rep.Checks {
		out.Checks = append(out.Checks, DoctorCheckDTO{
			Name:   c.Name,
			Status: doctorStatusFor(c.Status),
			Detail: c.Detail,
		})
	}
	return out
}

// InstallToolStatus reports one tool after an install probe.
// InstallToolStatus reports one tool after an install probe.
type InstallToolStatus struct {
	Name      string
	Available bool
}

// InstallTools pre-warms yt-dlp/ffmpeg and refreshes the server engine's
// capability report. It returns per-tool availability plus the install error.
func (s *Service) InstallTools(ctx context.Context) ([]InstallToolStatus, error) {
	installErr := extractor.EnsureInstalled(ctx)
	if s.engine != nil {
		_ = s.engine.Capabilities(ctx)
	}
	deps := extractor.Default()
	deps.Probe("")
	out := make([]InstallToolStatus, 0, 2)
	for _, tool := range []struct {
		name string
		id   string
	}{{"yt-dlp", capability.ToolYtdlp}, {"ffmpeg", capability.ToolFfmpeg}} {
		out = append(out, InstallToolStatus{Name: tool.name, Available: deps.ToolAvailable(tool.id)})
	}
	return out, installErr
}

// UpdateCheckDTO is the update-check response.
// UpdateCheckDTO is the update-check response.
type UpdateCheckDTO struct {
	Current string `json:"current"`
	State   string `json:"state"`
	Latest  string `json:"latest,omitempty"`
	Detail  string `json:"detail,omitempty"`
}

// DefaultUpdateCheckEndpoint is the GitHub releases API endpoint.
const DefaultUpdateCheckEndpoint = "https://api.github.com/repos/sk3y04/provenance-engine/releases/latest"

// UpdateCheck queries the configured release endpoint and compares versions.
// A failed lookup is check_failed, never an error.
func (s *Service) UpdateCheck(ctx context.Context, endpoint string) UpdateCheckDTO {
	if strings.TrimSpace(endpoint) == "" {
		endpoint = DefaultUpdateCheckEndpoint
	}
	current := strings.TrimPrefix(version.Version, "v")
	tag, err := fetchLatestTag(ctx, endpoint)
	if err != nil {
		return UpdateCheckDTO{Current: current, State: "check_failed", Detail: err.Error()}
	}
	latest := strings.TrimPrefix(tag, "v")
	state := "up_to_date"
	if isNewerRelease(latest, current) {
		state = "update_available"
	}
	return UpdateCheckDTO{Current: current, State: state, Latest: latest}
}

func fetchLatestTag(ctx context.Context, endpoint string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", fmt.Errorf("build release request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "provenance/"+version.Version)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("check latest release: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("check latest release: endpoint returned %s", resp.Status)
	}
	var doc struct {
		TagName string `json:"tag_name"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return "", fmt.Errorf("decode latest release: %w", err)
	}
	if doc.TagName == "" {
		return "", fmt.Errorf("latest release carried no tag_name")
	}
	return doc.TagName, nil
}

func isNewerRelease(a, b string) bool {
	as := strings.Split(a, ".")
	bs := strings.Split(b, ".")
	for i := 0; i < len(as) && i < len(bs); i++ {
		an, _ := strconv.Atoi(as[i])
		bn, _ := strconv.Atoi(bs[i])
		if an > bn {
			return true
		}
		if an < bn {
			return false
		}
	}
	return len(as) > len(bs)
}
