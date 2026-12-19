package extractor

import (
	"os"
	"strings"

	"path/filepath"

	"github.com/sk3y04/provenance-engine/internal/downloader"
)

// downloadClientFor builds the shared HTTP download client with the caller's
// transfer options applied. An empty proxyURL keeps the default environment
// proxy behaviour; a set one routes every media download through the proxy
// and lifts the private-network guards.
func downloadClientFor(proxyURL string, speedLimit int64, progress downloader.ProgressReporter) (*downloader.Client, error) {
	dl := downloader.New()
	dl.SpeedLimit = speedLimit
	dl.Progress = progress
	if proxyURL != "" {
		if err := dl.UseProxy(proxyURL); err != nil {
			return nil, err
		}
	}
	return dl, nil
}

var sanitizeReplacer = strings.NewReplacer(
	"/", "_", "\\", "_", ":", "_", "*", "_",
	"?", "_", "\"", "_", "<", "_", ">", "_", "|", "_",
	"\n", " ", "\r", " ", "\t", " ",
)

func firstFailedURL(m map[string]string) string {
	for k := range m {
		return k
	}
	return ""
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func sanitizeFilename(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return ""
	}
	out := sanitizeReplacer.Replace(name)
	if len(out) > 200 {
		ext := filepath.Ext(out)
		out = out[:200-len(ext)] + ext
	}
	return out
}

func writeFile(dest string, content []byte) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	return os.WriteFile(dest, content, 0o644)
}

func sanitizeErrorBody(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 200 {
		s = s[:200] + "..."
	}
	repl := strings.NewReplacer("\n", " ", "\r", " ", "\t", " ")
	return repl.Replace(s)
}
