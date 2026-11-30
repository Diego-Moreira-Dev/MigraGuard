package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// env returns a LookupEnvFunc backed by vars.
func env(vars map[string]string) LookupEnvFunc {
	return func(key string) (string, bool) {
		v, ok := vars[key]
		return v, ok
	}
}

// writeConfig writes content to a configuration file in a new temporary
// directory and returns the file's path.
func writeConfig(t *testing.T, content string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), DefaultFileName)
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

func loadString(t *testing.T, content string, vars map[string]string) (*Config, error) {
	t.Helper()
	return Load(writeConfig(t, content), env(vars))
}

// validationIssues returns the issues of err, which must be a *ValidationError.
func validationIssues(t *testing.T, err error) []Issue {
	t.Helper()
	var verr *ValidationError
	if !errors.As(err, &verr) {
		t.Fatalf("error = %v (%T), want *ValidationError", err, err)
	}
	return verr.Issues
}

// assertIssues compares issues on field and line; each message must contain
// the wanted message.
func assertIssues(t *testing.T, got, want []Issue) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d issues, want %d:\n%s", len(got), len(want), formatIssues(got))
	}
	for i, w := range want {
		g := got[i]
		if g.Field != w.Field || g.Line != w.Line || !strings.Contains(g.Message, w.Message) {
			t.Errorf("issue %d = %q\nwant field %q, line %d, message containing %q", i, g, w.Field, w.Line, w.Message)
		}
	}
}

func formatIssues(issues []Issue) string {
	lines := make([]string, len(issues))
	for i, issue := range issues {
		lines[i] = "  " + issue.String()
	}
	return strings.Join(lines, "\n")
}

func TestLoadMinimalFileAppliesDefaults(t *testing.T) {
	t.Parallel()
	file := writeConfig(t, "version: 1\n")
	dir := filepath.Dir(file)

	cfg, err := Load(file, env(nil))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	checks := []struct {
		name      string
		got, want any
	}{
		{"File", cfg.File, file},
		{"Version", cfg.Version, CurrentVersion},
		{"Database.Driver", cfg.Database.Driver, DriverPostgres},
		{"Database.URL", cfg.Database.URL, ""},
		{"Schema.Path", cfg.Schema.Path, filepath.Join(dir, DefaultSchemaPath)},
		{"Schema.FilePattern", cfg.Schema.FilePattern, DefaultSchemaFilePattern},
		{"Migrations.Directory", cfg.Migrations.Directory, filepath.Join(dir, DefaultMigrationsDirectory)},
		{"Migrations.Table", cfg.Migrations.Table, DefaultMigrationsTable},
	}
	for _, c := range checks {
		if c.got != c.want {
			t.Errorf("%s = %v, want %v", c.name, c.got, c.want)
		}
	}
	if cfg.Schema.Exclude == nil || len(cfg.Schema.Exclude) != 0 {
		t.Errorf("Schema.Exclude = %#v, want an empty, non-nil slice", cfg.Schema.Exclude)
	}
	if len(cfg.Database.UnresolvedEnv()) != 0 || len(cfg.Warnings()) != 0 {
		t.Errorf("unexpected unresolved variables %v or warnings %v", cfg.Database.UnresolvedEnv(), cfg.Warnings())
	}
}

