package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/migraguard/migra-guard/internal/config"
	"github.com/migraguard/migra-guard/internal/project"
)

func TestInitCommand(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	file := filepath.Join(dir, config.DefaultFileName)

	r := invoke(t, nil, "init", "--config", file)
	r.assertCode(t, ExitOK)
	for _, path := range []string{file, filepath.Join(dir, "schema", ".gitkeep"), filepath.Join(dir, "migrations", ".gitkeep")} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("%s was not created: %v", path, err)
		}
	}
	for _, want := range []string{"Initialized MigraGuard project in " + dir, "created", "schema/", "migrations/", config.DatabaseURLEnv} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("stdout does not contain %q:\n%s", want, r.stdout)
		}
	}
	// The generated configuration passes validation.
	invoke(t, nil, "config", "--config", file).assertCode(t, ExitOK)
}

func TestInitRefusesToOverwriteConfig(t *testing.T) {
	t.Parallel()
	custom := "version: 1\n# customized\n"
	file := writeConfigFile(t, custom)

	r := invoke(t, nil, "init", "-c", file)
	r.assertCode(t, ExitError)
	for _, want := range []string{"already exists", "--force"} {
		if !strings.Contains(r.stderr, want) {
			t.Errorf("stderr does not contain %q:\n%s", want, r.stderr)
		}
	}
	if data, err := os.ReadFile(file); err != nil || string(data) != custom {
		t.Errorf("the existing configuration file was modified (err %v)", err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(file), "schema")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a refused init created the schema directory (stat error: %v)", err)
	}
}

func TestInitForceReplacesConfig(t *testing.T) {
	t.Parallel()
	file := writeConfigFile(t, "version: 1\n# customized\n")

	r := invoke(t, nil, "init", "--force", "-c", file)
	r.assertCode(t, ExitOK)
	if !strings.Contains(r.stdout, "overwritten") {
		t.Errorf("stdout does not report the replacement:\n%s", r.stdout)
	}
	if data, err := os.ReadFile(file); err != nil || !bytes.Equal(data, config.Template()) {
		t.Errorf("the configuration file was not replaced by the template (err %v)", err)
	}
}

func TestInitCommandJSON(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	r := invoke(t, nil, "--json", "init", "-c", filepath.Join(dir, config.DefaultFileName))
	r.assertCode(t, ExitOK)
	var res project.Result
	decodeJSON(t, r.stdout, &res)
	if res.Dir != dir || len(res.Entries) != 3 || res.Entries[0] != (project.Entry{Path: config.DefaultFileName, Action: project.Created}) {
		t.Errorf("unexpected result %+v", res)
	}
}

func TestInitQuiet(t *testing.T) {
	t.Parallel()
	r := invoke(t, nil, "-q", "init", "-c", filepath.Join(t.TempDir(), config.DefaultFileName))
	r.assertCode(t, ExitOK)
	if r.stdout != "" || r.stderr != "" {
		t.Errorf("quiet init printed stdout %q and stderr %q, want nothing", r.stdout, r.stderr)
	}
}

func TestInitUsesConfigEnvironmentVariable(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "database")
	file := filepath.Join(dir, "custom.yaml")

	r := invoke(t, map[string]string{configEnvVar: file}, "init")
	r.assertCode(t, ExitOK)
	for _, path := range []string{file, filepath.Join(dir, "schema"), filepath.Join(dir, "migrations")} {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("%s was not created: %v", path, err)
		}
	}
	if !strings.Contains(r.stdout, "migra-guard --config "+file+" config") {
		t.Errorf("next steps do not mention the custom configuration file:\n%s", r.stdout)
	}
}
