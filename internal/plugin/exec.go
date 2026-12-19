package plugin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"runtime"
)

// Runner executes a resolved plugin binary. The Unix default replaces the
// current process with syscall.Exec; the Windows default (and ChildRunner)
// runs a child process and returns its exact exit code.
type Runner interface {
	Run(ctx context.Context, path string, args []string, stdin io.Reader, stdout, stderr io.Writer, env []string) (int, error)
}

// ChildRunner runs the plugin as a child process, forwarding all streams and
// returning the child's exit code.
type ChildRunner struct{}

// Run implements Runner.
func (ChildRunner) Run(ctx context.Context, path string, args []string, stdin io.Reader, stdout, stderr io.Writer, env []string) (int, error) {
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Stdin = stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if len(env) > 0 {
		cmd.Env = env
	}
	err := cmd.Run()
	if err == nil {
		return 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		code := exitErr.ExitCode()
		if code < 0 {
			code = 1
		}
		return code, nil
	}
	return 1, fmt.Errorf("run %s: %w", path, err)
}

// DefaultRunner returns the platform-appropriate runner.
func DefaultRunner() Runner {
	if runtime.GOOS == "windows" {
		return ChildRunner{}
	}
	return ReplaceRunner{}
}
