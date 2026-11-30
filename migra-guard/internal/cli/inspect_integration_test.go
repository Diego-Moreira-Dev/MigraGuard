//go:build integration

package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/migraguard/migra-guard/internal/postgres/pgtest"
)

// TestInspectMatchesValidate applies the example project to a database and
// checks that inspect reads back what validate predicts.
func TestInspectMatchesValidate(t *testing.T) {
	t.Parallel()
	dbURL := pgtest.NewDatabase(t)
	files, err := filepath.Glob(filepath.Join("..", "..", "examples", "basic", "schema", "*.sql"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		sql, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if err := pgtest.Exec(t, dbURL, string(sql)); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
	}
	env := map[string]string{"MIGRAGUARD_DATABASE_URL": dbURL}

	r := invoke(t, env, "inspect", "-c", exampleConfig)
	r.assertCode(t, ExitOK)
	for _, want := range []string{"(PostgreSQL ", "user.user        7 columns  primary key, 1 unique constraint, 1 foreign key, 1 index", "Read 2 schemas, 3 tables, 1 index."} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("stdout does not contain %q:\n%s", want, r.stdout)
		}
	}

	inspected := invoke(t, env, "inspect", "--json", "-c", exampleConfig)
	inspected.assertCode(t, ExitOK)
	validated := invoke(t, nil, "validate", "--json", "-c", exampleConfig)
	validated.assertCode(t, ExitOK)
	if got, want := structure(t, inspected.stdout), structure(t, validated.stdout); got != want {
		t.Errorf("inspect and validate disagree:\n--- validate\n%s\n--- inspect\n%s", want, got)
	}
}

// structure summarizes the schema of a JSON report: tables, columns with
// types and nullability, and constraint and index names.
func structure(t *testing.T, report string) string {
	t.Helper()
	var doc struct {
		Schema struct {
			Schemas []struct {
				Tables []struct {
					Schema, Name string
					Columns      []struct {
						Name    string `json:"name"`
						NotNull bool   `json:"not_null"`
						Type    struct {
							Name   string `json:"name"`
							Length *int   `json:"length"`
						} `json:"type"`
						Sequence string `json:"sequence"`
					} `json:"columns"`
					PrimaryKey  *struct{ Name string }  `json:"primary_key"`
					Uniques     []struct{ Name string } `json:"uniques"`
					ForeignKeys []struct{ Name string } `json:"foreign_keys"`
					Indexes     []struct{ Name string } `json:"indexes"`
				} `json:"tables"`
			} `json:"schemas"`
		} `json:"schema"`
	}
	decodeJSON(t, report, &doc)
	out, err := json.Marshal(doc.Schema)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}
