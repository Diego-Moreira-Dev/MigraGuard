// Package pgtest provides throwaway PostgreSQL databases to integration
// tests. Tests that use it are built with the "integration" tag and need the
// MIGRAGUARD_TEST_DATABASE_URL environment variable: a postgres:// URL of a
// server where the user may create databases ("make db-up" starts one).
package pgtest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	pg "github.com/pganalyze/pg_query_go/v6"
)

// EnvURL names the environment variable holding the administration URL.
const EnvURL = "MIGRAGUARD_TEST_DATABASE_URL"

// AdminURL returns the administration URL. It fails the test when the
// variable is missing: a test built with the integration tag must not pass
// by skipping its checks.
func AdminURL(t testing.TB) string {
	t.Helper()
	u := os.Getenv(EnvURL)
	if u == "" {
		t.Fatalf("%s is not set; start a server with \"make db-up\" and run \"make test-integration\"", EnvURL)
	}
	return u
}

// NewDatabase creates an empty database, dropped when the test ends, and
// returns its URL.
func NewDatabase(t testing.TB) string {
	t.Helper()
	admin := AdminURL(t)
	suffix := make([]byte, 6)
	if _, err := rand.Read(suffix); err != nil {
		t.Fatal(err)
	}
	name := "mg_test_" + hex.EncodeToString(suffix)
	ident := pgx.Identifier{name}.Sanitize()

	exec(t, admin, "CREATE DATABASE "+ident)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		conn, err := pgx.Connect(ctx, admin)
		if err != nil {
			t.Errorf("dropping test database: %v", err)
			return
		}
		defer conn.Close(ctx)
		if _, err := conn.Exec(ctx, "DROP DATABASE IF EXISTS "+ident+" WITH (FORCE)"); err != nil {
			t.Errorf("dropping test database: %v", err)
		}
	})

	parsed, err := url.Parse(admin)
	if err != nil {
		t.Fatalf("%s must be a postgres:// URL: %v", EnvURL, err)
	}
	parsed.Path = "/" + name
	return parsed.String()
}

// Exec runs sql, which may hold several statements, on the database at
// dbURL, and returns PostgreSQL's error.
func Exec(t testing.TB, dbURL, sql string) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	conn, err := pgx.Connect(ctx, dbURL)
	if err != nil {
		t.Fatalf("connecting to the test database: %v", err)
	}
	defer conn.Close(ctx)
	// Run the statements one by one, like psql running a file: sent
	// together, they would form one implicit transaction, in which
	// statements such as CREATE INDEX CONCURRENTLY are not allowed.
	statements, err := pg.SplitWithParser(sql, true)
	if err != nil {
		return err
	}
	for _, stmt := range statements {
		if _, err := conn.Exec(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}

func exec(t testing.TB, dbURL, sql string) {
	t.Helper()
	if err := Exec(t, dbURL, sql); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}
