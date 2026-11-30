package project

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/migraguard/migra-guard/internal/config"
)

func noEnv(string) (string, bool) { return "", false }

func mustExist(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		t.Errorf("expected %s to exist: %v", path, err)
	}
}

func mustNotExist(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("expected %s not to exist (stat error: %v)", path, err)
	}
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestInitCreatesProject(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "nested", "project") // does not exist yet
	file := filepath.Join(dir, config.DefaultFileName)

	res, err := Init(file, Options{})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	if res.Dir != dir || res.ConfigFile != file {
		t.Errorf("Result = %+v, want Dir %q and ConfigFile %q", res, dir, file)
	}
	want := []Entry{
		{Path: config.DefaultFileName, Action: Created},
		{Path: "schema/", Action: Created},
		{Path: "migrations/", Action: Created},
	}
	if !slices.Equal(res.Entries, want) {
		t.Errorf("Entries = %v, want %v", res.Entries, want)
	}
	if !bytes.Equal(readFile(t, file), config.Template()) {
		t.Error("the configuration file does not hold the template")
	}
	mustExist(t, filepath.Join(dir, "schema", keepFileName))
	mustExist(t, filepath.Join(dir, "migrations", keepFileName))

	cfg, err := config.Load(file, noEnv)
	if err != nil {
		t.Fatalf("the generated configuration does not load: %v", err)
	}
	if want := filepath.Join(dir, "schema"); cfg.Schema.Path != want {
		t.Errorf("Schema.Path = %q, want %q", cfg.Schema.Path, want)
	}
}

func TestInitKeepsExistingDirectories(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	schemaFile := filepath.Join(dir, "schema", "001_general.sql")
	if err := os.Mkdir(filepath.Dir(schemaFile), 0o750); err != nil {
		t.Fatal(err)
	}
	content := []byte("CREATE SCHEMA general;\n")
	if err := os.WriteFile(schemaFile, content, 0o600); err != nil {
		t.Fatal(err)
	}

	res, err := Init(filepath.Join(dir, config.DefaultFileName), Options{})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	if res.Entries[1] != (Entry{Path: "schema/", Action: Kept}) || res.Entries[2] != (Entry{Path: "migrations/", Action: Created}) {
		t.Errorf("Entries = %v, want schema/ kept and migrations/ created", res.Entries)
	}
	if !bytes.Equal(readFile(t, schemaFile), content) {
		t.Error("an existing schema file was modified")
	}
	mustNotExist(t, filepath.Join(dir, "schema", keepFileName))
}

func TestInitRefusesToOverwriteConfig(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	file := filepath.Join(dir, config.DefaultFileName)
	custom := []byte("version: 1\n# customized\n")
	if err := os.WriteFile(file, custom, 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := Init(file, Options{})
	if !errors.Is(err, ErrConfigExists) {
		t.Fatalf("Init error = %v, want ErrConfigExists", err)
	}
	if !bytes.Equal(readFile(t, file), custom) {
		t.Error("the existing configuration file was modified")
	}
	// Preconditions are checked before writing anything.
	mustNotExist(t, filepath.Join(dir, "schema"))
	mustNotExist(t, filepath.Join(dir, "migrations"))
}

func TestInitForceReplacesConfig(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	file := filepath.Join(dir, config.DefaultFileName)
	if err := os.WriteFile(file, []byte("version: 1\n# customized\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	res, err := Init(file, Options{Force: true})
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	if res.Entries[0] != (Entry{Path: config.DefaultFileName, Action: Overwritten}) {
		t.Errorf("Entries[0] = %v, want the configuration file overwritten", res.Entries[0])
	}
	if !bytes.Equal(readFile(t, file), config.Template()) {
		t.Error("the configuration file was not replaced by the template")
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("mode = %v, want the original 0600 preserved", info.Mode().Perm())
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if want := []string{"migra-guard.yaml", "migrations", "schema"}; !slices.Equal(names, want) {
		t.Errorf("directory contains %q, want %q (no temporary file left behind)", names, want)
	}
}

func TestInitFailsWithoutSideEffects(t *testing.T) {
	t.Parallel()

	t.Run("configuration path is a directory", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		file := filepath.Join(dir, config.DefaultFileName)
		if err := os.Mkdir(file, 0o750); err != nil {
			t.Fatal(err)
		}
		if _, err := Init(file, Options{Force: true}); err == nil {
			t.Fatal("Init succeeded, want an error")
		}
		mustNotExist(t, filepath.Join(dir, "schema"))
	})

	t.Run("schema path is a file", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "schema"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, config.DefaultFileName)
		if _, err := Init(file, Options{}); err == nil {
			t.Fatal("Init succeeded, want an error")
		}
		mustNotExist(t, file)
		mustNotExist(t, filepath.Join(dir, "migrations"))
	})
}
