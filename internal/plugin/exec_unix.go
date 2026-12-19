//go:build !windows

package plugin

import (
	"context"
	"fmt"
	"io"
	"syscall"
)

// ReplaceRunner replaces the current process with the plugin binary via
// syscall.Exec, giving zero signal/TTY/exit-code overhead on Unix.
type ReplaceRunner struct{}

// Run implements Runner. On success it never returns because the process image
// has been replaced.
func (ReplaceRunner) Run(_ context.Context, path string, args []string, _ io.Reader, _, _ io.Writer, env []string) (int, error) {
	argv := make([]string, 0, len(args)+1)
	argv = append(argv, path)
	argv = append(argv, args...)
	if err := syscall.Exec(path, argv, env); err != nil {
		return 1, fmt.Errorf("exec %s: %w", path, err)
	}
	return 0, nil
}
