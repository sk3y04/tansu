package config

// The flag-defaults file: a JSON object mapping long flag names to string
// values, applied as defaults for any flag the command line did not set. It
// gives operators one place to keep their preferred transfer defaults instead
// of retyping flags.

import (
	"encoding/json"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
)

// FlagConfigFileName is the file name of the default flag-defaults location.
const FlagConfigFileName = "config.json"

// DefaultFlagConfigPath returns the XDG settings location for flag defaults:
// $XDG_CONFIG_HOME/provenance/config.json, falling back to
// ~/.config/provenance/config.json. When no home directory can be determined
// it returns the bare file name, mirroring the TUI settings resolution.
func DefaultFlagConfigPath() string {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "provenance", FlagConfigFileName)
	}
	if us, err := user.Current(); err == nil && us.HomeDir != "" {
		return filepath.Join(us.HomeDir, ".config", "provenance", FlagConfigFileName)
	}
	return FlagConfigFileName
}

// LoadFlagDefaults reads a flag-defaults file: a JSON object whose keys are
// long flag names and whose values are flag strings. JSON booleans and numbers
// are normalized to the text cobra's Set expects ("true", "4"); null values are
// dropped. A malformed file is reported with its path.
func LoadFlagDefaults(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read flag config: %w", err)
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("parse flag config %s: %w", path, err)
	}
	out := make(map[string]string, len(raw))
	for key, value := range raw {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		switch val := value.(type) {
		case string:
			out[key] = val
		case bool:
			out[key] = strconv.FormatBool(val)
		case float64:
			out[key] = strconv.FormatFloat(val, 'f', -1, 64)
		case nil:
			// A null entry is an explicit "no value": drop it.
		default:
			return nil, fmt.Errorf("flag config %s: key %q is not a string, boolean or number", path, key)
		}
	}
	return out, nil
}
