//go:build !windows

package plugin

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestChildRunnerForwardsStreamsAndExitCode(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "agore-hello")
	writeScript(t, script, `echo "stdout:$*"; echo "stderr:$*" >&2; if [ "$1" = "--fail" ]; then exit 7; fi`)
	var stdout, stderr bytes.Buffer
	code, err := (ChildRunner{}).Run(context.Background(), script, []string{"--flag", "value"}, strings.NewReader(""), &stdout, &stderr, os.Environ())
	if err != nil || code != 0 {
		t.Fatalf("ChildRunner success = code %d, err %v", code, err)
	}
	if !strings.Contains(stdout.String(), "stdout:--flag value") {
		t.Errorf("stdout = %q", stdout.String())
	}
	if !strings.Contains(stderr.String(), "stderr:--flag value") {
		t.Errorf("stderr = %q", stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	code, err = (ChildRunner{}).Run(context.Background(), script, []string{"--fail"}, strings.NewReader(""), &stdout, &stderr, os.Environ())
	if err != nil {
		t.Fatalf("ChildRunner exit error: %v", err)
	}
	if code != 7 {
		t.Errorf("exit code = %d, want 7", code)
	}
}

func TestReplaceRunnerHelperProcess(t *testing.T) {
	if os.Getenv("TEST_REPLACE_HELPER") != "1" {
		t.Skip("helper process for TestReplaceRunnerReplacesProcess")
	}
	bin := os.Getenv("TEST_REPLACE_BIN")
	code, err := (ReplaceRunner{}).Run(context.Background(), bin, []string{"--flag", "x"}, nil, nil, nil, os.Environ())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(code)
}

func TestReplaceRunnerReplacesProcess(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "agore-replacee")
	writeScript(t, script, `echo "replaced:$*"; exit 3`)
	cmd := exec.Command(os.Args[0], "-test.run=TestReplaceRunnerHelperProcess")
	cmd.Env = append(os.Environ(),
		"TEST_REPLACE_HELPER=1",
		"TEST_REPLACE_BIN="+script,
	)
	out, err := cmd.CombinedOutput()
	exitErr, ok := err.(*exec.ExitError)
	if !ok {
		t.Fatalf("expected exit error, got %v (output %q)", err, out)
	}
	if exitErr.ExitCode() != 3 {
		t.Errorf("exit code = %d, want 3 (output %q)", exitErr.ExitCode(), out)
	}
	if strings.TrimSpace(string(out)) != "replaced:--flag x" {
		t.Errorf("output = %q, want replaced:--flag x", out)
	}
}
