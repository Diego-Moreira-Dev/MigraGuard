# Architecture

This document describes how MigraGuard is organized and why. Individual
decisions are recorded in [decision records](adr/).

## Principles

1. **Never silently destroy data.** Destructive or ambiguous changes are
   surfaced and blocked by default. Being conservative wins over looking
   clever: a rename is never guessed without sufficient evidence.
2. **Deterministic.** The same inputs always produce the same output, so
   plans and migrations can be reviewed, reproduced and diffed.
3. **One stage, one responsibility.** Each step of the pipeline below is a
   separate package. Stages exchange plain data (a schema model, a list of
   operations, a plan), not shared state.
4. **Engine-specific code in one place.** Everything that knows PostgreSQL
   (its SQL grammar, its catalogs, its locking behavior) lives under
   `internal/postgres/`. Supporting another database means adding a sibling
   directory, not editing every package.
5. **No premature abstraction.** Interfaces are declared by the package that
   consumes them, when a second implementation or a real test seam needs
   them, not in advance.
6. **Secure by default.** Credentials stay out of files and output, input is
   validated strictly, and generated SQL quotes every identifier.

## Pipeline

```text
desired schema (.sql) ─► parse ──────► schema model ─┐
                                                     ├─► diff ─► plan ─► risk ─► generate ─► review ─► run
live database ─────────► introspect ─► schema model ─┘
```

| Stage | Responsibility | Package | Milestone |
|---|---|---|---|
| Parse | SQL files → schema model, without touching any database | `internal/postgres/parser` | 1 (done) |
| Model | Engine-neutral schema representation | `internal/schema` | 1 (done) |
| Introspect | Live database catalogs → schema model | `internal/postgres/introspect` | 2 (done) |
| Diff | (desired, current) → structured operations, rename detection | `internal/diff` | 3 |
| Plan | Operations → ordered plan (dependency graph, topological sort) | `internal/planner` | 4 |
| Risk | Plan → risk assessment per operation | `internal/risk` | 5 |
| Generate | Plan → SQL migration files | `internal/postgres/…` | 6 |
| Run | Apply migrations: history, checksums, locking, transactions | `internal/migration` + `internal/postgres/…` | 7 |

Package names for milestones 3 to 7 are the intended design and will be
confirmed, with their own decision records, when each milestone starts.

## Current layout (milestone 2)

```text
migra-guard/
├── cmd/migra-guard/        main: signal handling and the process exit status
├── internal/
│   ├── cli/                commands, flags, text and JSON output, exit codes
│   ├── config/             configuration loading, validation, credential masking
│   ├── logging/            log/slog setup: stderr, text or JSON, secret masking
│   ├── postgres/           connection to PostgreSQL (pgx), server version check
│   │   ├── introspect/     live database catalogs → schema model
│   │   ├── parser/         PostgreSQL DDL → schema model (pg_query + interpreter)
│   │   ├── pgtest/         throwaway databases for integration tests
│   │   └── pgtypes/        supported types and catalog codes, shared by both sides
│   ├── project/            project scaffolding ("init"), discovery of schema files
│   ├── schema/             engine-neutral schema model, source positions, issues
│   └── version/            build information (ldflags, VCS metadata)
├── examples/basic/         example project, validated in CI
├── docker-compose.yml      PostgreSQL for integration tests
├── docs/                   documentation and decision records
├── .github/                CI workflow and Dependabot
├── .golangci.yml           linter configuration
└── Makefile                development tasks
```

### Dependency rules

- `cmd/migra-guard` → `internal/cli` → domain packages (`config`, `project`,
  `schema`, `postgres/parser`, `version`, `logging`; later `diff`, and so
  on).
- `internal/schema` depends on nothing else in the project; engine-specific
  packages (`internal/postgres/...`) produce or consume it.
- Domain packages never import `cli`, never write to stdout or stderr and
  never exit the process. They return values and errors; `cli` renders them
  and decides the exit code.
- Domain errors are typed (`*config.ValidationError`) or wrap sentinel errors
  (`project.ErrConfigExists`); `cli` maps them to exit codes and hints.
- Every package is under `internal/`: no public Go API is promised. A `pkg/`
  directory will only appear if a stable library API becomes a goal.

