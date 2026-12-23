package app

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/sk3y04/provenance-engine/internal/encode"
	"github.com/sk3y04/provenance-engine/internal/event"
)

// EncodeBackendDTO is one backend probe result.
type EncodeBackendDTO struct {
	Name      string   `json:"name"`
	Available bool     `json:"available"`
	Devices   []string `json:"devices,omitempty"`
	Reason    string   `json:"reason,omitempty"`
}

// EncodeJobInput is the create-encode-job payload.
type EncodeJobInput struct {
	Source         string `json:"source"`
	Encoder        string `json:"encoder"`
	Device         string `json:"device,omitempty"`
	Quality        *int   `json:"quality,omitempty"`
	Suffix         string `json:"suffix,omitempty"`
	RemoveOriginal bool   `json:"removeOriginal,omitempty"`
	DryRun         bool   `json:"dryRun,omitempty"`
}

// EncodePlan is the validated encode request.
type EncodePlan struct {
	Source  string
	Encoder string
	opts    encode.Options
}

var defaultEncodeExts = []string{"mp4", "mkv", "mov", "avi", "ts", "webm"}

// EncodeBackends probes ffmpeg encoders and reports the contract enum.
func (s *Service) EncodeBackends(ctx context.Context) ([]EncodeBackendDTO, error) {
	caps, err := encode.ProbeCapabilities(ctx)
	if err != nil {
		return nil, fmt.Errorf("probe encoders: %w", err)
	}
	available := map[string]bool{}
	for _, name := range caps.Encoders {
		available[name] = true
	}
	backends := []EncodeBackendDTO{}
	for _, name := range []string{"qsv", "amf", "nvenc", "x264"} {
		b := EncodeBackendDTO{Name: name, Available: available[name]}
		if !b.Available {
			b.Reason = "not reported by this ffmpeg build"
		}
		if devs, ok := caps.Devices[name]; ok && len(devs) > 0 {
			b.Devices = devs
		}
		backends = append(backends, b)
	}
	return backends, nil
}

// PlanEncode validates an encode request and resolves its opaque source id.
func (s *Service) PlanEncode(in EncodeJobInput) (EncodePlan, error) {
	source := strings.TrimSpace(in.Source)
	encoder := strings.ToLower(strings.TrimSpace(in.Encoder))
	if source == "" || encoder == "" {
		return EncodePlan{}, NewError("validation", "source and encoder are required")
	}
	path, _, ok := s.ResolveFilePath(source)
	if !ok {
		return EncodePlan{}, NewError("not_found", "unknown source")
	}
	opts := encode.Options{
		Encoder:        in.Encoder,
		Suffix:         in.Suffix,
		RemoveOriginal: in.RemoveOriginal,
		Recursive:      true,
		Ext:            defaultEncodeExts,
	}
	if in.Device != "" {
		opts.Devices = []string{in.Device}
	}
	if in.Quality != nil {
		if *in.Quality < 1 || *in.Quality > 51 {
			return EncodePlan{}, NewError("validation", "quality must be 1..51")
		}
		opts.Quality = *in.Quality
	} else {
		opts.Quality = 24
	}
	if fi, err := os.Stat(path); err == nil && !fi.IsDir() {
		opts.File = path
	} else {
		opts.Dir = path
	}
	return EncodePlan{Source: source, Encoder: encoder, opts: opts}, nil
}

type commandSink struct {
	mu       sync.Mutex
	commands []string
}

func (c *commandSink) Emit(_ context.Context, e event.Event) {
	if e.Kind != event.KindInfo || e.Reason != event.ReasonDryRun {
		return
	}
	detail := e.Detail
	if idx := strings.Index(detail, "ffmpeg "); idx >= 0 {
		detail = detail[idx:]
	}
	c.mu.Lock()
	c.commands = append(c.commands, detail)
	c.mu.Unlock()
}

// RunEncodeDry returns the ffmpeg commands a plan would execute.
func (s *Service) RunEncodeDry(ctx context.Context, plan EncodePlan) ([]string, error) {
	collector := &commandSink{}
	opts := plan.opts
	opts.DryRun = true
	opts.Events = collector
	if _, err := encode.Run(ctx, opts, nil); err != nil {
		return nil, NewError("validation", "dry run: "+err.Error())
	}
	collector.mu.Lock()
	defer collector.mu.Unlock()
	if collector.commands == nil {
		return []string{}, nil
	}
	return append([]string(nil), collector.commands...), nil
}

// RunEncode executes an encode plan with event progress.
func (s *Service) RunEncode(ctx context.Context, plan EncodePlan, sink event.Sink) (total, succeeded int, err error) {
	opts := plan.opts
	opts.Events = sink
	res, err := encode.Run(ctx, opts, nil)
	if err != nil {
		return 0, 0, err
	}
	return res.Total, res.Succeeded, nil
}
