package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// TestEncodeRejectsBadInputBeforeProbingFFmpeg pins that every input rejection
// happens in the facade: these tests run on machines without ffmpeg, so an error
// that is not ErrEncodeInput would mean ffmpeg was probed first.
func TestEncodeRejectsBadInputBeforeProbingFFmpeg(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "clip.mp4")
	if err := os.WriteFile(file, []byte("not really a video"), 0o600); err != nil {
		t.Fatalf("fixture: %v", err)
	}

	cases := []struct {
		name string
		req  EncodeRequest
	}{
		{"neither", EncodeRequest{}},
		{"both", EncodeRequest{Directory: dir, File: file}},
		{"relative dir", EncodeRequest{Directory: "media"}},
		{"relative file", EncodeRequest{File: "media/clip.mp4"}},
		{"missing", EncodeRequest{File: filepath.Join(dir, "nope.mp4")}},
		{"file as directory", EncodeRequest{Directory: file}},
		{"directory as file", EncodeRequest{File: dir}},
	}
	for _, tc := range cases {
		if _, err := Encode(context.Background(), tc.req, EncodeOptions{}, nil); !errors.Is(err, ErrEncodeInput) {
			t.Errorf("%s: err = %v, want ErrEncodeInput", tc.name, err)
		}
	}
}

// TestEncodeRejectsBadOptionsBeforeProbingFFmpeg covers the option vocabulary.
func TestEncodeRejectsBadOptionsBeforeProbingFFmpeg(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name string
		opts EncodeOptions
	}{
		{"unknown encoder", EncodeOptions{Encoder: "vp9"}},
		{"quality above range", EncodeOptions{Quality: MaxEncodeQuality + 1}},
		{"quality below range", EncodeOptions{Quality: -1}},
		{"gop negative", EncodeOptions{GOPSeconds: -1}},
		{"gop too long", EncodeOptions{GOPSeconds: MaxEncodeGOPSeconds + 1}},
		{"lookahead too deep", EncodeOptions{Lookahead: MaxEncodeLookahead + 1}},
		{"lookahead negative", EncodeOptions{Lookahead: -1}},
		{"bframes too many", EncodeOptions{BFrames: MaxEncodeBFrames + 1}},
		{"bframes negative", EncodeOptions{BFrames: -1}},
		{"suffix with a separator", EncodeOptions{Suffix: "av1/evil"}},
		{"overlong suffix", EncodeOptions{Suffix: string(make([]byte, 80))}},
		{"bad extension", EncodeOptions{Extensions: []string{"mkv!"}}},
		{"too many extensions", EncodeOptions{Extensions: make([]string, MaxEncodeExtensions+1)}},
		{"shell device", EncodeOptions{Devices: []string{"1; rm -rf /"}}},
		{"relative device", EncodeOptions{Devices: []string{"renderD128"}}},
		{"too many devices", EncodeOptions{Devices: make([]string, MaxEncodeDevices+1)}},
		{"remove original on dry run", EncodeOptions{DryRun: true, RemoveOriginal: true}},
	}
	for _, tc := range cases {
		if _, err := Encode(context.Background(), EncodeRequest{Directory: dir}, tc.opts, nil); !errors.Is(err, ErrEncodeOptions) {
			t.Errorf("%s: err = %v, want ErrEncodeOptions", tc.name, err)
		}
	}
}

// TestNormalizeEncodeDevicesAcceptsRealDevices pins the device grammar: render
// nodes and bare GPU indices pass, everything else is refused.
func TestNormalizeEncodeDevicesAcceptsRealDevices(t *testing.T) {
	got, err := normalizeEncodeDevices([]string{"/dev/dri/renderD128", " 0 ", "/dev/dri/card0"})
	if err != nil {
		t.Fatalf("devices: %v", err)
	}
	want := []string{"/dev/dri/renderD128", "0", "/dev/dri/card0"}
	if len(got) != len(want) {
		t.Fatalf("devices = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("devices = %v, want %v", got, want)
		}
	}
}

// TestNormalizeEncodeEncoder maps the CLI vocabulary and refuses the rest.
func TestNormalizeEncodeEncoder(t *testing.T) {
	for in, want := range map[string]string{
		"":          "auto",
		"auto":      "auto",
		"QSV":       "qsv",
		"av1_qsv":   "av1_qsv",
		"nvenc":     "nvenc",
		" av1_amf ": "av1_amf",
	} {
		got, err := normalizeEncodeEncoder(in)
		if err != nil {
			t.Fatalf("%q: %v", in, err)
		}
		if got != want {
			t.Fatalf("normalizeEncodeEncoder(%q) = %q, want %q", in, got, want)
		}
	}
	if _, err := normalizeEncodeEncoder("hevc"); !errors.Is(err, ErrEncodeOptions) {
		t.Fatalf("hevc: err = %v, want ErrEncodeOptions", err)
	}
}

// TestNormalizeEncodeExtensionsStripsDots proves the filter accepts "mp4" and
// ".MP4" alike and normalizes to lowercase.
func TestNormalizeEncodeExtensionsStripsDots(t *testing.T) {
	got, err := normalizeEncodeExtensions([]string{"MP4", ".mkv", " webm "})
	if err != nil {
		t.Fatalf("extensions: %v", err)
	}
	want := []string{"mp4", "mkv", "webm"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("extensions = %v, want %v", got, want)
		}
	}
}

// TestEncodeOutputMustBeAbsolute keeps the destination in the caller's hands: a
// relative output directory would resolve against the process CWD.
func TestEncodeOutputMustBeAbsolute(t *testing.T) {
	dir := t.TempDir()
	_, err := Encode(context.Background(), EncodeRequest{Directory: dir, OutputDirectory: "out"}, EncodeOptions{}, nil)
	if !errors.Is(err, ErrEncodeInput) {
		t.Fatalf("relative output: err = %v, want ErrEncodeInput", err)
	}
}
