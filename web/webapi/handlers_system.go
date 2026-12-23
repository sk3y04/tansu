package webapi

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/sk3y04/tansu/internal/version"
)

// handleHealthz is the lightweight public liveness probe used by Docker and
// orchestrators. It does not touch disk or optional subsystems.
func (s *Server) handleHealthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}

// handleHealth is the public API health route: liveness plus the basics an
// operator needs to confirm they reached the right binary.
func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":        "ok",
		"uptimeSeconds": int64(time.Since(s.cfg.StartedAt).Seconds()),
		"version":       version.Version,
		"listenAddr":    s.cfg.ListenAddr,
		"authRequired":  s.cfg.Token != "",
	})
}

type versionResponse struct {
	Version string `json:"version"`
}

func (s *Server) handleVersion(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, versionResponse{Version: version.Version})
}

type capabilitiesResponse struct {
	Tools     []toolStatusDTO  `json:"tools"`
	Subsystem []SubsystemState `json:"subsystems"`
}

type toolStatusDTO struct {
	Name      string `json:"name"`
	Required  bool   `json:"required"`
	Available bool   `json:"available"`
}

// handleCapabilities reports the real ToolStatus from the engine plus the
// per-subsystem state machine. A nil engine (or a missing subsystem probe)
// degrades with a reason — the UI states why, never silently disables.
func (s *Server) handleCapabilities(w http.ResponseWriter, r *http.Request) {
	resp := capabilitiesResponse{Tools: []toolStatusDTO{}}
	for _, t := range s.app.Capabilities(r.Context()) {
		resp.Tools = append(resp.Tools, toolStatusDTO{Name: t.Name, Required: t.Required, Available: t.Available})
	}
	if s.cfg.Subsystems != nil {
		resp.Subsystem = s.cfg.Subsystems()
	} else {
		resp.Subsystem = []SubsystemState{{Subsystem: "downloads", State: "starting", Reason: "subsystem probe not wired"}}
	}
	writeJSON(w, http.StatusOK, resp)
}

type diagnosticsResponse struct {
	ExportedAt string           `json:"exportedAt"`
	Redacted   bool             `json:"redacted"`
	Version    string           `json:"version"`
	Tools      []toolStatusDTO  `json:"tools"`
	Subsystem  []SubsystemState `json:"subsystems"`
}

// handleDiagnostics exports a redacted bundle: version, tool availability and
// subsystem states. Secrets (token, cookie values, slskd keys) and raw paths
// never appear; the export is safe to attach to a bug report.
func (s *Server) handleDiagnostics(w http.ResponseWriter, r *http.Request) {
	caps := capabilitiesResponse{Tools: []toolStatusDTO{}}
	for _, t := range s.app.Capabilities(r.Context()) {
		caps.Tools = append(caps.Tools, toolStatusDTO{Name: t.Name, Required: t.Required, Available: t.Available})
	}
	if s.cfg.Subsystems != nil {
		caps.Subsystem = s.cfg.Subsystems()
	}
	writeJSON(w, http.StatusOK, diagnosticsResponse{
		ExportedAt: timeNowUTC(),
		Redacted:   true,
		Version:    version.Version,
		Tools:      caps.Tools,
		Subsystem:  caps.Subsystem,
	})
}

func timeNowUTC() string { return time.Now().UTC().Format(time.RFC3339) }

// handleGlobalEvents streams every job's events on one connection. Event
// names are the job-scoped kinds; data carries {jobId, sequence, ...JobEvent}.
// Last-Event-ID resume is per job: the hub replays each job's buffer after
// the id the client last saw.
func (s *Server) handleGlobalEvents(w http.ResponseWriter, r *http.Request) {
	frames, cancel := s.hub.GlobalSubscribe()
	defer cancel()
	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	heartbeat := time.NewTicker(heartbeatInterval)
	defer heartbeat.Stop()
	for {
		select {
		case ev, ok := <-frames:
			if !ok {
				return
			}
			var payload map[string]any
			if err := json.Unmarshal(ev.Frame.payload, &payload); err != nil {
				continue
			}
			payload["jobId"] = ev.JobID
			data, err := json.Marshal(payload)
			if err != nil {
				continue
			}
			_, _ = w.Write([]byte("id: " + itoa(uint64(ev.Frame.id)) + "\nevent: " + ev.Frame.name + "\ndata: " + string(data) + "\n\n"))
			_ = rc.Flush()
		case <-heartbeat.C:
			if _, err := w.Write([]byte(": heartbeat\n\n")); err != nil {
				return
			}
			_ = rc.Flush()
		case <-r.Context().Done():
			return
		}
	}
}

// handleJobEvents streams one job's events with Last-Event-ID resume and
// terminal close.
func (s *Server) handleJobEvents(w http.ResponseWriter, r *http.Request) {
	jobID := r.PathValue("id")
	if jobID == "" {
		writeError(w, &APIError{Code: CodeValidation, Message: "job id is required", Status: http.StatusBadRequest})
		return
	}
	frames, sub, cancel, err := s.hub.Subscribe(jobID, r.Header.Get("Last-Event-ID"))
	if err != nil {
		writeError(w, err)
		return
	}
	defer cancel()
	if sub.Overflow {
		// The subscriber was already behind when it attached: tell the client
		// to refetch job state and reconnect. Marshal keeps the path param
		// from injecting into the JSON (gosec G705).
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		data, err := json.Marshal(map[string]string{"jobId": jobID})
		if err != nil {
			data = []byte(`{"jobId":""}`)
		}
		_, _ = w.Write([]byte("event: resync\ndata: " + string(data) + "\n\n"))
		return
	}
	serveSSE(w, r, frames)
}
