# Desired schema format

The desired schema is written in PostgreSQL DDL, in one or more `.sql` files.
MigraGuard interprets the files without executing them, the way PostgreSQL
would run them on an empty database ([ADR 0005](adr/0005-schema-interpretation.md)).
Run `migra-guard validate` to check them.

## Files

`schema.path` in the configuration is a file or a directory. In a directory,
every file whose name matches `schema.file_pattern` (default `*.sql`) and no
`schema.exclude` pattern is read, subdirectories included. Hidden files and
directories (name starting with `.`) are skipped.

Files are read in the byte order of their path relative to `schema.path`:
`001_general.sql`, `002_user.sql`, `a.sql`, `a/x.sql`. **Order matters:** as in
PostgreSQL, a schema must be created before its tables, and a table before it
is referenced or altered. Number the files to make the order explicit.

Files must be UTF-8. A leading byte order mark is ignored.

## Statements

| Statement | Notes |
|---|---|
| `CREATE SCHEMA [IF NOT EXISTS] name` | Repeating `CREATE SCHEMA IF NOT EXISTS` in several files is allowed. `public` exists already. |
| `CREATE TABLE [IF NOT EXISTS] [schema.]name (...)` | Columns, column constraints and table constraints. Each table is defined once. |
| `CREATE [UNIQUE] INDEX [name] ON table [USING method] (...) [WHERE ...]` | Unnamed indexes get PostgreSQL's generated name. |
| `ALTER TABLE [ONLY] table ADD [CONSTRAINT name] ...` | `CHECK`, `PRIMARY KEY`, `UNIQUE` and `FOREIGN KEY` only; typically used for circular foreign keys. |

Unqualified names refer to the `public` schema.

Every other statement is rejected with an explicit error. Not supported yet:
views, sequences, types (enums, domains), extensions, functions, triggers,
comments, grants. Data statements (`INSERT`, `UPDATE`, ...) and transaction
statements do not belong in the desired schema.

## Columns

```sql
name type [NOT NULL | NULL] [DEFAULT expr]
     [GENERATED {ALWAYS | BY DEFAULT} AS IDENTITY]
     [GENERATED ALWAYS AS (expr) STORED]
     [column constraints]
```

### Types

| Written as | Canonical type |
|---|---|
| `smallint`, `int2` | `smallint` |
| `integer`, `int`, `int4` | `integer` |
| `bigint`, `int8` | `bigint` |
| `smallserial`, `serial`, `bigserial` (and `serial2/4/8`) | `smallint`/`integer`/`bigint`, `NOT NULL`, with an owned sequence and a `nextval(...)` default |
| `boolean`, `bool` | `boolean` |
| `varchar`, `varchar(n)`, `character varying(n)` | `character varying[(n)]` |
| `char`, `char(n)`, `character(n)` | `character(n)`; `char` alone is `character(1)` |
| `text`, `uuid`, `date`, `json`, `jsonb` | the same |
| `timestamp[(p)] [without time zone]` | `timestamp[(p)] without time zone` |
| `timestamptz[(p)]`, `timestamp[(p)] with time zone` | `timestamp[(p)] with time zone` |
| `numeric`, `numeric(p)`, `numeric(p,s)`, `decimal(...)` | `numeric`, `numeric(p,0)`, `numeric(p,s)` |
| any of the above followed by `[]` | an array of it |

Other types are rejected for now: `real`, `double precision`, `time`,
`interval`, `bytea`, network types, user-defined types and others.

Modifiers are checked like PostgreSQL checks them (`varchar(0)` and
`numeric(1001)` are errors). `timestamp(7)`, which PostgreSQL silently
reduces to 6, is an error.

### Defaults, identity and generated columns

- `DEFAULT NULL` is the absence of a default, as in PostgreSQL.
- A default cannot reference columns or use subqueries.
- Identity columns must be `smallint`, `integer` or `bigint`; they are
  `NOT NULL` and own a sequence. Sequence options (`START WITH`, ...) are not
  supported yet.
- Stored generated columns may reference other, non-generated, columns.

## Constraints

| Constraint | Column form | Table form |
|---|---|---|
| Primary key | `PRIMARY KEY` | `PRIMARY KEY (a, b)` |
| Unique | `UNIQUE` | `UNIQUE (a, b)` |
| Check | `CHECK (expr)` | `CHECK (expr)` |
| Foreign key | `REFERENCES t [(col)]` | `FOREIGN KEY (a, b) REFERENCES t [(x, y)]` |

Any of them can be named with `CONSTRAINT name`. Foreign keys support
`ON DELETE` and `ON UPDATE` actions (`NO ACTION`, `RESTRICT`, `CASCADE`,
`SET NULL`, `SET DEFAULT`), `MATCH SIMPLE` or `MATCH FULL`, and `DEFERRABLE`
and `INITIALLY DEFERRED|IMMEDIATE`, which are also accepted on primary keys
and unique constraints.

The checks are PostgreSQL's: referenced columns must form a primary key, a
unique constraint or a unique index of the referenced table; the column types
must be comparable; a table has at most one primary key, whose columns become
`NOT NULL`. In addition, a `UNIQUE` constraint repeating the primary key or
another unique constraint is an error, because PostgreSQL drops it silently.

Not supported yet: `EXCLUDE`, `NULLS NOT DISTINCT`, `INCLUDE`, `NO INHERIT`,
`NOT VALID` and storage options.

## Indexes

Keys are columns or expressions, with `ASC`/`DESC` and
`NULLS FIRST`/`NULLS LAST` (B-tree only). Methods: `btree` (default), `hash`,
`gist`, `spgist`, `gin`, `brin`. Partial indexes (`WHERE`) are supported.
`CONCURRENTLY` is rejected: how an index is built is a migration decision,
not part of the desired state. Not supported yet: operator classes,
collations, `INCLUDE` and storage options.

## Names

Unnamed constraints, indexes and sequences receive the names PostgreSQL
would give them, so that they match what introspection finds in the
database:

| Object | Name |
|---|---|
| Primary key | `<table>_pkey` |
| Unique constraint | `<table>_<columns>_key` |
| Foreign key | `<table>_<columns>_fkey` |
| Check on one column | `<table>_<column>_check` |
| Other checks | `<table>_check` |
| Index | `<table>_<columns or expression names>_idx` |
| Serial or identity sequence | `<table>_<column>_seq` |

Names are truncated to 63 bytes, and a number is appended to the label on
conflict (`t_a_check1`). Identifiers written longer than 63 bytes are errors,
because PostgreSQL would silently truncate them.

## Errors and warnings

Every problem is reported with its file, line and column, and every problem
of a run is reported at once:

```text
Error: invalid schema:
  - schema/002_user.sql:2:13: foreign key from public.b(a_id) to public.a(id) cannot be implemented: types text and integer are incompatible
  - schema/002_user.sql:3:5: type real is not supported (supported types: ...)
```

Warnings point at valid but suspicious definitions and do not fail
validation: duplicate indexes, foreign keys between different types, `SET NULL` on a `NOT NULL` column, and array
sizes, which PostgreSQL does not enforce.
