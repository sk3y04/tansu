package webapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/sk3y04/provenance-engine/internal/capability"
	"github.com/sk3y04/provenance-engine/internal/doctor"
	"github.com/sk3y04/provenance-engine/internal/extractor"
	"github.com/sk3y04/provenance-engine/internal/version"
)

// System (M5): doctor, tool pre-warm (install) and the update check. The
// diagnostics export already lives in handlers_system.go (M1).

type doctorCheckDTO struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

type doctorReportDTO struct {
	Checks []doctorCheckDTO `json:"checks"`
}

// doctorStatusFor maps the doctor's status vocabulary onto the contract enum.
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

func (s *Server) handleDoctor(w http.ResponseWriter, r *http.Request) {
	cfg := s.cfg.SessionConfig
	rep := doctor.Run(r.Context(), doctor.Options{
		CookiesFile: cfg.CookiesFile,
		ChromePath:  cfg.ChromePath,
	})
	out := doctorReportDTO{Checks: []doctorCheckDTO{}}
	for _, c := range rep.Checks {
		out.Checks = append(out.Checks, doctorCheckDTO{
			Name:   c.Name,
			Status: doctorStatusFor(c.Status),
			Detail: c.Detail,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

type installEventDTO struct {
	Kind string `json:"kind"`
	Tool string `json:"tool,omitempty"`
	Line string `json:"line,omitempty"`
	OK   bool   `json:"ok"`
}

// handleInstall pre-warms yt-dlp and ffmpeg and reports the outcome as a
// one-shot SSE stream. EnsureInstalled does not expose per-line output, so the
// stream reports each tool's post-install availability plus a terminal event.
func (s *Server) handleInstall(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	emit := func(kind, tool, line string, ok bool) {
		payload := installEventDTO{Kind: kind, Tool: tool, Line: line, OK: ok}
		data, err := json.Marshal(payload)
		if err != nil {
			data = []byte(`{"kind":"` + kind + `"}`)
		}
		_, _ = w.Write([]byte("event: " + kind + "\ndata: " + string(data) + "\n\n"))
		_ = rc.Flush()
	}

	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	installErr := extractor.EnsureInstalled(ctx)
	// Re-probe the server engine: its Deps are the reports every job path
	// reads, and extractor.Default() below is a different instance the serve
	// engine never consults. Without this the engine stayed on its
	// process-start report and every Resolve after a successful install kept
	// failing with "yt-dlp is not available".
	if s.engine != nil {
		_ = s.engine.Capabilities(ctx)
	}
	// Refresh the shared default Deps so the availability lines below reflect
	// what the install just placed in the cache.
	deps := extractor.Default()
	deps.Probe("")
	for _, tool := range []struct {
		name string
		id   string
	}{{"yt-dlp", capability.ToolYtdlp}, {"ffmpeg", capability.ToolFfmpeg}} {
		avail := deps.ToolAvailable(tool.id)
		line := "missing"
		if avail {
			line = "available"
		}
		emit("output", tool.name, line, avail)
	}
	if installErr != nil {
		emit("error", "", installErr.Error(), false)
	} else {
		emit("done", "", "tools ready", true)
	}
}

type updateCheckDTO struct {
	Current string `json:"current"`
	State   string `json:"state"`
	Latest  string `json:"latest,omitempty"`
	Detail  string `json:"detail,omitempty"`
}

// defaultUpdateCheckEndpoint is the GitHub releases API the update check
// queries; tests point s.updateCheckEndpoint at an httptest fake.
const defaultUpdateCheckEndpoint = "https://api.github.com/repos/sk3y04/provenance-engine/releases/latest"

// handleUpdateCheck queries the configured release endpoint and compares it
// with the running version. A failed lookup is check_failed, never a 5xx.
func (s *Server) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	current := strings.TrimPrefix(version.Version, "v")
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	tag, err := fetchLatestTag(ctx, s.updateCheckEndpoint)
	if err != nil {
		writeJSON(w, http.StatusOK, updateCheckDTO{Current: current, State: "check_failed", Detail: err.Error()})
		return
	}
	latest := strings.TrimPrefix(tag, "v")
	state := "up_to_date"
	if isNewerRelease(latest, current) {
		state = "update_available"
	}
	writeJSON(w, http.StatusOK, updateCheckDTO{Current: current, State: state, Latest: latest})
}

// fetchLatestTag reads the tag_name of the latest release from a GitHub-style
// releases API endpoint.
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

// isNewerRelease reports whether a > b by numeric dotted-segment comparison.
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
