package webapi

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/sk3y04/provenance-engine/internal/encode"
	"github.com/sk3y04/provenance-engine/internal/event"
)

// Encode (M5). Encode jobs are background tasks like library tasks, but the
// contract gives them dedicated routes and their own event vocabulary, so they
// carry a small registry (for list/get) and stream EncodeJobEvent frames onto
// the SSE hub under a synthetic encode-* id. A dry run is synchronous: it
// returns the exact ffmpeg commands without executing or registering a job.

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

type encodeJobInput struct {
	Source         string `json:"source"`
	Encoder        string `json:"encoder"`
	Device         string `json:"device,omitempty"`
	Quality        *int   `json:"quality,omitempty"`
	Suffix         string `json:"suffix,omitempty"`
	RemoveOriginal bool   `json:"removeOriginal,omitempty"`
	DryRun         bool   `json:"dryRun,omitempty"`
}

// encodeEventPayload is the contract's EncodeJobEvent. It stamps its own
// monotonic sequence through the hub's sequenceSetter.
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

// encodeJob is the durable-ish in-memory record of one encode job.
type encodeJob struct {
	dto       encodeJobDTO
	createdAt time.Time
	cancel    context.CancelFunc
}

// encodeSink bridges encode's internal events onto the SSE hub and keeps the
// job's live counters current.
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
	// KindStageChanged and KindInfo are not part of the contract's EncodeJobEvent
	// vocabulary; the dry-run command capture reads KindInfo separately.
}

func (s *encodeSink) refreshProgress() {
	if s.job.dto.FilesTotal > 0 {
		s.job.dto.Progress = float64(s.job.dto.FilesDone) / float64(s.job.dto.FilesTotal)
	}
}

func (s *encodeSink) publish(payload *encodeEventPayload) {
	_ = s.hub.Publish(s.id, payload.Kind, payload, false)
}

// commandSink captures dry-run ffmpeg commands (narrated as KindInfo events
// carrying ReasonDryRun).
type commandSink struct {
	mu       sync.Mutex
	commands []string
}

func (c *commandSink) Emit(_ context.Context, e event.Event) {
	if e.Kind != event.KindInfo || e.Reason != event.ReasonDryRun {
		return
	}
	// Detail reads "dry-run (<encoder>): ffmpeg <args>"; keep the command tail.
	detail := e.Detail
	if idx := strings.Index(detail, "ffmpeg "); idx >= 0 {
		detail = detail[idx:]
	}
	c.mu.Lock()
	c.commands = append(c.commands, detail)
	c.mu.Unlock()
}

func (s *Server) handleEncodeBackends(w http.ResponseWriter, _ *http.Request) {
	caps, err := encode.ProbeCapabilities(context.Background())
	if err != nil {
		writeError(w, internalErr("probe encoders: "+err.Error()))
		return
	}
	available := map[string]bool{}
	for _, name := range caps.Encoders {
		available[name] = true
	}
	// The contract's backend enum is fixed; report availability for each. The
	// encode package targets AV1 hardware encoders (qsv/amf/nvenc); x264 is
	// reported but not yet implemented, so it is never available.
	backends := []encodeBackendDTO{}
	for _, name := range []string{"qsv", "amf", "nvenc", "x264"} {
		b := encodeBackendDTO{Name: name, Available: available[name]}
		if !b.Available {
			b.Reason = "not reported by this ffmpeg build"
		}
		if devs, ok := caps.Devices[name]; ok && len(devs) > 0 {
			b.Devices = devs
		}
		backends = append(backends, b)
	}
	writeJSON(w, http.StatusOK, map[string]any{"backends": backends})
}

type encodeBackendDTO struct {
	Name      string   `json:"name"`
	Available bool     `json:"available"`
	Devices   []string `json:"devices,omitempty"`
	Reason    string   `json:"reason,omitempty"`
}

func (s *Server) handleCreateEncodeJob(w http.ResponseWriter, r *http.Request) {
	req, err := decodeJSON[encodeJobInput](r, defaultBodyLimit)
	if err != nil {
		writeError(w, err)
		return
	}
	source := strings.TrimSpace(req.Source)
	encoder := strings.ToLower(strings.TrimSpace(req.Encoder))
	if source == "" || encoder == "" {
		writeError(w, &APIError{Code: CodeValidation, Message: "source and encoder are required", Status: http.StatusBadRequest})
		return
	}
	// Resolve the opaque source to a path under the download roots.
	path, _, ok := s.resolveFilePath(source)
	if !ok {
		writeError(w, &APIError{Code: CodeNotFound, Message: "unknown source", Status: http.StatusNotFound})
		return
	}
	opts, err := s.encodeOptions(*req, path)
	if err != nil {
		writeError(w, err)
		return
	}
	if req.DryRun {
		collector := &commandSink{}
		dryOpts := opts
		dryOpts.DryRun = true
		dryOpts.Events = collector
		if _, derr := encode.Run(r.Context(), dryOpts, nil); derr != nil {
			writeError(w, &APIError{Code: CodeValidation, Message: "dry run: " + derr.Error(), Status: http.StatusBadRequest})
			return
		}
		commands := collector.commands
		if commands == nil {
			commands = []string{}
		}
		writeJSON(w, http.StatusAccepted, encodeJobRefDTO{JobID: "", DryRun: true, Commands: commands})
		return
	}
	// Background job.
	id := newEncodeJobID()
	job := &encodeJob{
		dto:       encodeJobDTO{JobID: id, Status: "queued", Source: source, Encoder: encoder},
		createdAt: time.Now().UTC(),
	}
	ctx, cancel := context.WithCancel(context.Background())
	job.cancel = cancel
	s.encodeJobsMu.Lock()
	s.encodeJobs[id] = job
	s.encodeJobsMu.Unlock()
	sink := &encodeSink{hub: s.hub, id: id, job: job, mu: &s.encodeJobsMu}
	go func() {
		defer cancel()
		s.encodeJobsMu.Lock()
		job.dto.Status = "running"
		s.encodeJobsMu.Unlock()
		runOpts := opts
		runOpts.Events = sink
		res, rerr := encode.Run(ctx, runOpts, nil)
		s.encodeJobsMu.Lock()
		if rerr != nil {
			job.dto.Status = "failed"
			job.dto.Error = rerr.Error()
		} else {
			job.dto.Status = "completed"
			job.dto.FilesTotal = res.Total
			job.dto.FilesDone = res.Succeeded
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
	}()
	writeJSON(w, http.StatusAccepted, encodeJobRefDTO{JobID: id})
}

func (s *Server) encodeOptions(req encodeJobInput, path string) (encode.Options, error) {
	opts := encode.Options{
		Encoder:        req.Encoder,
		Suffix:         req.Suffix,
		RemoveOriginal: req.RemoveOriginal,
		Recursive:      true,
		Ext:            defaultEncodeExts,
	}
	if req.Device != "" {
		opts.Devices = []string{req.Device}
	}
	if req.Quality != nil {
		if *req.Quality < 1 || *req.Quality > 51 {
			return encode.Options{}, &APIError{Code: CodeValidation, Message: "quality must be 1..51", Status: http.StatusBadRequest}
		}
		opts.Quality = *req.Quality
	} else {
		opts.Quality = 24
	}
	// A directory source encodes in place; a file source encodes that one file.
	if fi, err := os.Stat(path); err == nil && !fi.IsDir() {
		opts.File = path
	} else {
		opts.Dir = path
	}
	// Encode in place by default (OutDir empty -> the source directory).
	return opts, nil
}

var defaultEncodeExts = []string{"mp4", "mkv", "mov", "avi", "ts", "webm"}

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
