package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/migraguard/migra-guard/internal/config"
)

// exampleConfig is the configuration of the example project, which must stay valid.
var exampleConfig = filepath.Join("..", "..", "examples", "basic", "migra-guard.yaml")

// newProject creates a project with the default configuration and the given
// schema files (name → SQL), and returns the configuration file's path.
func newProject(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, config.DefaultFileName)
	if err := os.WriteFile(cfgPath, []byte("version: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "schema"), 0o750); err != nil {
		t.Fatal(err)
	}
	for name, sql := range files {
		if err := os.WriteFile(filepath.Join(dir, "schema", name), []byte(sql), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return cfgPath
}

func TestValidateExampleProject(t *testing.T) {
	t.Parallel()
	r := invoke(t, nil, "validate", "-c", exampleConfig)
	r.assertCode(t, ExitOK)
	for _, want := range []string{
		"(2 files)",
		"general.site     3 columns  primary key",
		"user.department  3 columns  primary key, 1 foreign key",
		"user.user        7 columns  primary key, 1 unique constraint, 1 foreign key, 1 index",
		"The desired schema is valid: 2 schemas, 3 tables, 1 index.",
	} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("stdout does not contain %q:\n%s", want, r.stdout)
		}
	}
	if r.stderr != "" {
		t.Errorf("stderr = %q", r.stderr)
	}
}

func TestValidateJSON(t *testing.T) {
	t.Parallel()
	r := invoke(t, nil, "validate", "--json", "-c", exampleConfig)
	r.assertCode(t, ExitOK)
	var doc struct {
		Files    []string    `json:"files"`
		Warnings []issueView `json:"warnings"`
		Schema   struct {
			Schemas []struct {
				Name   string `json:"name"`
				Tables []struct {
					Name       string `json:"name"`
					PrimaryKey struct {
						Name string `json:"name"`
					} `json:"primary_key"`
				} `json:"tables"`
			} `json:"schemas"`
		} `json:"schema"`
	}
	decodeJSON(t, r.stdout, &doc)
	if strings.Join(doc.Files, ",") != "schema/001_general.sql,schema/002_user.sql" {
		t.Errorf("files = %v", doc.Files)
	}
	if len(doc.Warnings) != 0 || len(doc.Schema.Schemas) != 3 {
		t.Errorf("warnings %v, schemas %+v", doc.Warnings, doc.Schema.Schemas)
	}
	if pk := doc.Schema.Schemas[0].Tables[0].PrimaryKey.Name; pk != "SITE_ID_PKEY" {
		t.Errorf("general.site primary key = %q", pk)
	}
}

func TestValidateInvalidSchema(t *testing.T) {
	t.Parallel()
	cfgPath := newProject(t, map[string]string{
		"001_a.sql": "CREATE TABLE a (id int PRIMARY KEY);\n",
		"002_b.sql": "CREATE TABLE b (\n  a_id text REFERENCES a,\n  c real\n);\n",
	})

	r := invoke(t, nil, "validate", "-c", cfgPath)
	r.assertCode(t, ExitValidation)
	for _, want := range []string{
		"Error: invalid schema:",
		"schema/002_b.sql:2:13: foreign key from public.b(a_id) to public.a(id) cannot be implemented",
		"schema/002_b.sql:3:5: type real is not supported",
	} {
		if !strings.Contains(r.stderr, want) {
			t.Errorf("stderr does not contain %q:\n%s", want, r.stderr)
		}
	}

	r = invoke(t, nil, "validate", "--json", "-c", cfgPath)
	r.assertCode(t, ExitValidation)
	var doc errorDocument
	decodeJSON(t, r.stdout, &doc)
	if doc.Error.Kind != "validation" || len(doc.Error.Issues) != 2 {
		t.Fatalf("error document = %+v", doc.Error)
	}
	if got := doc.Error.Issues[1]; got.File != "schema/002_b.sql" || got.Line != 3 || got.Column != 5 {
		t.Errorf("issue = %+v", got)
	}
}

func TestValidateWarnings(t *testing.T) {
	t.Parallel()
	cfgPath := newProject(t, map[string]string{"s.sql": "CREATE TABLE t (a int, b int);\nCREATE INDEX ON t (a);\nCREATE INDEX ON t (a);\n"})
	r := invoke(t, nil, "validate", "-c", cfgPath)
	r.assertCode(t, ExitOK)
	if !strings.Contains(r.stdout, `schema/s.sql:3:17: index "t_a_idx1" duplicates index "t_a_idx"`) {
		t.Errorf("stdout lacks the warning:\n%s", r.stdout)
	}
}

func TestValidateWithoutSchemaFiles(t *testing.T) {
	t.Parallel()
	r := invoke(t, nil, "validate", "-c", newProject(t, nil))
	r.assertCode(t, ExitValidation)
	if !strings.Contains(r.stderr, `no schema files matching "*.sql"`) || !strings.Contains(r.stderr, "Hint:") {
		t.Errorf("stderr:\n%s", r.stderr)
	}

	cfgPath := newProject(t, nil)
	if err := os.Remove(filepath.Join(filepath.Dir(cfgPath), "schema")); err != nil {
		t.Fatal(err)
	}
	r = invoke(t, nil, "validate", "-c", cfgPath)
	r.assertCode(t, ExitValidation)
	if !strings.Contains(r.stderr, "schema path not found") {
		t.Errorf("stderr:\n%s", r.stderr)
	}
}

func TestValidateInvalidConfiguration(t *testing.T) {
	t.Parallel()
	cfgPath := newProject(t, nil)
	if err := os.WriteFile(cfgPath, []byte("version: 2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	invoke(t, nil, "validate", "-c", cfgPath).assertCode(t, ExitConfig)
}

// writeTo replaces the content of a file.
func writeTo(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