## Changes from the initial proposal

The initial project specification suggested a package layout. It was adjusted
as follows ([ADR 0001](adr/0001-package-layout.md) has the details).

| Proposed | Decision | Reason |
|---|---|---|
| `schema/parser.go` and `parser/{sql,postgres,ast}` | Parsing only in `internal/postgres/parser`; `schema` holds the neutral model | Parsing is engine-specific and had two owners. A custom AST package would duplicate the AST pg_query already provides. |
| PostgreSQL code in `parser/postgres`, `database/postgres`, `generator/postgres.go`, `validation/postgres.go` | Grouped under `internal/postgres/` | A second engine becomes a new directory instead of edits in four packages. |
| `database/` with a generic connection and introspection API | None until a second engine exists | An interface shaped by a single implementation is almost always wrong. |
| `validation/` package | Validation stays with each domain (`config`, `schema`, `migration`); the `validate` command orchestrates | Validation rules belong next to the data they check. |
| `generator/{generator,postgres,up,down}.go` | One generator per engine, split into files as it grows | File boundaries follow the code, not a template. |
| `logger/` | `logging/`, a thin `log/slog` setup | The standard library covers structured logging; packages receive a `*slog.Logger`. |
| `pkg/` | Omitted | No public API is promised yet. |
| `examples/`, `test/`, `scripts/`, `docker-compose.yml` | Added with the milestones that need them | No empty directories. Unit test fixtures live in `testdata/` next to their package, as is conventional in Go. |
| — | New `project/` package | `init` scaffolding; later, the discovery of schema and migration files. |
| — | New `config` command | Validates the configuration and shows the resolved settings without touching the database: a CI check and a debugging aid. |
| `output` section in the configuration file | `--json`, `--color` and `NO_COLOR` instead | Output format is a per-invocation choice: a committed `format: json` would switch every developer to JSON ([ADR 0004](adr/0004-cli-output-and-exit-codes.md)). |
| `risk`, `execution` and `renames` configuration sections | Deferred to milestones 5, 7 and 3 | Their semantics belong to the engines that implement them ([ADR 0003](adr/0003-configuration.md)). |
| Exit codes 2 = validation, 3 = dangerous changes, 4 = execution, 5 = configuration | 2 = usage, 3 = configuration, 4 = validation, 5 = blocked, 6 = execution | A distinct usage code, following the Go and POSIX convention ([ADR 0004](adr/0004-cli-output-and-exit-codes.md)). |

## Cross-cutting concerns

### Output and logging

stdout carries command results only: text for people, or exactly one JSON
document with `--json`. stderr carries error messages and logs. JSON is never
colored. Logs use `log/slog`: warnings and errors by default, debug records
with `--verbose`, errors only with `--quiet`, as text or JSON
(`--log-format`).

### Errors and exit codes

Each command implementation is wrapped so that every error it returns carries
an exit code. Errors without one can only come from cobra parsing the command
line, so they are reported as usage errors (exit code 2). With `--json`, a
failure also writes an error document to stdout. See
[docs/cli.md](cli.md).

### Configuration

Loading is a fixed pipeline: read (at most 1 MiB) → parse into a YAML node
tree → structural check (unknown settings, value kinds, line numbers) →
decode → defaults → environment variable expansion → path resolution → value
validation. Every problem is collected and reported together, with its line.
See [docs/configuration.md](configuration.md).

### Credentials

Database credentials come from the environment. Every printing path of the
configuration masks them, and error messages never quote connection strings.
See [docs/security.md](security.md).

### Cancellation

`main` cancels the command context on SIGINT and SIGTERM. Long-running work
(database calls, lock acquisition) will observe the context so it can stop
cleanly. An interrupted command exits with status 130.

## Decision records

- [ADR 0001: Package layout and engine boundaries](adr/0001-package-layout.md)
- [ADR 0002: SQL parser](adr/0002-sql-parser.md)
- [ADR 0003: Configuration format and loading](adr/0003-configuration.md)
- [ADR 0004: CLI output contract and exit codes](adr/0004-cli-output-and-exit-codes.md)
- [ADR 0005: Interpreting the desired schema](adr/0005-schema-interpretation.md)
- [ADR 0006: Reading the current schema](adr/0006-introspection.md)
