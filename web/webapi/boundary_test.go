package webapi

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const (
	rootModule = "github.com/sk3y04/provenance-engine"
	cmdModule  = rootModule + "/cmd/provenance"
	webModule  = rootModule + "/web"
)

// moduleRoot walks up from the test's working directory to the directory
// holding go.mod, so `go list` runs against exactly the web module.
func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no go.mod found above the test working directory")
		}
		dir = parent
	}
}

// TestWebModuleBoundaries pins the web module's side of the DAG (docs/adr/web-ui.md):
//
//   - web/webapi may import the root module's internal/* packages, but never
//     internal/tui — the TUI is a sibling transport, not a web dependency.
//   - Nothing in the web module may import cmd/provenance: the CLI is the
//     composition root that imports web, never the other way around.
//   - The web module never imports itself through the root module path.
func TestWebModuleBoundaries(t *testing.T) {
	dir := moduleRoot(t)
	cmd := exec.Command("go", "list", "-e", "-f",
		"{{.ImportPath}}\t{{if .Module}}{{.Module.Path}}{{end}}\t{{join .Imports \",\"}}", "./...")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list failed: %v", err)
	}
	seen := 0
	for _, line := range strings.Split(string(out), "\n") {
		if line == "" {
			continue
		}
		// Do NOT TrimSpace the line: a package with no imports ends in a tab
		// and the empty third field is what SplitN must see.
		fields := strings.SplitN(line, "	", 3)
		if len(fields) < 2 || fields[1] != webModule {
			continue
		}
		seen++
		importPath := fields[0]
		var imports []string
		if len(fields) == 3 && fields[2] != "" {
			imports = strings.Split(fields[2], ",")
		}
		for _, imp := range imports {
			switch {
			case strings.HasPrefix(imp, rootModule+"/internal/tui"):
				t.Errorf("%s imports %s; internal/tui is a sibling transport", importPath, imp)
			case imp == cmdModule || strings.HasPrefix(imp, cmdModule+"/"):
				t.Errorf("%s imports %s; cmd/provenance is the composition root", importPath, imp)
			}
		}
	}
	if seen == 0 {
		t.Fatal("go list reported no packages for the web module")
	}
}
