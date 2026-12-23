package webapi

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/sk3y04/provenance-engine/internal/app"
)

type doctorReportDTO = app.DoctorReportDTO

func (s *Server) handleDoctor(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.app.Doctor(r.Context()))
}

type installEventDTO struct {
	Kind string `json:"kind"`
	Tool string `json:"tool,omitempty"`
	Line string `json:"line,omitempty"`
	OK   bool   `json:"ok"`
}

// handleInstall pre-warms yt-dlp and ffmpeg and reports the outcome as a
// one-shot SSE stream.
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
	statuses, installErr := s.app.InstallTools(ctx)
	for _, tool := range statuses {
		line := "missing"
		if tool.Available {
			line = "available"
		}
		emit("output", tool.Name, line, tool.Available)
	}
	if installErr != nil {
		emit("error", "", installErr.Error(), false)
	} else {
		emit("done", "", "tools ready", true)
	}
}

type updateCheckDTO = app.UpdateCheckDTO

const defaultUpdateCheckEndpoint = app.DefaultUpdateCheckEndpoint

func (s *Server) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	writeJSON(w, http.StatusOK, s.app.UpdateCheck(ctx, s.updateCheckEndpoint))
}
