package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/sk3y04/provenance-engine/internal/encode"
	"github.com/sk3y04/provenance-engine/internal/event"
)

// Encoding
// -----------------------------------------------------------------------------
//
// Encode transcodes local video files to hardware-accelerated AV1. It is the
// `provenance encode` command behind a typed surface: the same discovery,
// encoder resolution, device fan-out and dry-run behaviour, with a progress
// callback instead of terminal narration.
//
// Paths are the caller's. The engine reads a directory or a file it is given and
// writes next to the source (or into the output directory the caller names); it
// never accepts one from a remote party, and it never follows a path out of the
// tree it was pointed at.

// Errors a caller can distinguish without parsing strings.
var (
	// ErrEncodeInput rejects the source description: neither, both, relative, or
	// missing.
	ErrEncodeInput = errors.New("engine: invalid encode input")
	// ErrEncodeOptions rejects an out-of-vocabulary or out-of-range option.
	ErrEncodeOptions = errors.New("engine: invalid encode options")
)

// Encode bounds. They are the CLI's documented ranges, enforced at the facade so
// a bad value fails before ffmpeg is probed.
const (
	// MinEncodeQuality and MaxEncodeQuality bound the QSV global_quality scale.
	MinEncodeQuality = 1
	MaxEncodeQuality = 51
	// MaxEncodeGOPSeconds bounds the keyframe interval.
	MaxEncodeGOPSeconds = 60
	// MaxEncodeLookahead is QSV's ceiling.
	MaxEncodeLookahead = 100
	// MaxEncodeBFrames bounds the B-frame depth.
	MaxEncodeBFrames = 16
	// MaxEncodeExtensions bounds the extension list.
	MaxEncodeExtensions = 16
	// MaxEncodeDevices bounds the device list.
	MaxEncodeDevices = 8
)

// encodeDevicePattern accepts a render node or a bare GPU index and nothing else.
var encodeDevicePattern = regexp.MustCompile(`^(/dev/dri/[A-Za-z0-9._-]+|[0-9]{1,2})$`)

// encodeExtensionPattern accepts a lowercase extension without its dot.
var encodeExtensionPattern = regexp.MustCompile(`^[a-z0-9]{1,8}$`)

// EncodeRequest names the inputs. Exactly one of Directory or File is required.
type EncodeRequest struct {
	// Directory is a source directory to scan.
	Directory string
	// File is a single input video.
	File string
	// OutputDirectory receives the .mkv files; empty means next to each source.
	OutputDirectory string
}

// EncodeOptions is the transcode vocabulary.
//
// Zero values inherit the CLI's documented defaults: quality 30, keyframe
// interval 10s, look-ahead 100. BFrames is different: zero means no B-frames and
// is passed through, because it is a real choice rather than an absent value.
type EncodeOptions struct {
	// Encoder is "auto" (default), "qsv", "amf" or "nvenc".
	Encoder string
	// Quality is the QSV global_quality scale, 1..51.
	Quality int
	// Preset is the speed/efficiency hint, mapped per backend ("medium" default).
	Preset string
	// GOPSeconds is the keyframe interval in seconds.
	GOPSeconds float64
	// Lookahead is the look-ahead depth (QSV max 100).
	Lookahead int
	// BFrames is the B-frame depth; zero disables B-frames.
	BFrames int
	// Recursive recurses into subdirectories of Directory.
	Recursive bool
	// Extensions limits the inputs by extension (no leading dot).
	Extensions []string
	// Suffix is inserted before ".mkv"; empty means "av1-qN".
	Suffix string
	// Overwrite re-encodes inputs whose output already exists.
	Overwrite bool
	// RemoveOriginal deletes a source file after its encode succeeds. It is
	// refused together with DryRun.
	RemoveOriginal bool
	// DryRun prints the ffmpeg commands without encoding.
	DryRun bool
	// Devices pins render nodes (QSV/AMF) or GPU indices (NVENC).
	Devices []string
}

// EncodeProgress is one structured progress event.
type EncodeProgress struct {
	Kind    string
	Stage   string
	ItemRef string
	Written int64
	Total   int64
	Attempt int
	Reason  string
	Detail  string
	Err     string
}

// EncodeResult summarizes a batch.
type EncodeResult struct {
	Total           int
	Skipped         int
	Succeeded       int
	Failed          int
	OutputDirectory string
	Encoder         string
	Devices         int
	DryRun          bool
}

// EncodeBackends reports what this machine can encode with.
type EncodeBackends struct {
	FFmpeg string
	// Encoders are the canonical short names this ffmpeg build exposes.
	Encoders []string
	// Devices maps an encoder name to the devices it would use by default.
	Devices map[string][]string
}

