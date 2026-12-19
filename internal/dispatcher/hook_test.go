package dispatcher

// runHookCommand tests. The command strings are picked per platform so one
// test exercises the same behavior the production shell choice produces.

import (
	"context"
	"errors"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"
)

// platformCommand renders the same intent on both supported shells.
func platformCommand(t *testing.T, shCmd, cmdCmd string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		return cmdCmd
	}
	return shCmd
}

func TestRunHookCommandSuccess(t *testing.T) {
	out, err := runHookCommand(context.Background(), platformCommand(t, "echo hello", "echo hello"))
	if err != nil {
		t.Fatalf("hook failed: %v", err)
	}
	if !strings.Contains(string(out), "hello") {
		t.Fatalf("output = %q, want hello", out)
	}
}

func TestRunHookCommandFailure(t *testing.T) {
	_, err := runHookCommand(context.Background(), "exit 3")
	if err == nil {
		t.Fatal("exit 3 reported success")
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 3 {
		t.Fatalf("err = %v, want exit code 3", err)
	}
}

func TestRunHookCommandSeesRunEnv(t *testing.T) {
	out, err := runHookCommand(context.Background(),
		platformCommand(t, "echo $PROVENANCE_URL", "echo %PROVENANCE_URL%"),
		"PROVENANCE_URL=https://example.invalid/x")
	if err != nil {
		t.Fatalf("hook failed: %v", err)
	}
	if !strings.Contains(string(out), "https://example.invalid/x") {
		t.Fatalf("output = %q, want the run URL", out)
	}
}

func TestRunHookCommandTimeout(t *testing.T) {
	orig := hookTimeout
	hookTimeout = 150 * time.Millisecond
	t.Cleanup(func() { hookTimeout = orig })
	_, err := runHookCommand(context.Background(), platformCommand(t, "sleep 5", "ping -n 6 127.0.0.1 >nul"))
	if err == nil {
		t.Fatal("a hook outliving hookTimeout reported success")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want the deadline", err)
	}
}

func TestRunHookCommandCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	// A slow command: an already-canceled context must end it, not race it.
	if _, err := runHookCommand(ctx, platformCommand(t, "sleep 5", "ping -n 6 127.0.0.1 >nul")); err == nil {
		t.Fatal("a canceled context must end the hook")
	}
}
