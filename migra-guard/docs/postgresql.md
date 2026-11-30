# PostgreSQL support

## Versions

| Version | Status |
|---|---|
| 14, 15, 16, 17, 18 | Supported. 14, 17 and 18 are tested in CI. |
| 13 and older | Refused by `inspect` (end of life). |
| 19 and newer | Read with a warning until tested. |

The desired schema is parsed with the PostgreSQL 17 grammar (pg_query 17).
Where the supported versions disagree on what is valid, the interpreter
follows the strictest one, so that a desired schema that passes `validate`
runs on every supported version.

## What is represented

The schema model, on both sides (desired and current), covers:

- schemas;
- tables (regular, logged);
- columns of the types listed in [schema-format.md](schema-format.md), with
  `NOT NULL`, defaults, identity, stored generated columns and the sequences
  owned by serial and identity columns;
- primary key, unique, check and foreign key constraints, with deferrability,
  referential actions and match type;
- indexes: method, unique, key columns or expressions, ordering, partial
  predicate.

## What is reported but not represented yet

`inspect` reports these as warnings and leaves them out of the model; the
desired schema rejects them with an error:

- views and materialized views, foreign tables, partitioned tables and
  partitions, table inheritance, unlogged tables, row level security;
- standalone sequences;
- enums, domains, composite and range types, and columns of other types;
- functions, procedures and triggers;
- extensions (and every object an extension creates);
- exclusion constraints, `NOT VALID` and `NO INHERIT` constraints, foreign
  keys with `ON DELETE SET NULL (columns)`;
- index `INCLUDE` columns, non-default operator classes and collations,
  `NULLS NOT DISTINCT`, invalid indexes.

## Outside the model

Comments, ownership, privileges (`GRANT`), tablespaces and storage
parameters are not part of the model and are not compared.

## How the current schema is read

`migra-guard inspect` reads the system catalogs in a single `REPEATABLE
READ`, `READ ONLY` transaction, with six queries whatever the size of the
schema ([ADR 0006](adr/0006-introspection.md)). It needs only the right to
connect and to read the catalogs; any role that can connect can run it, but
it sees the objects of every schema except PostgreSQL's own
(`pg_catalog`, `information_schema`, `pg_toast`, temporary schemas) and
those created by extensions.

## Expressions

Defaults, check constraints, generated columns and index expressions are
stored as SQL text. The desired schema renders them with pg_query's
deparser, the current schema with PostgreSQL's `pg_get_expr`, and the two
differ: PostgreSQL adds implicit casts (`'BR'` becomes `'BR'::bpchar`,
`price > 0` becomes `price > 0::numeric`). They are compared after
normalization by the diff engine (milestone 3).
