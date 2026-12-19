package archboundary

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const (
	rootModule  = "github.com/sk3y04/provenance-engine"
	cmdModule   = rootModule + "/cmd/provenance"
	webModule   = rootModule + "/web"
	chiModule   = "github.com/go-chi/chi/v5"
	bubbleteaPK = "charm.land/bubbletea/v2"
)

// moduleRoot walks up from the test's working directory to the directory
// holding go.mod, so `go list` runs against exactly this module.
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

type listedPkg struct {
	importPath string
	module     string
	imports    []string
}

// listModulePackages runs `go list` over the current module (filtered by the
// Module field, because in workspace mode ./... can match sibling modules)
// and returns each package's direct imports. Test-only imports are included:
// go list reports them for the packages being listed, and a boundary broken
// from a test file is still a broken boundary.
func listModulePackages(t *testing.T, dir string) []listedPkg {
	t.Helper()
	cmd := exec.Command("go", "list", "-e", "-f",
		"{{.ImportPath}}\t{{if .Module}}{{.Module.Path}}{{end}}\t{{join .Imports \",\"}}", "./...")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list failed: %v", err)
	}
	var pkgs []listedPkg
	// Do NOT TrimSpace the output before splitting: a package with no imports
	// ends its line in a tab and the empty third field is what SplitN must see;
	// trimming collapses it and the package silently disappears from the scan.
	for _, line := range strings.Split(string(out), "\n") {
		if line == "" {
			continue
		}
		fields := strings.SplitN(line, "	", 3)
		if len(fields) < 2 {
			continue
		}
		var imports []string
		if len(fields) == 3 && fields[2] != "" {
			imports = strings.Split(fields[2], ",")
		}
		module := ""
		if len(fields) >= 2 {
			module = fields[1]
		}
		pkgs = append(pkgs, listedPkg{importPath: fields[0], module: module, imports: imports})
	}
	return pkgs
}

func modulesOf(t *testing.T) []listedPkg {
	t.Helper()
	root := moduleRoot(t)
	all := listModulePackages(t, root)
	var own []listedPkg
	for _, p := range all {
		if p.module == rootModule {
			own = append(own, p)
		}
	}
	if len(own) == 0 {
		t.Fatal("go list reported no packages for the root module")
	}
	return own
}

// TestRootModuleStaysLibraryOnly enforces the DAG from docs/adr/web-ui.md:
// the root module is the engine library. It must never require or import the
// cmd/provenance or web modules, and never import the HTTP router (chi lives
// in web only).
func TestRootModuleStaysLibraryOnly(t *testing.T) {
	pkgs := modulesOf(t)
	for _, p := range pkgs {
		for _, imp := range p.imports {
			switch {
			case imp == cmdModule || strings.HasPrefix(imp, cmdModule+"/"):
				t.Errorf("%s imports the CLI module (%s)", p.importPath, imp)
			case imp == webModule || strings.HasPrefix(imp, webModule+"/"):
				t.Errorf("%s imports the web module (%s)", p.importPath, imp)
			case imp == chiModule || strings.HasPrefix(imp, chiModule+"/"):
				t.Errorf("%s imports chi; the router belongs to the web module (%s)", p.importPath, imp)
			}
		}
	}
}

// TestRootGoModDoesNotRequireSiblingModules guards the go.mod side of the same
// rule: a require on cmd/provenance or web would silently fork the DAG.
func TestRootGoModDoesNotRequireSiblingModules(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(moduleRoot(t), "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, cmdModule+" ") || strings.HasPrefix(trimmed, webModule+" ") {
			t.Errorf("root go.mod requires a sibling module: %q", trimmed)
		}
	}
}

// TestInternalBoundaries pins the transport split inside internal/: the
// Bubble Tea TUI is a transport, not a library dependency. No internal
// package outside internal/tui may import charm.land/bubbletea, and
// internal/tui itself may not reach into chi or the web module.
func TestInternalBoundaries(t *testing.T) {
	for _, p := range modulesOf(t) {
		if !strings.HasPrefix(p.importPath, rootModule+"/internal/") {
			continue
		}
		isTUI := p.importPath == rootModule+"/internal/tui" ||
			strings.HasPrefix(p.importPath, rootModule+"/internal/tui/")
		for _, imp := range p.imports {
			if !isTUI {
				if imp == bubbleteaPK || strings.HasPrefix(imp, "charm.land/") {
					t.Errorf("%s imports %s; only internal/tui may use charm.land", p.importPath, imp)
				}
			} else {
				if imp == chiModule || strings.HasPrefix(imp, chiModule+"/") {
					t.Errorf("internal/tui imports chi (%s)", imp)
				}
				if imp == webModule || strings.HasPrefix(imp, webModule+"/") {
					t.Errorf("internal/tui imports the web module (%s)", imp)
				}
			}
		}
	}
}

// TestEngineStaysTerminalFree keeps package engine a library: no Bubble Tea,
// no chi, no TUI. Terminal behaviour is covered separately by
// engine/no_terminal_test.go; this guard keeps the import graph honest.
func TestEngineStaysTerminalFree(t *testing.T) {
	for _, p := range modulesOf(t) {
		if p.importPath != rootModule+"/engine" {
			continue
		}
		for _, imp := range p.imports {
			switch {
			case strings.HasPrefix(imp, "charm.land/"):
				t.Errorf("package engine imports %s", imp)
			case imp == chiModule || strings.HasPrefix(imp, chiModule+"/"):
				t.Errorf("package engine imports %s", imp)
			case strings.HasPrefix(imp, rootModule+"/internal/tui"):
				t.Errorf("package engine imports %s", imp)
			}
		}
	}
}
