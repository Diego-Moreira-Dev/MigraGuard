// Package introspect reads the current schema of a PostgreSQL database into
// the engine-neutral model of package schema.
//
// It reads the system catalogs (pg_namespace, pg_class, pg_attribute,
// pg_constraint, pg_index, ...) with one query per kind of object, never one
// per table, inside a single read-only transaction. The model it builds is
// normalized like the one the parser builds from the desired schema, so the
// two can be compared. Objects the model cannot represent yet (views, enums,
// functions, ...) are reported as warnings, never silently dropped.
package introspect

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/migraguard/migra-guard/internal/postgres"
	"github.com/migraguard/migra-guard/internal/schema"
)

// Session settings of the introspection transaction.
const (
	// An empty search_path makes PostgreSQL schema-qualify every user object
	// it renders in expressions (nextval('public.t_id_seq'::regclass)), so
	// the output does not depend on the session's settings.
	searchPath       = ""
	statementTimeout = "60s"
	lockTimeout      = "10s"
)

// Inspect reads the schema of the database conn is connected to.
//
// It runs in one REPEATABLE READ, READ ONLY transaction: every query sees
// the same snapshot, and the database cannot be modified. The returned
// warnings describe objects that the model does not represent.
func Inspect(ctx context.Context, conn *postgres.Conn) (*schema.Database, []schema.Issue, error) {
	tx, err := conn.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, nil, fmt.Errorf("starting the introspection transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }() // read-only: nothing to commit

	if _, err := tx.Exec(ctx, "SELECT pg_catalog.set_config('search_path', $1, true), pg_catalog.set_config('statement_timeout', $2, true), pg_catalog.set_config('lock_timeout', $3, true)",
		searchPath, statementTimeout, lockTimeout); err != nil {
		return nil, nil, fmt.Errorf("configuring the introspection session: %w", err)
	}

	r := newReader(tx, conn.ServerVersion)
	for _, step := range []struct {
		what string
		run  func(context.Context) error
	}{
		{"schemas", r.readSchemas},
		{"relations", r.readRelations},
		{"columns", r.readColumns},
		{"constraints", r.readConstraints},
		{"indexes", r.readIndexes},
		{"other objects", r.readOtherObjects},
	} {
		if err := step.run(ctx); err != nil {
			return nil, nil, fmt.Errorf("reading %s: %w", step.what, err)
		}
	}
	r.db.Normalize()
	return r.db, r.warns, nil
}

// reader accumulates the model while the catalog queries run.
type reader struct {
	tx      pgx.Tx
	version int
	db      *schema.Database
	warns   []schema.Issue
	schemas map[uint32]*schema.Schema // by namespace OID
	tables  map[uint32]*table         // by relation OID
}

type table struct {
	model   *schema.Table
	columns map[int16]*schema.Column // by attnum
}

func newReader(tx pgx.Tx, version int) *reader {
	return &reader{
		tx:      tx,
		version: version,
		db:      &schema.Database{},
		schemas: make(map[uint32]*schema.Schema),
		tables:  make(map[uint32]*table),
	}
}

func (r *reader) warnf(format string, args ...any) {
	r.warns = append(r.warns, schema.Issue{Message: fmt.Sprintf(format, args...)})
}

// since returns expr on servers at least as recent as version, and fallback
// on older ones, for catalog columns added by later releases.
func (r *reader) since(version int, expr, fallback string) string {
	if r.version >= version {
		return expr
	}
	return fallback
}
