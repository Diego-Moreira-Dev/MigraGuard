# ADR 0005: Interpreting the desired schema

- Status: Accepted
- Date: 2026-11-30

## Context

The desired schema is PostgreSQL DDL spread over several files. To compare it
with a live database (milestone 3), MigraGuard needs the same model on both
sides. Introspection (milestone 2) reports what PostgreSQL actually created,
which differs from what the files literally say:

- `SERIAL` is an `integer` column, `NOT NULL`, with a `nextval(...)` default
  and an owned sequence named `<table>_<column>_seq`.
- Unnamed constraints and indexes get generated names (`site_pkey`,
  `department_site_id_fkey`, `event_lower_expr_idx`), truncated to 63 bytes
  and suffixed with numbers on conflict.
- `VARCHAR` is `character varying`, `CHAR` alone is `character(1)`,
  `numeric(10)` is `numeric(10,0)` and `DEFAULT NULL` stores no default.

The desired schema must never be executed against the target database to find
this out (specification §6).

## Decision

1. **The files are interpreted, not executed.** After parsing with pg_query
   (ADR 0002), each statement is applied, in order, to an in-memory catalog
   that starts like an empty PostgreSQL database, where only `public` exists.
2. **Order follows PostgreSQL.** Files are read in path order and statements
   in file order. A table must be created before it is referenced or altered,
   exactly as when PostgreSQL runs the files on an empty database. The
   guarantee that results: files that pass `validate` run on an empty
   PostgreSQL 17 database.
3. **PostgreSQL's rules are reproduced:** its errors (missing referenced
   unique key, conflicting NULL/NOT NULL, identity on a non-integer column,
   ...), its implicit expansions (`SERIAL`, primary keys implying `NOT NULL`)
   and its naming algorithms (`makeObjectName`, `ChooseRelationName`,
   `ChooseConstraintName`, `ChooseIndexColumnNames`, `FigureColnameInternal`),
   including the namespaces they check (relations per schema, constraint
   names schema-wide).
4. **Unqualified names resolve to `public`**, PostgreSQL's default
   `search_path` for a role without a schema of its own.
5. **Nothing is ignored.** Every accepted parse tree node goes through a
   generic check, based on protobuf reflection, that rejects any field the
   interpreter does not handle explicitly. Unknown syntax, including syntax
   added by future PostgreSQL versions, becomes an explicit error instead of
   being dropped silently.
6. **Stricter than PostgreSQL where it protects the user**, always with an
   explicit message:
   - duplicate definitions, even with `IF NOT EXISTS`, because PostgreSQL
     would keep the first one silently;
   - identifiers longer than 63 bytes, which PostgreSQL truncates silently;
   - `timestamp(7)`, which PostgreSQL reduces to 6 silently;
   - a `UNIQUE` constraint repeating the primary key, which PostgreSQL drops
     silently;
   - execution strategies that do not describe a state: `CONCURRENTLY` and
     `NOT VALID`;
   - session objects (temporary tables), data statements and an empty
     schema, which would mean "drop everything".
7. **Contradictions that PostgreSQL accepts become warnings**: duplicate
   indexes, foreign keys between different types, `SET NULL` on a `NOT NULL`
   column, array sizes.
8. **Rules that differ between supported versions follow the strictest
   one.** A `NULL` column in a primary key of the same `CREATE TABLE` is an
   error: PostgreSQL 18 rejects it, while 14 to 17 silently ignore `NULL`
   (found by the integration tests of milestone 2).
9. **Expressions are stored as SQL deparsed by pg_query** (`DEFAULT`,
   `CHECK`, generated columns, index expressions and predicates). This makes
   them independent of formatting, but not identical to PostgreSQL's stored
   form, which adds implicit casts (`price > (0)::numeric`) and qualifies
   names according to the `search_path`. Comparing expressions is addressed
   in milestone 3.

## Verification

Seven fixture schemas (`internal/postgres/parser/testdata/golden`) were
applied to PostgreSQL 17.12, and the resulting catalog was compared with
MigraGuard's model: table, column, constraint, index and sequence names,
types, nullability, identity, generated columns and foreign key details
matched with zero differences. Each of the 56 cases of
`testdata/errors.sql` was also run on PostgreSQL to confirm its declared
classification: PostgreSQL rejects it too, or accepts it and MigraGuard is
stricter for the stated reason. This verification was a one-off script; it
becomes an automated integration test with the PostgreSQL test
infrastructure of milestone 2.

## Consequences

- The model of the desired schema carries the names and types introspection
  will report, so the diff will not see false differences on them.
- Supported syntax is an explicit allowlist. Supporting a new clause means
  handling it in the interpreter; until then, users get an error naming the
  clause.
- The interpreter can diverge from PostgreSQL in rare cases. Known one: index
  keys on XML or SQL/JSON constructors get the column name "expr", whereas
  PostgreSQL derives a name. An optional check against a disposable database
  remains possible later.
