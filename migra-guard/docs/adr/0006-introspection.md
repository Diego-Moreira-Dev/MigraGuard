# ADR 0006: Reading the current schema

- Status: Accepted
- Date: 2026-11-30

## Context

The diff engine (milestone 3) compares the desired schema with the current
one. The current schema must be read from a live database, possibly in
production, into the same model the parser builds, without side effects, and
without dropping what the model cannot represent.

## Decision

1. **The system catalogs are read directly** (`pg_namespace`, `pg_class`,
   `pg_attribute`, `pg_type`, `pg_attrdef`, `pg_constraint`, `pg_index`,
   `pg_depend`, ...). `information_schema` is not used: it hides objects the
   user does not own, has no index information and loses details such as
   operator classes, `NULLS NOT DISTINCT` and owned sequences.
2. **One query per kind of object** (schemas, relations, columns,
   constraints, indexes, other objects), never one per table: six queries
   whatever the size of the schema. The queries take no parameters, and
   names are computed by PostgreSQL itself (`format_type`, `pg_get_expr`,
   `pg_get_indexdef`).
3. **One `REPEATABLE READ`, `READ ONLY` transaction.** Every query sees the
   same snapshot, and PostgreSQL itself refuses any write. Session settings
   are changed with `set_config(..., true)` and end with the transaction.
4. **An empty `search_path` during the transaction.** PostgreSQL then
   schema-qualifies every user object it renders in expressions
   (`nextval('public.t_id_seq'::regclass)`), so the output depends neither
   on the connecting role's settings nor on the database's, and matches the
   parser's rendering of serial defaults exactly.
5. **Timeouts:** connection 15 s (or less with `connect_timeout`), statements
   60 s, locks 10 s, and the command honors Ctrl-C.
6. **The same normalization as the parser:** types are converted by the
   shared `pgtypes` package (typmods decoded, including the 11-bit signed
   numeric scale of PostgreSQL 15+), and the model is sorted by
   `schema.Database.Normalize`.
7. **Nothing is dropped silently.** Objects the model cannot represent yet
   are reported as warnings: views, materialized views, foreign and
   partitioned tables, partitions, standalone sequences, enums, domains,
   composite and range types, functions, triggers, extensions, exclusion
   constraints, unsupported column types and collations, and index options
   (`INCLUDE`, operator classes, `NULLS NOT DISTINCT`). Objects created by an
   extension are reported once, as the extension. Comments, ownership and
   privileges are outside the model, as documented.
8. **Supported servers: PostgreSQL 14 to 18.** Older servers are refused;
   newer ones are read with a warning. Catalog columns added by later
   versions are only queried on servers that have them.
9. **Connection errors never contain the URL.** pgx redacts passwords in its
   own parse errors on a best-effort basis only, so an unparsable URL
   yields a fixed message.

## Verification

Integration tests apply each golden schema of the parser to PostgreSQL 14,
17 and 18, introspect it, and require the introspected model to equal the
parsed one in everything but expression text (milestone 3 normalizes
expressions). They also run the interpreter's error cases on each version.
Running them on PostgreSQL 18 found a rule that differs between versions: a
`NULL` column in a primary key is rejected by 18 and accepted by 14 to 17.
The interpreter now follows the strictest version (ADR 0005).

## Consequences

- `inspect` is safe to run against production: it reads, in one short
  transaction, and cannot write.
- Default, check, generated and index expressions are PostgreSQL's
  rendering (`'BR'::bpchar`), not the parser's (`'BR'`); comparing them is
  the diff engine's job.
- Supporting a new kind of object means reading it here and in the parser,
  and removing its warning.
