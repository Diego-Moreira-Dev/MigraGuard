package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// execMainEnv makes the test binary behave as migra-guard (see TestMain).
const execMainEnv = "MIGRAGUARD_TEST_EXEC_MAIN"

// TestMain lets the tests below run the real main function in a separate
// process: they re-execute the test binary with execMainEnv set. This
// exercises what in-process tests cannot, such as the process exit status.
func TestMain(m *testing.M) {
	if os.Getenv(execMainEnv) == "1" {
		main() // exits the process
	}
	os.Exit(m.Run())
}

// runMain runs migra-guard with args in dir and returns its output and exit status.
func runMain(t *testing.T, dir string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	cmd := exec.Command(os.Args[0], args...)
	cmd.Dir = dir
	// cmd.Environ sets PWD to dir, which keeps the working directory as given
	// (not symlink-resolved) for the child process.
	cmd.Env = append(cmd.Environ(), execMainEnv+"=1", "NO_COLOR=1", "MIGRAGUARD_CONFIG=")
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	var exitErr *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exitErr):
		code = exitErr.ExitCode()
	default:
		t.Fatalf("running migra-guard %v: %v", args, err)
	}
	return out.String(), errOut.String(), code
}

func TestProcessExitCodes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args []string
		want int
	}{
		{"success", []string{"version"}, 0},
		{"usage error", []string{"--frobnicate"}, 2},
		{"configuration error", []string{"config"}, 3},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, stderr, code := runMain(t, t.TempDir(), tt.args...)
			if code != tt.want {
				t.Errorf("migra-guard %v exited with %d, want %d\nstderr:\n%s", tt.args, code, tt.want, stderr)
			}
		})
	}
}

func TestProcessInitThenConfig(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if _, stderr, code := runMain(t, dir, "init"); code != 0 {
		t.Fatalf("init exited with %d:\n%s", code, stderr)
	}
	stdout, stderr, code := runMain(t, dir, "config")
	if code != 0 {
		t.Fatalf("config exited with %d:\n%s", code, stderr)
	}
	if want := filepath.Join(dir, "schema"); !strings.Contains(stdout, want) {
		t.Errorf("config output does not resolve the schema path to %q:\n%s", want, stdout)
	}
	// The new project has no schema files yet: validation fails with status 4.
	if _, stderr, code := runMain(t, dir, "validate"); code != 4 {
		t.Errorf("validate exited with %d, want 4:\n%s", code, stderr)
	}
}

func TestProcessJSONGoesToStdoutOnly(t *testing.T) {
	t.Parallel()
	stdout, stderr, code := runMain(t, t.TempDir(), "--json", "version")
	if code != 0 || !json.Valid([]byte(stdout)) || stderr != "" {
		t.Errorf("exit %d, stdout %q (valid JSON: %v), stderr %q", code, stdout, json.Valid([]byte(stdout)), stderr)
	}
}
