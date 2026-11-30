package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/migraguard/migra-guard/internal/config"
)

// invocation is the observable outcome of one CLI run.
type invocation struct {
	stdout string
	stderr string
	code   ExitCode
}

// invoke runs the CLI in-process with args and the environment variables vars.
func invoke(t *testing.T, vars map[string]string, args ...string) invocation {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := Execute(t.Context(), args, Env{
		Stdout: &stdout,
		Stderr: &stderr,
		LookupEnv: func(key string) (string, bool) {
			v, ok := vars[key]
			return v, ok
		},
	})
	return invocation{stdout: stdout.String(), stderr: stderr.String(), code: ExitCode(code)}
}

func (r invocation) assertCode(t *testing.T, want ExitCode) {
	t.Helper()
	if r.code != want {
		t.Fatalf("exit code = %d, want %d\n--- stdout:\n%s\n--- stderr:\n%s", r.code, want, r.stdout, r.stderr)
	}
}

// decodeJSON decodes s, which must be a single JSON document, into v.
func decodeJSON(t *testing.T, s string, v any) {
	t.Helper()
	if err := json.Unmarshal([]byte(s), v); err != nil {
		t.Fatalf("output is not a JSON document: %v\n%s", err, s)
	}
}

// writeConfigFile writes content to a configuration file in a new temporary
// directory and returns the file's path.
func writeConfigFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), config.DefaultFileName)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
