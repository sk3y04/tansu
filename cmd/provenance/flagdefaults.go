package main

// applyFlagDefaults implements the flag-defaults file: JSON settings that
// supply values for any flag the command line did not set. The file is the
// --config path when given, otherwise the XDG default location. A missing
// default file is not an error; a missing --config file is.

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/sk3y04/provenance-engine/internal/config"
)

func applyFlagDefaults(cmd *cobra.Command, configPath string) ([]string, error) {
	path := strings.TrimSpace(configPath)
	explicit := path != ""
	if !explicit {
		path = config.DefaultFlagConfigPath()
	}
	defaults, err := config.LoadFlagDefaults(path)
	if err != nil {
		switch {
		case explicit:
			return nil, err
		case errors.Is(err, fs.ErrNotExist):
			// No default config file: staying quiet is the point of a default.
			return nil, nil
		default:
			// A malformed default file degrades to a warning, never to a dead
			// command; an explicit --config is the operator's own file and
			// already errored above.
			return []string{fmt.Sprintf("flag config %s ignored: %v", path, err)}, nil
		}
	}
	var warnings []string
	for key, value := range defaults {
		f := cmd.Flags().Lookup(key)
		if f == nil || f.Changed {
			continue
		}
		if serr := cmd.Flags().Set(key, value); serr != nil {
			warnings = append(warnings, fmt.Sprintf("--%s: %v", key, serr))
		}
	}
	// Map iteration is random; warnings must be deterministic for tests and
	// for anyone comparing runs.
	sort.Strings(warnings)
	return warnings, nil
}

// reportFlagConfigWarnings prints applyFlagDefaults warnings once per run.
func reportFlagConfigWarnings(warnings []string) {
	for _, w := range warnings {
		fmt.Fprintf(os.Stderr, "[provenance] warning: flag config: %s\n", w)
	}
}
