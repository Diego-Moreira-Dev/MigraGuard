//go:build integration

package introspect

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/migraguard/migra-guard/internal/postgres"
	"github.com/migraguard/migra-guard/internal/postgres/parser"
	"github.com/migraguard/migra-guard/internal/postgres/pgtest"
	"github.com/migraguard/migra-guard/internal/schema"
)

// inspectSQL applies sql to a new database and introspects it.
func inspectSQL(t *testing.T, sql string) (*schema.Database, []schema.Issue) {
	t.Helper()
	dbURL := pgtest.NewDatabase(t)
	if err := pgtest.Exec(t, dbURL, sql); err != nil {
		t.Fatalf("PostgreSQL rejected the SQL: %v", err)
	}
	ctx := context.Background()
	conn, err := postgres.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	db, warnings, err := Inspect(ctx, conn)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	return db, warnings
}

// structuralJSON renders a model as JSON without source positions and with
// expressions replaced by a marker: the parser and PostgreSQL render
// expressions differently (implicit casts, parentheses), which the diff
// engine normalizes (milestone 3). Everything else must be identical.
func structuralJSON(t *testing.T, db *schema.Database) string {
	t.Helper()
	data, err := json.Marshal(db)
	if err != nil {
		t.Fatal(err)
	}
	var clone schema.Database
	if err := json.Unmarshal(data, &clone); err != nil {
		t.Fatal(err)
	}
	mark := func(s *string) {
		if *s != "" {
			*s = "<expression>"
		}
	}
	for _, s := range clone.Schemas {
		s.Source = nil
		for _, tbl := range s.Tables {
			tbl.Source = nil
			for _, c := range tbl.Columns {
				c.Source = nil
				mark(&c.Default)
				mark(&c.Generated)
			}
			if tbl.PrimaryKey != nil {
				tbl.PrimaryKey.Source = nil
			}
			for _, u := range tbl.Uniques {
				u.Source = nil
			}
			for _, c := range tbl.Checks {
				c.Source = nil
				mark(&c.Expression)
			}
			for _, f := range tbl.ForeignKeys {
				f.Source = nil
			}
			for _, i := range tbl.Indexes {
				i.Source = nil
				mark(&i.Where)
				for k := range i.Keys {
					mark(&i.Keys[k].Expression)
				}
			}
		}
	}
	out, err := json.MarshalIndent(&clone, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// TestDesiredAndCurrentModelsMatch applies each golden schema of the parser
// to PostgreSQL and checks that introspection finds exactly what the parser
// predicted: names, types, nullability, sequences, identity, constraints
// and indexes.
func TestDesiredAndCurrentModelsMatch(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "parser", "testdata", "golden", "*.sql"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no golden schemas (%v)", err)
	}
	for _, file := range files {
		t.Run(strings.TrimSuffix(filepath.Base(file), ".sql"), func(t *testing.T) {
			t.Parallel()
			sql, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			desired, _, err := parser.Parse([]parser.Source{{Name: filepath.Base(file), SQL: string(sql)}})
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			current, warnings := inspectSQL(t, string(sql))
			if len(warnings) != 0 {
				t.Errorf("unexpected introspection warnings: %v", warnings)
			}
			want, got := structuralJSON(t, desired), structuralJSON(t, current)
			if want != got {
				t.Errorf("introspected model differs from the parsed one\n--- parsed\n%s\n--- introspected\n%s", want, got)
			}
			logExpressions(t, desired, current)
		})
	}
}

// logExpressions shows, with -v, how the parser and PostgreSQL render the
// same default expressions: input for the normalization of milestone 3.
func logExpressions(t *testing.T, desired, current *schema.Database) {
	for _, ds := range desired.Schemas {
		cs := current.Schema(ds.Name)
		for _, dt := range ds.Tables {
			ct := cs.Table(dt.Name)
			for _, dc := range dt.Columns {
				if cc := ct.Column(dc.Name); dc.Default != cc.Default {
					t.Logf("default of %s.%s: parsed %q, PostgreSQL %q", dt.QualifiedName(), dc.Name, dc.Default, cc.Default)
				}
			}
		}
	}
}

func TestSerialDefaultsMatchExactly(t *testing.T) {
	t.Parallel()
	// With an empty search_path, PostgreSQL qualifies the sequence the same
	// way the parser does, whatever the schema.
	sql := `CREATE SCHEMA "user"; CREATE TABLE "user".t (id serial); CREATE TABLE p (id bigserial);`
	desired, _, err := parser.Parse([]parser.Source{{Name: "s.sql", SQL: sql}})
	if err != nil {
		t.Fatal(err)
	}
	current, _ := inspectSQL(t, sql)
	for _, name := range []string{"public", "user"} {
		d, c := desired.Schema(name).Tables[0].Columns[0], current.Schema(name).Tables[0].Columns[0]
		if d.Default != c.Default {
			t.Errorf("%s: parsed default %q, PostgreSQL %q", name, d.Default, c.Default)
		}
	}
}

func TestUnsupportedObjectsAreReported(t *testing.T) {
	t.Parallel()
	_, warnings := inspectSQL(t, `
CREATE EXTENSION pgcrypto;
CREATE SCHEMA app;
CREATE TYPE app.mood AS ENUM ('ok', 'sad');
CREATE DOMAIN app.positive AS integer CHECK (VALUE > 0);
CREATE TABLE app.person (
    id integer PRIMARY KEY,
    mood app.mood,
    score real,
    name text COLLATE "C"
);
ALTER TABLE app.person ADD CONSTRAINT person_score CHECK (score > 0) NOT VALID;
CREATE VIEW app.happy AS SELECT id FROM app.person;
CREATE SEQUENCE app.counter;
CREATE UNLOGGED TABLE app.cache (k text);
CREATE TABLE app.event (at date) PARTITION BY RANGE (at);
CREATE TABLE app.event_2026 PARTITION OF app.event FOR VALUES FROM ('2026-01-01') TO ('2027-01-01');
CREATE INDEX person_name_pattern ON app.person (name text_pattern_ops) INCLUDE (id);
CREATE TABLE app.booking (room integer, slot int4range, EXCLUDE USING gist (slot WITH &&));
CREATE FUNCTION app.touch() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RETURN NEW; END $$;
CREATE TRIGGER person_touch BEFORE UPDATE ON app.person FOR EACH ROW EXECUTE FUNCTION app.touch();
ALTER TABLE app.person ENABLE ROW LEVEL SECURITY;
`)
	var all strings.Builder
	for _, w := range warnings {
		all.WriteString(w.Message + "\n")
	}
	for _, want := range []string{
		"extension pgcrypto is installed",
		"enum type app.mood is not supported",
		"domain app.positive is not supported",
		"column app.person.mood has type app.mood",
		"column app.person.score has type real",
		"column app.person.name has a non-default collation",
		"constraint person_score of table app.person is NOT VALID",
		"view app.happy is not supported",
		"sequence app.counter is not owned by a column",
		"table app.cache is UNLOGGED",
		"table app.event is partitioned",
		"table app.event_2026 is a partition",
		"index person_name_pattern of table app.person uses INCLUDE columns and a non-default operator class",
		"constraint booking_slot_excl of table app.booking is an exclusion constraint",
		"schema app has 1 functions or procedures",
		"table app.person has 1 triggers",
		"table app.person has row level security enabled",
	} {
		if !strings.Contains(all.String(), want) {
			t.Errorf("no warning containing %q in:\n%s", want, all.String())
		}
	}
	// pgcrypto's functions live in public: they belong to the extension and
	// must not be reported again as user functions.
	if strings.Contains(all.String(), "schema public has") {
		t.Errorf("extension objects reported as user objects:\n%s", all.String())
	}
}

func TestInspectLeavesTheSessionUnchanged(t *testing.T) {
	t.Parallel()
	dbURL := pgtest.NewDatabase(t)
	ctx := context.Background()
	conn, err := postgres.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	var before, after string
	if err := conn.QueryRow(ctx, "SHOW search_path").Scan(&before); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Inspect(ctx, conn); err != nil {
		t.Fatal(err)
	}
	if err := conn.QueryRow(ctx, "SHOW search_path").Scan(&after); err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Errorf("search_path changed from %q to %q", before, after)
	}
}

func TestInspectIsDeterministic(t *testing.T) {
	t.Parallel()
	sql, err := os.ReadFile(filepath.Join("..", "parser", "testdata", "golden", "constraints.sql"))
	if err != nil {
		t.Fatal(err)
	}
	dbURL := pgtest.NewDatabase(t)
	if err := pgtest.Exec(t, dbURL, string(sql)); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	conn, err := postgres.Connect(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	var first []byte
	for range 5 {
		db, warnings, err := Inspect(ctx, conn)
		if err != nil {
			t.Fatal(err)
		}
		out, _ := json.Marshal(struct {
			DB       *schema.Database
			Warnings []schema.Issue
		}{db, warnings})
		if first == nil {
			first = out
		} else if !bytes.Equal(first, out) {
			t.Fatal("two introspections of the same database differ")
		}
	}
}
