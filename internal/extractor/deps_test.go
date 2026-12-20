package extractor

import "testing"

// TestReprobePreservesChromePath pins the contract Reprobe exists for:
// operations re-probe a stale tool report without losing the chrome path the
// engine was configured with (Probe("") would reset it to a PATH lookup).
func TestReprobePreservesChromePath(t *testing.T) {
	d := &Deps{ChromePath: "/custom/chrome"}
	d.Reprobe()
	if d.ChromePath != "/custom/chrome" {
		t.Fatalf("ChromePath = %q, want the configured path preserved", d.ChromePath)
	}
}