func TestLoadFixture(t *testing.T) {
	t.Parallel()
	const url = "postgres://app@db.internal:5432/app?sslmode=verify-full"
	cfg, err := Load(filepath.Join("testdata", "valid.yaml"), env(map[string]string{"TEST_DATABASE_URL": url}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	testdata, err := filepath.Abs("testdata")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Database.URL != url {
		t.Errorf("Database.URL = %q, want %q", cfg.Database.URL, url)
	}
	if want := filepath.Join(filepath.Dir(testdata), "shared", "schema"); cfg.Schema.Path != want {
		t.Errorf("Schema.Path = %q, want %q", cfg.Schema.Path, want)
	}
	if cfg.Schema.FilePattern != "*.ddl.sql" {
		t.Errorf("Schema.FilePattern = %q", cfg.Schema.FilePattern)
	}
	if want := []string{"*.example.sql", "_*"}; !slices.Equal(cfg.Schema.Exclude, want) {
		t.Errorf("Schema.Exclude = %q, want %q", cfg.Schema.Exclude, want)
	}
	if want := filepath.Join(testdata, "db", "migrations"); cfg.Migrations.Directory != want {
		t.Errorf("Migrations.Directory = %q, want %q", cfg.Migrations.Directory, want)
	}
	if cfg.Migrations.Table != "audit.schema_history" {
		t.Errorf("Migrations.Table = %q", cfg.Migrations.Table)
	}
}

func TestLoadInvalidFixtureReportsEveryProblem(t *testing.T) {
	t.Parallel()
	_, err := Load(filepath.Join("testdata", "invalid.yaml"), env(nil))
	assertIssues(t, validationIssues(t, err), []Issue{
		{Field: "version", Line: 1, Message: "unsupported configuration version 2"},
		{Field: "database.driver", Line: 3, Message: `unsupported driver "mysql"`},
		{Field: "database.url", Line: 4, Message: `unsupported URL scheme "mysql"`},
		{Field: "schema.file_patern", Line: 6, Message: "unknown setting; valid settings in schema: path, file_pattern, exclude"},
		{Field: "schema.exclude[0]", Line: 7, Message: "path separators"},
		{Field: "migrations.table", Line: 9, Message: "schema-qualified"},
	})
	if strings.Contains(err.Error(), "hunter2") {
		t.Errorf("error reveals the password from database.url:\n%v", err)
	}
}

func TestLoadResolvesPathsAgainstTheFileDirectory(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	dir := filepath.Join(root, "project", "db")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	absMigrations := filepath.Join(root, "elsewhere", "migrations")
	file := filepath.Join(dir, DefaultFileName)
	content := "version: 1\nschema:\n  path: ../schema.sql\nmigrations:\n  directory: '" + absMigrations + "'\n"
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	cfg, err := Load(file, env(nil))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if want := filepath.Join(root, "project", "schema.sql"); cfg.Schema.Path != want {
		t.Errorf("Schema.Path = %q, want %q (relative to the file, not the working directory)", cfg.Schema.Path, want)
	}
	if cfg.Migrations.Directory != absMigrations {
		t.Errorf("Migrations.Directory = %q, want %q", cfg.Migrations.Directory, absMigrations)
	}
}

func TestLoadReportsIssues(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		content string
		want    []Issue
	}{
		{"empty file", "", []Issue{{Message: "the file is empty"}}},
		{"only comments", "# nothing here\n", []Issue{{Message: "the file is empty"}}},
		{"several documents", "version: 1\n---\nversion: 1\n", []Issue{{Message: "several YAML documents"}}},
		{"invalid YAML", "version: 1\ndatabase: [\n", []Issue{{Message: "invalid YAML"}}},
		{"top level is a list", "- version: 1\n", []Issue{{Message: "top level must be a mapping"}}},
		{
			"unknown top-level setting", "version: 1\nrisk:\n  block_critical: true\n",
			[]Issue{{Field: "risk", Line: 2, Message: "unknown setting; valid top-level settings: version, database, schema, migrations"}},
		},
		{
			"misspelled setting", "version: 1\ndatabase:\n  drivr: postgres\n",
			[]Issue{{Field: "database.drivr", Line: 3, Message: "valid settings in database: driver, url"}},
		},
		{"section is not a mapping", "version: 1\ndatabase: postgres\n", []Issue{{Field: "database", Line: 2, Message: "must be a mapping"}}},
		{"list expected", "version: 1\nschema:\n  exclude: \"*.tmp\"\n", []Issue{{Field: "schema.exclude", Line: 3, Message: "must be a list"}}},
		{"single value expected", "version: 1\nmigrations:\n  table: [a, b]\n", []Issue{{Field: "migrations.table", Line: 3, Message: "must be a single value"}}},
		{
			"alias", "version: 1\nschema:\n  path: &dir ./db\nmigrations:\n  directory: *dir\n",
			[]Issue{{Field: "migrations.directory", Line: 5, Message: "aliases are not supported"}},
		},
		{"wrong value type", "version: one\n", []Issue{{Message: "cannot unmarshal"}}},
		{"duplicate setting", "version: 1\nversion: 1\n", []Issue{{Message: "already defined"}}},
		{"missing version", "database:\n  driver: postgres\n", []Issue{{Field: "version", Message: "is required"}}},
		{"unsupported version", "version: 2\n", []Issue{{Field: "version", Line: 1, Message: "unsupported configuration version 2"}}},
		{"unsupported driver", "version: 1\ndatabase:\n  driver: mysql\n", []Issue{{Field: "database.driver", Line: 3, Message: `unsupported driver "mysql"`}}},
		{
			"unsupported URL scheme", "version: 1\ndatabase:\n  url: mysql://app@localhost/app\n",
			[]Issue{{Field: "database.url", Line: 3, Message: `unsupported URL scheme "mysql"`}},
		},
		{"invalid URL", "version: 1\ndatabase:\n  url: postgres://app@localhost:port/app\n", []Issue{{Field: "database.url", Line: 3, Message: "is not a valid URL"}}},
		{
			"invalid keyword/value string", "version: 1\ndatabase:\n  url: host=localhost password='unterminated\n",
			[]Issue{{Field: "database.url", Line: 3, Message: "is neither a postgres:// URL nor a keyword/value"}},
		},
		{
			"malformed environment variable reference", "version: 1\ndatabase:\n  url: ${DATABASE URL}\n",
			[]Issue{{Field: "database.url", Line: 3, Message: "invalid environment variable reference"}},
		},
		{
			"environment variable reference outside database.url", "version: 1\nschema:\n  path: ${HOME}/schema\n",
			[]Issue{{Field: "schema.path", Line: 3, Message: "only supported in database.url"}},
		},
		{"invalid pattern", "version: 1\nschema:\n  file_pattern: \"[\"\n", []Issue{{Field: "schema.file_pattern", Line: 3, Message: "not a valid file name pattern"}}},
		{"pattern with a path separator", "version: 1\nschema:\n  file_pattern: sub/*.sql\n", []Issue{{Field: "schema.file_pattern", Line: 3, Message: "path separators"}}},
		{
			"empty exclude pattern", "version: 1\nschema:\n  exclude:\n    - \"*.tmp\"\n    - \"\"\n",
			[]Issue{{Field: "schema.exclude[1]", Line: 5, Message: "must not be empty"}},
		},
		{"unqualified history table", "version: 1\nmigrations:\n  table: history\n", []Issue{{Field: "migrations.table", Line: 3, Message: "schema-qualified"}}},
		{"uppercase identifier", "version: 1\nmigrations:\n  table: Audit.history\n", []Issue{{Field: "migrations.table", Line: 3, Message: "lowercase"}}},
		{
			"SQL in the history table name", "version: 1\nmigrations:\n  table: \"public.t; DROP TABLE users\"\n",
			[]Issue{{Field: "migrations.table", Line: 3, Message: "lowercase"}},
		},
		{
			"identifier too long", "version: 1\nmigrations:\n  table: public." + strings.Repeat("a", 64) + "\n",
			[]Issue{{Field: "migrations.table", Line: 3, Message: "longer than 63 bytes"}},
		},
		{
			"migrations inside the schema directory", "version: 1\nschema:\n  path: ./db\nmigrations:\n  directory: ./db/migrations\n",
			[]Issue{{Field: "migrations.directory", Line: 5, Message: "overlaps schema.path"}},
		},
		{
			"schema and migrations in the same directory", "version: 1\nschema:\n  path: .\nmigrations:\n  directory: .\n",
			[]Issue{{Field: "migrations.directory", Line: 5, Message: "overlaps schema.path"}},
		},
		{
			"unknown settings are reported with invalid values", "version: 2\ndatabase:\n  driver: mysql\n  porte: 5432\n",
			[]Issue{
				{Field: "version", Line: 1, Message: "unsupported configuration version"},
				{Field: "database.driver", Line: 3, Message: "unsupported driver"},
				{Field: "database.porte", Line: 4, Message: "unknown setting"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg, err := loadString(t, tt.content, nil)
			if err == nil {
				t.Fatalf("Load succeeded with %+v, want an error", cfg)
			}
			assertIssues(t, validationIssues(t, err), tt.want)
		})
	}
}

func TestLoadErrorsNeverContainSecrets(t *testing.T) {
	t.Parallel()
	const secret = "hunter2-S3CRET"
	for _, url := range []string{
		"mysql://app:" + secret + "@localhost/app",         // unsupported scheme
		"postgres://app:" + secret + "@localhost:port/app", // invalid URL
		"host=localhost password='" + secret,               // unterminated quoted value
		"postgres://app:" + secret + "${BROKEN@localhost",  // malformed reference
	} {
		_, err := loadString(t, "version: 1\ndatabase:\n  url: \""+url+"\"\n", nil)
		if err == nil {
			t.Fatalf("Load succeeded for url %q, want an error", url)
		}
		if strings.Contains(err.Error(), secret) {
			t.Errorf("error reveals the password:\n%v", err)
		}
	}
}

func TestLoadInvalidURLFromEnvironment(t *testing.T) {
	t.Parallel()
	const secret = "hunter2-S3CRET"
	_, err := loadString(t, "version: 1\ndatabase:\n  url: ${DB_URL}\n", map[string]string{
		"DB_URL": "postgres://app:" + secret + "@localhost:port/app",
	})
	assertIssues(t, validationIssues(t, err), []Issue{
		{Field: "database.url", Line: 3, Message: "is not a valid URL (value obtained from environment variables)"},
	})
	if strings.Contains(err.Error(), secret) {
		t.Errorf("error reveals the password:\n%v", err)
	}
}

func TestLoadFileErrors(t *testing.T) {
	t.Parallel()

	t.Run("missing file", func(t *testing.T) {
		t.Parallel()
		_, err := Load(filepath.Join(t.TempDir(), "missing.yaml"), env(nil))
		if !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("error = %v, want one wrapping fs.ErrNotExist", err)
		}
	})

	t.Run("file too large", func(t *testing.T) {
		t.Parallel()
		_, err := loadString(t, "version: 1\n"+strings.Repeat("#", maxFileSize), nil)
		if err == nil || !strings.Contains(err.Error(), "larger than") {
			t.Errorf("error = %v, want a size error", err)
		}
	})

	t.Run("directory", func(t *testing.T) {
		t.Parallel()
		if _, err := Load(t.TempDir(), env(nil)); err == nil {
			t.Error("Load succeeded on a directory, want an error")
		}
	})
}

func TestLoadEnvironmentInterpolation(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		url         string
		vars        map[string]string
		wantURL     string
		wantMissing []string
		wantWarning bool
	}{
		{
			name:    "whole URL from a variable",
			url:     "${DB_URL}",
			vars:    map[string]string{"DB_URL": "postgres://app:pw@localhost/app"},
			wantURL: "postgres://app:pw@localhost/app",
		},
		{
			name:    "URL assembled from variables",
			url:     "postgres://${DB_USER}:${DB_PASSWORD}@localhost/app",
			vars:    map[string]string{"DB_USER": "app", "DB_PASSWORD": "pw"},
			wantURL: "postgres://app:pw@localhost/app",
		},
		{
			name:        "unset variable",
			url:         "${DB_URL}",
			wantMissing: []string{"DB_URL"},
		},
		{
			name:        "partially resolved URL is discarded",
			url:         "postgres://${DB_USER}:${DB_PASSWORD}@localhost/app",
			vars:        map[string]string{"DB_USER": "app"},
			wantMissing: []string{"DB_PASSWORD"},
		},
		{
			name:    "escaped dollar",
			url:     "postgres://app@localhost/$$app",
			wantURL: "postgres://app@localhost/$app",
		},
		{
			name:        "plain-text password in a URL",
			url:         "postgres://app:pw@localhost/app",
			wantURL:     "postgres://app:pw@localhost/app",
			wantWarning: true,
		},
		{
			name:        "plain-text password in a keyword/value string",
			url:         "host=localhost password=pw",
			wantURL:     "host=localhost password=pw",
			wantWarning: true,
		},
		{
			name:    "no password",
			url:     "postgres://app@localhost/app",
			wantURL: "postgres://app@localhost/app",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg, err := loadString(t, "version: 1\ndatabase:\n  url: '"+tt.url+"'\n", tt.vars)
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if cfg.Database.URL != tt.wantURL {
				t.Errorf("URL = %q, want %q", cfg.Database.URL, tt.wantURL)
			}
			if got := cfg.Database.UnresolvedEnv(); !slices.Equal(got, tt.wantMissing) {
				t.Errorf("UnresolvedEnv() = %q, want %q", got, tt.wantMissing)
			}
			warnings := cfg.Warnings()
			switch {
			case tt.wantWarning && (len(warnings) != 1 || warnings[0].Field != "database.url" || warnings[0].Line != 3):
				t.Errorf("warnings = %v, want one for database.url at line 3", warnings)
			case !tt.wantWarning && len(warnings) != 0:
				t.Errorf("unexpected warnings %v", warnings)
			}
		})
	}
}
