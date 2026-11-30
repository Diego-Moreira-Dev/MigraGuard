//go:build integration

package parser

import (
	"testing"

	"github.com/migraguard/migra-guard/internal/postgres/pgtest"
)

// TestErrorCasesAgainstPostgres runs every case of testdata/errors.sql on
// PostgreSQL and checks its declared classification: "rejects" cases must
// fail there too, and "accepts" cases, where MigraGuard is stricter on
// purpose, must succeed. "varies" cases depend on the server version and
// are not checked.
func TestErrorCasesAgainstPostgres(t *testing.T) {
	for _, tc := range readErrorCases(t) {
		if tc.postgres == "varies" {
			continue
		}
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := pgtest.Exec(t, pgtest.NewDatabase(t), tc.sql)
			switch {
			case tc.postgres == "rejects" && err == nil:
				t.Errorf("PostgreSQL accepted the SQL; the case says it rejects it")
			case tc.postgres == "accepts" && err != nil:
				t.Errorf("PostgreSQL rejected the SQL (%v); the case says it accepts it", err)
			}
		})
	}
}

// TestGoldenSchemasRunOnPostgres checks the guarantee of the interpreter:
// files that pass validation run on an empty database.
func TestGoldenSchemasRunOnPostgres(t *testing.T) {
	for _, tc := range goldenSources(t) {
		t.Run(tc.Name, func(t *testing.T) {
			t.Parallel()
			if err := pgtest.Exec(t, pgtest.NewDatabase(t), tc.SQL); err != nil {
				t.Errorf("PostgreSQL rejected a schema the interpreter accepts: %v", err)
			}
		})
	}
}
