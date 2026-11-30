# ADR 0001: Package layout and engine boundaries

- Status: Accepted
- Date: 2026-11-30

## Context

MigraGuard is a pipeline: parse the desired schema, introspect the current
one, diff, plan, assess risk, generate SQL, run migrations. PostgreSQL is the
only engine for the first release, but the architecture must allow others
(such as MySQL) without rewriting the core.

The initial specification proposed one package per pipeline stage, with
PostgreSQL code in subpackages or files of several of them
(`parser/postgres`, `database/postgres`, `generator/postgres.go`,
`validation/postgres.go`), and separate generic packages for parsing
(`parser/sql`, `parser/ast`), database access (`database/`) and validation
(`validation/`).

## Decision

1. **Engine-neutral core.** `schema` (model), `diff`, `planner`, `risk` and
   `migration` depend only on the schema model and on each other's data
   types, never on PostgreSQL specifics.
2. **One home per engine.** Everything engine-specific lives under
   `internal/postgres/`: parsing (pg_query AST to schema model),
   introspection (catalog queries), SQL generation and execution details
   such as advisory locks.
3. **Interfaces at the consumer, when needed.** No generic `database`
   interface is defined upfront. When a core package needs to call
   engine-specific code, it declares the small interface it consumes, at the
   point where a second implementation or a test seam requires it.
4. **No custom AST.** The parser converts pg_query's AST directly into the
   schema model.
5. **Validation lives with its data.** Configuration, schema and migration
   validation are implemented in their packages; the `validate` command
   orchestrates them.
6. **Everything under `internal/`.** No public Go API until it is a goal.
7. **Directories appear with their content.** No empty packages or
   placeholder files. Test fixtures live in `testdata/` next to their tests.

## Consequences

- Adding an engine means adding `internal/<engine>/` and wiring it in `cli`.
  The diff, planner and generic risk rules are reused.
- Engine-specific risk knowledge (for example, which `ALTER TABLE` forms
  rewrite a table in PostgreSQL) needs a hook from the generic risk engine
  into engine code. This is designed in milestone 5.
- Package names for milestones 1 to 7 in [architecture.md](../architecture.md)
  are intentions, confirmed when each milestone starts.

## Alternatives considered

- **The proposed layout.** It groups code by layer, so the engine-specific
  parts of one feature are spread across many packages, and adding an engine
  touches all of them. Generic `database` and `parser/ast` abstractions
  designed before a second implementation exists would encode PostgreSQL
  assumptions anyway.
- **A single `postgres` package.** It would grow to thousands of lines mixing
  parsing, catalog queries and SQL generation. Subpackages per concern keep
  each part reviewable.
