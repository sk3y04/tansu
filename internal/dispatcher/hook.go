package dispatcher

// The post-download hook: an operator command that runs after each
// successfully dispatched URL. It never changes the run's outcome - a broken
// hook warns - and it never runs for a dry run.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/sk3y04/provenance-engine/internal/event"
)

// hookTimeout bounds one hook invocation. A variable so tests can compress it.
var hookTimeout = 60 * time.Second

// runHookCommand executes a shell command string with the process environment
// plus the run's variables, bounded by hookTimeout. The shell is sh on unix and
// cmd on windows, mirroring what operators type into their own terminal.
func runHookCommand(ctx context.Context, command string, env ...string) ([]byte, error) {
	var name string
	var args []string
	if runtime.GOOS == "windows" {
		name, args = "cmd", []string{"/C", command}
	} else {
		name, args = "sh", []string{"-c", command}
	}
	hookCtx, cancel := context.WithTimeout(ctx, hookTimeout)
	defer cancel()
	cmd := exec.CommandContext(hookCtx, name, args...)
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	if err != nil && hookCtx.Err() != nil {
		// A killed process reports "signal: killed"; the operator needs the
		// cause, so the context error takes over the message.
		if errors.Is(hookCtx.Err(), context.DeadlineExceeded) {
			return out, fmt.Errorf("hook timed out after %s: %w", hookTimeout, hookCtx.Err())
		}
		return out, fmt.Errorf("hook canceled: %w", hookCtx.Err())
	}
	return out, err
}

// runSuccessHook runs the operator's on-success command for one dispatched URL.
// Failure is narrated as a warning; the download's outcome is already decided,
// and a successful hook stays quiet unless it wrote something.
func runSuccessHook(ctx context.Context, rawURL string, opts Options, site Site) {
	env := []string{
		"PROVENANCE_URL=" + rawURL,
		"PROVENANCE_OUTPUT_DIR=" + opts.OutputDir,
		"PROVENANCE_SITE=" + site.String(),
	}
	out, err := runHookCommand(ctx, opts.OnSuccess, env...)
	if err != nil {
		detail := strings.TrimSpace(string(out))
		fact := fmt.Sprintf("on-success hook failed: %v", err)
		if detail != "" {
			fact += ": " + detail
		}
		narratef(ctx, kindWarn, event.ReasonHookFailed, rawURL, fact,
			"[provenance] WARNING: on-success hook failed: %v\n", err)
		return
	}
	if detail := strings.TrimSpace(string(out)); detail != "" {
		narratef(ctx, kindInfo, event.ReasonHookOutput, rawURL, "on-success hook output: "+detail,
			"[provenance] on-success hook: %s\n", detail)
	}
}
