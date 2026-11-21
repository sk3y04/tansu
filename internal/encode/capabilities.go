package encode

import (
	"context"
	"sort"
)

// Capabilities describes what this machine can encode with right now: which
// ffmpeg is used, which AV1 backends it actually exposes, and the default device
// set each backend would pick. It exists so a caller with an interface (the
// desktop shell) can offer only choices that would really work, instead of
// letting a user pick a backend the ffmpeg build does not have.
type Capabilities struct {
	// FFmpeg is the resolved ffmpeg binary path.
	FFmpeg string
	// Encoders holds canonical short names ("qsv", "amf", "nvenc") for the
	// backends this ffmpeg build reports, sorted.
	Encoders []string
	// Devices maps a short encoder name to the render nodes (QSV/AMF) or GPU
	// indices (NVENC) that backend would use by default.
	Devices map[string][]string
}

// ProbeCapabilities probes ffmpeg and the render nodes. It is read-only and safe to
// call from a UI thread; it fails when ffmpeg or ffprobe cannot be resolved.
func ProbeCapabilities(ctx context.Context) (Capabilities, error) {
	ffmpeg, _, err := resolveBinaries()
	if err != nil {
		return Capabilities{}, err
	}
	available, err := availableEncoders(ctx, ffmpeg, nil)
	if err != nil {
		return Capabilities{}, err
	}
	nodes := detectRenderNodes("/dev/dri", "/sys")

	out := Capabilities{FFmpeg: ffmpeg, Devices: map[string][]string{}}
	for short, codec := range map[string]string{
		"qsv":   EncoderQSV,
		"amf":   EncoderAMF,
		"nvenc": EncoderNVENC,
	} {
		if !available[codec] {
			continue
		}
		out.Encoders = append(out.Encoders, short)
		out.Devices[short] = selectDevices(codec, nodes)
	}
	sort.Strings(out.Encoders)
	return out, nil
}