// EncodeCapabilities probes ffmpeg, the AV1 backends it exposes, and the render
// nodes available to each. It is read-only.
func EncodeCapabilities(ctx context.Context) (EncodeBackends, error) {
	caps, err := encode.ProbeCapabilities(ctx)
	if err != nil {
		return EncodeBackends{}, err
	}
	return EncodeBackends{
		FFmpeg:   caps.FFmpeg,
		Encoders: caps.Encoders,
		Devices:  caps.Devices,
	}, nil
}

// Encode transcodes the requested inputs. progress, when non-nil, receives every
// structured event the batch produces; it is called from worker goroutines and
// must not block.
//
// The result is returned even when the batch reports failures, so a caller can
// show what did and did not convert.
func Encode(ctx context.Context, req EncodeRequest, opts EncodeOptions, progress func(EncodeProgress)) (EncodeResult, error) {
	dir, file, err := normalizeEncodeInput(req)
	if err != nil {
		return EncodeResult{}, err
	}
	encoder, err := normalizeEncodeEncoder(opts.Encoder)
	if err != nil {
		return EncodeResult{}, err
	}
	extensions, err := normalizeEncodeExtensions(opts.Extensions)
	if err != nil {
		return EncodeResult{}, err
	}
	devices, err := normalizeEncodeDevices(opts.Devices)
	if err != nil {
		return EncodeResult{}, err
	}
	if err := validateEncodeRange(opts); err != nil {
		return EncodeResult{}, err
	}
	outDir, err := normalizeEncodeOutput(req.OutputDirectory)
	if err != nil {
		return EncodeResult{}, err
	}

	batch := encode.Options{
		Dir:            dir,
		File:           file,
		Recursive:      opts.Recursive,
		Ext:            extensions,
		OutDir:         outDir,
		Suffix:         strings.TrimSpace(opts.Suffix),
		Overwrite:      opts.Overwrite,
		RemoveOriginal: opts.RemoveOriginal,
		Encoder:        encoder,
		Devices:        devices,
		Quality:        opts.Quality,
		Preset:         strings.TrimSpace(opts.Preset),
		GOPSeconds:     opts.GOPSeconds,
		Lookahead:      opts.Lookahead,
		BFrames:        opts.BFrames,
		DryRun:         opts.DryRun,
	}
	if progress != nil {
		batch.Events = encodeSink(func(_ context.Context, e event.Event) {
			progress(EncodeProgress{
				Kind:    string(e.Kind),
				Stage:   string(e.Stage),
				ItemRef: e.ItemRef,
				Written: e.Written,
				Total:   e.Total,
				Attempt: e.Attempt,
				Reason:  e.Reason,
				Detail:  e.Detail,
				Err:     errText(e.Err),
			})
		})
	}

	res, err := encode.Run(ctx, batch, nil)
	out := EncodeResult{
		Total:           res.Total,
		Skipped:         res.Skipped,
		Succeeded:       res.Succeeded,
		Failed:          res.Failed,
		OutputDirectory: res.OutDir,
		Encoder:         res.Encoder,
		Devices:         res.Devices,
		DryRun:          opts.DryRun,
	}
	if err != nil {
		return out, err
	}
	return out, nil
}

// encodeSink adapts a function to the internal event sink.
type encodeSink func(context.Context, event.Event)

func (s encodeSink) Emit(ctx context.Context, e event.Event) { s(ctx, e) }

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// normalizeEncodeInput validates that exactly one input is named, that it is
// absolute, and that it exists.
func normalizeEncodeInput(req EncodeRequest) (dir, file string, err error) {
	dir = strings.TrimSpace(req.Directory)
	file = strings.TrimSpace(req.File)
	switch {
	case dir == "" && file == "":
		return "", "", fmt.Errorf("%w: a directory or a file is required", ErrEncodeInput)
	case dir != "" && file != "":
		return "", "", fmt.Errorf("%w: a directory and a file are mutually exclusive", ErrEncodeInput)
	}
	target := dir
	if target == "" {
		target = file
	}
	if !filepath.IsAbs(target) {
		return "", "", fmt.Errorf("%w: %q is not absolute", ErrEncodeInput, target)
	}
	if strings.ContainsRune(target, 0) {
		return "", "", fmt.Errorf("%w: path contains a NUL byte", ErrEncodeInput)
	}
	info, statErr := os.Stat(target)
	if statErr != nil {
		return "", "", fmt.Errorf("%w: %s", ErrEncodeInput, statErr)
	}
	if dir != "" && !info.IsDir() {
		return "", "", fmt.Errorf("%w: %q is not a directory", ErrEncodeInput, dir)
	}
	if file != "" && info.IsDir() {
		return "", "", fmt.Errorf("%w: %q is a directory", ErrEncodeInput, file)
	}
	return filepath.Clean(dir), filepath.Clean(file), nil
}

