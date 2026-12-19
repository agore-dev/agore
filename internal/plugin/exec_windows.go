//go:build windows

package plugin

// ReplaceRunner is unavailable on Windows; plugins run as a child process with
// stdin/stdout/stderr forwarded and the exact child exit code propagated.
type ReplaceRunner = ChildRunner
