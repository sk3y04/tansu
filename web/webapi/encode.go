package webapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"sync"
	"time"

	"github.com/sk3y04/provenance-engine/internal/app"
	"github.com/sk3y04/provenance-engine/internal/event"
)

// Encode jobs are background tasks with their own registry and SSE event
// vocabulary. Domain probing/planning/execution lives in internal/app.

type encodeJobDTO struct {
	JobID      string  `json:"jobId"`
	Status     string  `json:"status"`
	Source     string  `json:"source,omitempty"`
	Encoder    string  `json:"encoder,omitempty"`
	Progress   float64 `json:"progress,omitempty"`
	FilesDone  int     `json:"filesDone,omitempty"`
	FilesTotal int     `json:"filesTotal,omitempty"`
	Error      string  `json:"error,omitempty"`
}

type encodeJobListDTO struct {
	Jobs []encodeJobDTO `json:"jobs"`
}

type encodeJobRefDTO struct {
	JobID    string   `json:"jobId"`
	DryRun   bool     `json:"dryRun,omitempty"`
	Commands []string `json:"commands,omitempty"`
}

type encodeJobInput = app.EncodeJobInput
type encodeBackendDTO = app.EncodeBackendDTO

type encodeEventPayload struct {
	Kind     string  `json:"kind"`
	Sequence int64   `json:"sequence,omitempty"`
	Progress float64 `json:"progress,omitempty"`
	File     string  `json:"file,omitempty"`
	Reason   string  `json:"reason,omitempty"`
	Detail   string  `json:"detail,omitempty"`
	State    string  `json:"state,omitempty"`
}

func (p *encodeEventPayload) setSequence(id int64) { p.Sequence = id }

type encodeJob struct {
	dto       encodeJobDTO
	createdAt time.Time
	cancel    context.CancelFunc
}

type encodeSink struct {
	hub *Hub
	id  string
	job *encodeJob
	mu  *sync.Mutex
}

func (s *encodeSink) Emit(_ context.Context, e event.Event) {
	switch e.Kind {
	case event.KindItemDone:
		s.mu.Lock()
		s.job.dto.FilesDone++
		s.refreshProgress()
		s.mu.Unlock()
		s.publish(&encodeEventPayload{Kind: "file_done", File: e.ItemRef})
	case event.KindWarning:
		s.publish(&encodeEventPayload{Kind: "warning", Reason: e.Reason, Detail: e.Detail})
	case event.KindSummary:
		s.mu.Lock()
		if e.Summary != nil {
			s.job.dto.FilesTotal = int(e.Summary.Discovered)
			s.job.dto.FilesDone = int(e.Summary.Succeeded)
			s.refreshProgress()
		}
		s.mu.Unlock()
		s.publish(&encodeEventPayload{Kind: "summary", Detail: e.Detail})
	}
}

func (s *encodeSink) refreshProgress() {
	if s.job.dto.FilesTotal > 0 {
		s.job.dto.Progress = float64(s.job.dto.FilesDone) / float64(s.job.dto.FilesTotal)
	}
}

func (s *encodeSink) publish(payload *encodeEventPayload) {
	_ = s.hub.Publish(s.id, payload.Kind, payload, false)
}

func (s *Server) handleEncodeBackends(w http.ResponseWriter, r *http.Request) {
	backends, err := s.app.EncodeBackends(r.Context())
	if err != nil {
		writeError(w, internalErr(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"backends": backends})
}

func (s *Server) handleCreateEncodeJob(w http.ResponseWriter, r *http.Request) {
	req, err := decodeJSON[encodeJobInput](r, defaultBodyLimit)
	if err != nil {
		writeError(w, err)
		return
	}
	plan, err := s.app.PlanEncode(*req)
	if err != nil {
		writeError(w, err)
		return
	}
	if req.DryRun {
		commands, err := s.app.RunEncodeDry(r.Context(), plan)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusAccepted, encodeJobRefDTO{JobID: "", DryRun: true, Commands: commands})
		return
	}
	id := newEncodeJobID()
	job := &encodeJob{
		dto:       encodeJobDTO{JobID: id, Status: "queued", Source: plan.Source, Encoder: plan.Encoder},
		createdAt: time.Now().UTC(),
	}
	ctx, cancel := context.WithCancel(s.lifecycleCtx)
	job.cancel = cancel
	s.encodeJobsMu.Lock()
	s.encodeJobs[id] = job
	s.encodeJobsMu.Unlock()
	sink := &encodeSink{hub: s.hub, id: id, job: job, mu: &s.encodeJobsMu}
	s.goTask(func() {
		defer cancel()
		s.encodeJobsMu.Lock()
		job.dto.Status = "running"
		s.encodeJobsMu.Unlock()
		total, succeeded, rerr := s.app.RunEncode(ctx, plan, sink)
		s.encodeJobsMu.Lock()
		if rerr != nil {
			job.dto.Status = "failed"
			job.dto.Error = rerr.Error()
		} else {
			job.dto.Status = "completed"
			job.dto.FilesTotal = total
			job.dto.FilesDone = succeeded
			job.dto.Progress = 1
		}
		s.encodeJobsMu.Unlock()
		state := "completed"
		var errPayload *encodeEventPayload
		if rerr != nil {
			state = "failed"
			errPayload = &encodeEventPayload{Kind: "state", State: "failed", Detail: rerr.Error()}
		}
		if errPayload != nil {
			_ = s.hub.Publish(id, "state", errPayload, true)
		} else {
			_ = s.hub.Publish(id, "state", &encodeEventPayload{Kind: "state", State: state}, true)
		}
	})
	writeJSON(w, http.StatusAccepted, encodeJobRefDTO{JobID: id})
}

func (s *Server) handleListEncodeJobs(w http.ResponseWriter, _ *http.Request) {
	s.encodeJobsMu.Lock()
	jobs := make([]encodeJobDTO, 0, len(s.encodeJobs))
	for _, job := range s.encodeJobs {
		jobs = append(jobs, job.dto)
	}
	s.encodeJobsMu.Unlock()
	writeJSON(w, http.StatusOK, encodeJobListDTO{Jobs: jobs})
}

func (s *Server) handleGetEncodeJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.encodeJobsMu.Lock()
	job, ok := s.encodeJobs[id]
	var dto encodeJobDTO
	if ok {
		dto = job.dto
	}
	s.encodeJobsMu.Unlock()
	if !ok {
		writeError(w, &APIError{Code: CodeNotFound, Message: "no such encode job", Status: http.StatusNotFound})
		return
	}
	writeJSON(w, http.StatusOK, dto)
}

func (s *Server) handleEncodeJobEvents(w http.ResponseWriter, r *http.Request) {
	s.handleJobEvents(w, r)
}

func newEncodeJobID() string {
	buf := make([]byte, 4)
	_, _ = rand.Read(buf)
	return "encode-" + time.Now().UTC().Format("20060102-150405") + "-" + hex.EncodeToString(buf)
}