// normalizeEncodeOutput validates the optional output directory. It does not have
// to exist yet; encode creates it.
func normalizeEncodeOutput(raw string) (string, error) {
	out := strings.TrimSpace(raw)
	if out == "" {
		return "", nil
	}
	if !filepath.IsAbs(out) {
		return "", fmt.Errorf("%w: output directory %q is not absolute", ErrEncodeInput, out)
	}
	if strings.ContainsRune(out, 0) {
		return "", fmt.Errorf("%w: output directory contains a NUL byte", ErrEncodeInput)
	}
	return filepath.Clean(out), nil
}

// normalizeEncodeEncoder maps a short name (or a full codec name) onto the CLI's
// vocabulary.
func normalizeEncodeEncoder(raw string) (string, error) {
	sel := strings.ToLower(strings.TrimSpace(raw))
	switch sel {
	case "", "auto":
		return "auto", nil
	case "qsv", "av1_qsv", "amf", "av1_amf", "nvenc", "av1_nvenc":
		return sel, nil
	default:
		return "", fmt.Errorf("%w: unknown encoder %q (want auto, qsv, amf or nvenc)", ErrEncodeOptions, raw)
	}
}

// normalizeEncodeExtensions validates the extension filter.
func normalizeEncodeExtensions(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	if len(raw) > MaxEncodeExtensions {
		return nil, fmt.Errorf("%w: at most %d extensions", ErrEncodeOptions, MaxEncodeExtensions)
	}
	out := make([]string, 0, len(raw))
	for _, ext := range raw {
		normalized := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(ext), "."))
		if !encodeExtensionPattern.MatchString(normalized) {
			return nil, fmt.Errorf("%w: %q is not an extension", ErrEncodeOptions, ext)
		}
		out = append(out, normalized)
	}
	return out, nil
}

// normalizeEncodeDevices validates pinned devices: a render node path or a GPU
// index, nothing that could be read as an argument.
func normalizeEncodeDevices(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	if len(raw) > MaxEncodeDevices {
		return nil, fmt.Errorf("%w: at most %d devices", ErrEncodeOptions, MaxEncodeDevices)
	}
	out := make([]string, 0, len(raw))
	for _, device := range raw {
		value := strings.TrimSpace(device)
		if !encodeDevicePattern.MatchString(value) {
			return nil, fmt.Errorf("%w: %q is not a render node or GPU index", ErrEncodeOptions, device)
		}
		out = append(out, value)
	}
	return out, nil
}

// validateEncodeRange bounds the numeric and textual knobs.
func validateEncodeRange(opts EncodeOptions) error {
	if opts.Quality != 0 && (opts.Quality < MinEncodeQuality || opts.Quality > MaxEncodeQuality) {
		return fmt.Errorf("%w: quality %d is outside %d..%d", ErrEncodeOptions, opts.Quality, MinEncodeQuality, MaxEncodeQuality)
	}
	if opts.GOPSeconds < 0 || opts.GOPSeconds > MaxEncodeGOPSeconds {
		return fmt.Errorf("%w: gop seconds %.3f is outside 0..%d", ErrEncodeOptions, opts.GOPSeconds, MaxEncodeGOPSeconds)
	}
	if opts.Lookahead < 0 || opts.Lookahead > MaxEncodeLookahead {
		return fmt.Errorf("%w: lookahead %d is outside 0..%d", ErrEncodeOptions, opts.Lookahead, MaxEncodeLookahead)
	}
	if opts.BFrames < 0 || opts.BFrames > MaxEncodeBFrames {
		return fmt.Errorf("%w: bframes %d is outside 0..%d", ErrEncodeOptions, opts.BFrames, MaxEncodeBFrames)
	}
	if preset := strings.TrimSpace(opts.Preset); len(preset) > 32 {
		return fmt.Errorf("%w: preset is longer than 32 characters", ErrEncodeOptions)
	}
	suffix := strings.TrimSpace(opts.Suffix)
	if len(suffix) > 64 {
		return fmt.Errorf("%w: suffix is longer than 64 characters", ErrEncodeOptions)
	}
	if suffix != "" && (strings.ContainsAny(suffix, `/\`) || strings.ContainsRune(suffix, 0)) {
		return fmt.Errorf("%w: suffix %q may not contain a path separator", ErrEncodeOptions, suffix)
	}
	if opts.RemoveOriginal && opts.DryRun {
		return fmt.Errorf("%w: --remove-original cannot be combined with a dry run", ErrEncodeOptions)
	}
	return nil
}
