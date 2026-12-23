// Package version is the single source of truth for the provenance version
// stamped into the CLI, capture manifests, archive revisions and API responses.
package version

import "strings"

// Build metadata. Release builds override these with -ldflags -X; unstamped
// builds report conservative placeholders rather than empty strings.
var (
	// Version is the release version without a leading "v".
	Version = "0.12.0"
	// Commit is the source revision the binary was built from.
	Commit = "unknown"
	// BuildDate is the UTC timestamp of the build.
	BuildDate = "unknown"
)

// String returns the human-readable version line used by the CLI, API and
// diagnostics. It keeps Version first so substring checks and semver parsers
// that read the leading token keep working.
func String() string {
	v := strings.TrimSpace(Version)
	if v == "" {
		v = "dev"
	}
	parts := []string{v}
	if c := strings.TrimSpace(Commit); c != "" && c != "unknown" {
		if len(c) > 7 {
			c = c[:7]
		}
		parts = append(parts, "commit "+c)
	}
	if d := strings.TrimSpace(BuildDate); d != "" && d != "unknown" {
		parts = append(parts, "built "+d)
	}
	return strings.Join(parts, " ")
}
