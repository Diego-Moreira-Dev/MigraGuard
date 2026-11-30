package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/migraguard/migra-guard/internal/config"
)

const testSecret = "s3cr3t-Pa55"

func TestConfigCommandMasksSecrets(t *testing.T) {
	t.Parallel()
	file := writeConfigFile(t, "version: 1\ndatabase:\n  url: ${DB_URL}\n")
	vars := map[string]string{"DB_URL": "postgres://app:" + testSecret + "@db.internal:5432/app?sslmode=require"}

	r := invoke(t, vars, "--verbose", "config", "--config", file)
	r.assertCode(t, ExitOK)
	for _, want := range []string{
		"Configuration file: " + file,
		"postgres://app:xxxxx@db.internal:5432/app?sslmode=require",
		filepath.Join(filepath.Dir(file), "schema"),
		config.DefaultMigrationsTable,
		"The configuration is valid.",
	} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("stdout does not contain %q:\n%s", want, r.stdout)
		}
	}
	if !strings.Contains(r.stderr, "configuration loaded") {
		t.Errorf("--verbose did not log the loading:\n%s", r.stderr)
	}
	if strings.Contains(r.stdout+r.stderr, testSecret) {
		t.Fatalf("the password leaked:\n--- stdout:\n%s\n--- stderr:\n%s", r.stdout, r.stderr)
	}
}

func TestConfigCommandJSON(t *testing.T) {
	t.Parallel()
	file := writeConfigFile(t, "version: 1\ndatabase:\n  url: postgres://app:"+testSecret+"@localhost/app\n")

	r := invoke(t, nil, "config", "--json", "-c", file)
	r.assertCode(t, ExitOK)
	var doc struct {
		File     string `json:"file"`
		Version  int    `json:"version"`
		Database struct {
			Driver string `json:"driver"`
			URL    string `json:"url"`
		} `json:"database"`
		Schema struct {
			Path string `json:"path"`
		} `json:"schema"`
		Warnings []config.Issue `json:"warnings"`
	}
	decodeJSON(t, r.stdout, &doc)
	if doc.File != file || doc.Version != 1 || doc.Database.Driver != config.DriverPostgres {
		t.Errorf("unexpected document %+v", doc)
	}
	if doc.Database.URL != "postgres://app:xxxxx@localhost/app" {
		t.Errorf("database.url = %q, want the masked URL", doc.Database.URL)
	}
	if doc.Schema.Path != filepath.Join(filepath.Dir(file), "schema") {
		t.Errorf("schema.path = %q", doc.Schema.Path)
	}
	if len(doc.Warnings) != 1 || doc.Warnings[0].Field != "database.url" {
		t.Errorf("warnings = %+v, want one about the plain-text password", doc.Warnings)
	}
	if strings.Contains(r.stdout, testSecret) {
		t.Fatalf("the password leaked:\n%s", r.stdout)
	}
}

func TestConfigCommandUnresolvedVariable(t *testing.T) {
	t.Parallel()
	file := writeConfigFile(t, string(config.Template()))
	r := invoke(t, nil, "config", "-c", file)
	r.assertCode(t, ExitOK)
	if want := "environment variable " + config.DatabaseURLEnv + " is not set"; !strings.Contains(r.stdout, want) {
		t.Errorf("stdout does not contain %q:\n%s", want, r.stdout)
	}
}

func TestConfigCommandMissingFile(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "missing.yaml")
	r := invoke(t, nil, "config", "-c", file)
	r.assertCode(t, ExitConfig)
	for _, want := range []string{"configuration file " + file + " not found", "migra-guard init"} {
		if !strings.Contains(r.stderr, want) {
			t.Errorf("stderr does not contain %q:\n%s", want, r.stderr)
		}
	}
}

func TestConfigCommandInvalidFile(t *testing.T) {
	t.Parallel()
	file := writeConfigFile(t, "version: 1\ndatabase:\n  driver: mysql\nschema:\n  file_patern: \"*.sql\"\n")

	r := invoke(t, nil, "config", "-c", file)
	r.assertCode(t, ExitConfig)
	for _, want := range []string{
		"invalid configuration file " + file,
		`line 3: database.driver: unsupported driver "mysql"`,
		"line 5: schema.file_patern: unknown setting",
	} {
		if !strings.Contains(r.stderr, want) {
			t.Errorf("stderr does not contain %q:\n%s", want, r.stderr)
		}
	}
	if r.stdout != "" {
		t.Errorf("stdout = %q, want nothing", r.stdout)
	}
}

func TestConfigCommandInvalidFileJSON(t *testing.T) {
	t.Parallel()
	file := writeConfigFile(t, "version: 1\ndatabase:\n  driver: mysql\n")

	r := invoke(t, nil, "--json", "config", "-c", file)
	r.assertCode(t, ExitConfig)
	var doc errorDocument
	decodeJSON(t, r.stdout, &doc)
	if doc.Error.Kind != "config" || doc.Error.ExitCode != int(ExitConfig) {
		t.Errorf("error document = %+v", doc.Error)
	}
	if len(doc.Error.Issues) != 1 || doc.Error.Issues[0].Field != "database.driver" || doc.Error.Issues[0].Line != 3 {
		t.Errorf("issues = %+v, want database.driver at line 3", doc.Error.Issues)
	}
}
