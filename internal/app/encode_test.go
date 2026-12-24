package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sk3y04/tansu/internal/config"
	"github.com/sk3y04/tansu/internal/encode"
)

func TestBuildEncodeBackendsReportsMissingDRINodes(t *testing.T) {
	backends := buildEncodeBackends(encode.Capabilities{
		Encoders: []string{"qsv", "nvenc"},
		Devices: map[string][]string{
			"qsv":   nil,
			"nvenc": {"0"},
		},
	})

	byName := make(map[string]EncodeBackendDTO, len(backends))
	for _, b := range backends {
		byName[b.Name] = b
	}

	qsv := byName["qsv"]
	if !qsv.Available {
		t.Fatalf("qsv should be available: %+v", qsv)
	}
	if len(qsv.Devices) != 0 {
		t.Fatalf("qsv devices = %v, want empty", qsv.Devices)
	}
	if !strings.Contains(qsv.Reason, "/dev/dri") {
		t.Fatalf("qsv reason = %q, want /dev/dri guidance", qsv.Reason)
	}

	nvenc := byName["nvenc"]
	if !nvenc.Available || len(nvenc.Devices) != 1 || nvenc.Devices[0] != "0" || nvenc.Reason != "" {
		t.Fatalf("unexpected nvenc backend: %+v", nvenc)
	}

	amf := byName["amf"]
	if amf.Available || amf.Reason == "" {
		t.Fatalf("unexpected amf backend: %+v", amf)
	}
}

func TestBuildEncodeBackendsClearsReasonWhenDevicesPresent(t *testing.T) {
	backends := buildEncodeBackends(encode.Capabilities{
		Encoders: []string{"qsv"},
		Devices: map[string][]string{
			"qsv": {"/dev/dri/renderD128", "/dev/dri/renderD129"},
		},
	})

	var qsv EncodeBackendDTO
	for _, b := range backends {
		if b.Name == "qsv" {
			qsv = b
		}
	}
	if !qsv.Available || len(qsv.Devices) != 2 || qsv.Reason != "" {
		t.Fatalf("unexpected qsv backend: %+v", qsv)
	}
}

func TestPlanEncodeSupportsNamedRootsAndRefusesFilesystemRoot(t *testing.T) {
	base := t.TempDir()
	downloads := filepath.Join(base, "downloads")
	media := filepath.Join(base, "media")
	sub := filepath.Join(media, "clips")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	clip := filepath.Join(sub, "sample.mp4")
	if err := os.WriteFile(clip, []byte("vid"), 0o644); err != nil {
		t.Fatal(err)
	}

	fsRoot := string(os.PathSeparator)
	if vol := filepath.VolumeName(base); vol != "" {
		fsRoot = vol + string(os.PathSeparator)
	}

	s := NewService(ServiceConfig{
		SessionConfig: config.Config{OutputDir: downloads},
		DownloadRoots: map[string]string{
			"media":      media,
			FileRootHost: fsRoot,
		},
		VaultRoot: filepath.Join(base, "vault"),
	})

	plan, err := s.PlanEncode(EncodeJobInput{Source: "media", Encoder: "qsv"})
	if err != nil {
		t.Fatalf("PlanEncode named root: %v", err)
	}
	if plan.opts.Dir != media || plan.opts.File != "" {
		t.Fatalf("named root plan = %+v, want Dir=%q", plan.opts, media)
	}

	fileID := EncodeFileID("media", "clips/sample.mp4")
	plan, err = s.PlanEncode(EncodeJobInput{Source: fileID, Encoder: "qsv"})
	if err != nil {
		t.Fatalf("PlanEncode file in named root: %v", err)
	}
	if plan.opts.File != clip {
		t.Fatalf("file plan = %+v, want File=%q", plan.opts, clip)
	}

	if _, err := s.PlanEncode(EncodeJobInput{Source: FileRootHost, Encoder: "qsv"}); err == nil {
		t.Fatal("encoding bare filesystem root should be rejected")
	}
}
