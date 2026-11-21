package extractor

import (
	"path/filepath"
	"strings"
	"testing"
)

// TestOutputTemplateStaysInsideTheOutputDir proves a template cannot place files
// outside the directory the caller authorized. The %(...)s fields are yt-dlp's;
// only the literal text can be judged here, and that is what is judged.
func TestOutputTemplateStaysInsideTheOutputDir(t *testing.T) {
	out := t.TempDir()

	good := map[string]string{
		"%(uploader)s/%(title)s.%(ext)s": "uploader/title",
		"sub/%(title)s.%(ext)s":          "sub",
	}
	for tmpl := range good {
		got, err := renderYtdlpOutputTemplate(out, YtdlpOptions{OutputTemplate: tmpl})
		if err != nil {
			t.Errorf("%q: %v", tmpl, err)
			continue
		}
		if !strings.HasPrefix(got, out) {
			t.Errorf("%q: %q is outside the output dir", tmpl, got)
		}
	}

	bad := []string{
		"/tmp/%(title)s.%(ext)s",
		"../escape/%(title)s.%(ext)s",
		"a/../../escape/%(title)s.%(ext)s",
		`C:\media\%(title)s.%(ext)s`,
		`\\server\share\%(title)s.%(ext)s`,
		"a/./b/%(title)s.%(ext)s",
	}
	for _, tmpl := range bad {
		if _, err := renderYtdlpOutputTemplate(out, YtdlpOptions{OutputTemplate: tmpl}); err == nil {
			t.Errorf("%q: want a refusal", tmpl)
		}
	}
}

// TestOutputLayoutPresetsStayInsideTheOutputDir keeps the preset path covered: a
// layout is a fixed vocabulary and every arm lands under the output directory.
func TestOutputLayoutPresetsStayInsideTheOutputDir(t *testing.T) {
	out := t.TempDir()
	for _, layout := range []string{"", "creator", "flat", "site", "date", "unknown"} {
		got, err := renderYtdlpOutputTemplate(out, YtdlpOptions{OutputLayout: layout})
		if err != nil {
			t.Fatalf("%q: %v", layout, err)
		}
		if !strings.HasPrefix(got, out) {
			t.Errorf("%q: %q is outside the output dir", layout, got)
		}
	}
	if got, _ := renderYtdlpOutputTemplate(out, YtdlpOptions{OutputLayout: "flat"}); got != filepath.Join(out, "%(title)s.%(ext)s") {
		t.Errorf("flat layout = %q", got)
	}
}
