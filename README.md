# MigraGuard

**Understand your database changes before they happen.**

MigraGuard is a standalone database schema migration, diffing, planning and
risk analysis CLI. You declare the desired state of your database in plain
SQL; MigraGuard compares it with a live database, plans the changes,
classifies their operational risk and generates migrations for human review.

Its guiding rule: **never silently destroy data or make an ambiguous schema
change without clearly communicating the risk.**

> [!IMPORTANT]
> **Early development: milestone 2 of 9.** MigraGuard validates the desired
> schema and reads the current schema of a database. Diffing, planning, risk
> analysis and migration execution are **not implemented yet**; see the
> [roadmap](#roadmap).

## The problem

- Migrations are written by hand and drift from the schema the application expects.
- Development, staging and production schemas diverge without anyone noticing.
- A destructive change (`DROP COLUMN`, a type change that rewrites a table) slips through review.
- Nobody knows whether a migration will lock a busy table until it runs.
- Schema tooling is often tied to one ORM or one programming language.

## How MigraGuard works

```text
desired schema (.sql) ─► parser ─────────► schema model ─┐
                                                         ├─► diff ─► plan ─► risk analysis ─► SQL ─► review ─► apply
live database ─────────► introspection ──► schema model ─┘
```

- **Declarative.** The desired schema is a set of SQL files: the source of truth.
- **Static analysis.** SQL is parsed with PostgreSQL's own parser (through
  [pg_query_go](https://github.com/pganalyze/pg_query_go)). The desired schema
  is never executed against your database to find out what it means.
- **Independent.** One self-contained binary, no runtime, no ORM. Teams using
  Knex, TypeORM or Prisma can keep running migrations with their tool and use
  MigraGuard to generate, review and verify them as SQL.
- **Conservative.** Every change gets a risk level (SAFE, LOW, MEDIUM, HIGH,
  CRITICAL). Destructive and ambiguous changes are shown explicitly and
  blocked by default; renames are never guessed.
- **Deterministic and auditable.** The same inputs always produce the same
  plan and SQL, and applied migrations are checksummed.

These are design commitments. The [features](#features) table shows what is
implemented today; [docs/architecture.md](docs/architecture.md) explains the
design.

## Features

| Feature | Status |
|---|---|
| `init`, `config` and `version` commands, JSON output, stable exit codes | Available |
| YAML configuration: strict validation, line-accurate errors, `${VAR}` interpolation | Available |
| Credential masking in all output and logs | Available |
| Desired schema interpretation and validation (`validate`): PostgreSQL's parser, PostgreSQL's rules and implicit names, errors with file, line and column | Available |
| PostgreSQL introspection (`inspect`): read-only, the same model as `validate`, warnings for unsupported objects; PostgreSQL 14 to 18 | Available |
| Schema diff with conservative rename detection (`diff`) | Milestone 3 |
| Dependency-aware migration planning (`plan`) | Milestone 4 |
| Rule-based risk engine | Milestone 5 |
| Migration file generation (`generate`) | Milestone 6 |
| Migration runner with history, checksums, locking and dry run (`apply`, `status`, `history`) | Milestone 7 |

## Installation

Prebuilt binaries for Linux, macOS and Windows will be published with the
first release (v0.1.0). Until then, build from source with Go 1.27 or later
and a C compiler (GCC or Clang; MinGW-w64 on Windows):

```sh
git clone https://github.com/migraguard/migra-guard.git
cd migra-guard
make build    # produces bin/migra-guard
```

## Quick start

Create a project:

```console
$ migra-guard init
Initialized MigraGuard project in /home/you/app

  created      migra-guard.yaml
  created      schema/
  created      migrations/

Next steps:
  1. Store the URL of your database in the MIGRAGUARD_DATABASE_URL
     environment variable, for example:
       export MIGRAGUARD_DATABASE_URL='postgres://user:password@localhost:5432/app'
  2. Describe the desired schema in .sql files in the schema directory.
  3. Check the configuration: migra-guard config
```

Check the configuration. Credentials are always masked:

```console
$ export MIGRAGUARD_DATABASE_URL='postgres://app:s3cret@localhost:5432/app?sslmode=disable'
$ migra-guard config
Configuration file: /home/you/app/migra-guard.yaml

version:         1
database:
  driver:        postgres
  url:           postgres://app:xxxxx@localhost:5432/app?sslmode=disable
schema:
  path:          /home/you/app/schema
  file_pattern:  *.sql
  exclude:       (none)
migrations:
  directory:     /home/you/app/migrations
  table:         migra_guard.migrations

The configuration is valid.
```

Configuration mistakes are reported all at once, with their line, and exit
with status 3:

```console
$ migra-guard config
Error: invalid configuration file /home/you/app/migra-guard.yaml:
  - line 3: database.driver: unsupported driver "mysql" (supported: postgres)
  - line 6: schema.file_patern: unknown setting; valid settings in schema: path, file_pattern, exclude
  - line 8: migrations.table: "History" must be a schema-qualified table name, such as "migra_guard.migrations"
```

Write the desired schema in `schema/` and validate it. The files are
interpreted the way PostgreSQL would run them on an empty database, without
connecting to any:

```console
$ migra-guard validate
Schema: /home/you/app/schema (2 files)

  general.site     3 columns  primary key
  user.department  3 columns  primary key, 1 foreign key
  user.user        7 columns  primary key, 1 unique constraint, 1 foreign key, 1 index

The desired schema is valid: 2 schemas, 3 tables, 1 index.
```

Problems are reported with their file, line and column, and exit with
status 4:

```console
$ migra-guard validate
Error: invalid schema:
  - schema/002_b.sql:2:13: foreign key from public.b(a_id) to public.a(id) cannot be implemented: types text and integer are incompatible
  - schema/002_b.sql:3:5: type real is not supported (supported types: ...)
```

Read the current schema of a database (read-only; safe in production):

```console
$ migra-guard inspect
Database: postgres://app:xxxxx@localhost:5432/app (PostgreSQL 17.12)

  general.site     3 columns  primary key
  ...
Read 2 schemas, 3 tables, 1 index.
```

[examples/basic](examples/basic) is a complete project. See the
[desired schema format](docs/schema-format.md) for what the files may contain.

## Configuration

`migra-guard init` writes a documented `migra-guard.yaml`:

```yaml
version: 1

database:
  driver: postgres
  url: ${MIGRAGUARD_DATABASE_URL}   # credentials stay in the environment

schema:
  path: ./schema                    # a .sql file or a directory of .sql files
  file_pattern: "*.sql"
  exclude: []

migrations:
  directory: ./migrations
  table: migra_guard.migrations
```

Relative paths are resolved against the directory of the configuration file.
See the [configuration reference](docs/configuration.md).

## Commands

| Command | Description |
|---|---|
| `migra-guard init` | Create `migra-guard.yaml`, `schema/` and `migrations/` |
| `migra-guard config` | Validate the configuration file and print the resolved settings |
| `migra-guard validate` | Validate the configuration and the desired schema |
| `migra-guard inspect` | Read the current schema of the database |
| `migra-guard version` | Print version and build information |
| `migra-guard completion <shell>` | Generate a completion script for bash, zsh, fish or PowerShell |

Global flags: `--config`/`-c`, `--json`, `--color auto|always|never`,
`--verbose`/`-v`, `--quiet`/`-q`, `--log-format text|json`. Results go to
stdout, and with `--json` stdout carries a single JSON document. Errors and
logs go to stderr.

| Exit code | Meaning |
|---|---|
| 0 | Success |
| 1 | General error |
| 2 | Invalid command line |
| 3 | Missing or invalid configuration file |
| 4 | Invalid desired schema |
| 5 | Changes blocked by the risk policy (reserved for milestone 5) |
| 6 | Migration execution error (reserved for milestone 7) |
| 130 | Interrupted (SIGINT or SIGTERM) |

See the [CLI reference](docs/cli.md).

## Risk classification (planned)

From milestone 5 on, every planned operation is classified by a rule-based
risk engine. The levels estimate operational risk; they are not a guarantee.

| Level | Typical operations |
|---|---|
| SAFE | Add a nullable column |
| LOW | Create a table |
| MEDIUM | Create or drop an index, rename a column |
| HIGH | Drop a column, add `NOT NULL` without a default, change a column type |
| CRITICAL | Drop a table or a schema |

Operations above the configured threshold will be blocked unless explicitly
approved.

## Limitations

- This version cannot compare schemas or generate or apply migrations.
- PostgreSQL 14 to 18 is supported ([PostgreSQL support](docs/postgresql.md)).
- The desired schema supports schemas, tables, columns of the common types,
  primary keys, unique, check and foreign key constraints, and indexes.
  Views, sequences, enums and other types, extensions and functions are not
  supported yet and are reported as errors.
- PostgreSQL is the only database planned for the first release; the
  architecture keeps the engine-specific code separate so that others can be
  added later.
- Building from source requires a C compiler: the PostgreSQL parser is C
  code compiled through cgo (see [ADR 0002](docs/adr/0002-sql-parser.md)).

## Roadmap

| Milestone | Scope | Status |
|---|---|---|
| 0 | Architecture and foundation | Done |
| 1 | Schema parser and `validate` | Done |
| 2 | PostgreSQL introspection and `inspect` | Done |
| 3 | Diff engine and `diff` | Next |
| 4 | Planner and `plan` | Planned |
| 5 | Risk engine | Planned |
| 6 | SQL generator and `generate` | Planned |
| 7 | Migration runner: `apply`, `status`, `history` | Planned |
| 8 | Hardening: security, performance, integration tests | Planned |
| 9 | v0.1.0: binaries and first public release | Planned |

Later: other databases, Knex-format output, online migration strategies.

## Documentation

- [Architecture](docs/architecture.md)
- [CLI reference](docs/cli.md)
- [Configuration reference](docs/configuration.md)
- [Desired schema format](docs/schema-format.md)
- [PostgreSQL support](docs/postgresql.md)
- [Security model](docs/security.md)
- [Development setup and testing](docs/development.md)
- [Architecture decision records](docs/adr/)

## Contributing

See [docs/development.md](docs/development.md) for the development setup,
the checks every change must pass (`make check`) and the testing strategy.

## License

Not chosen yet. A license will be added before the first release.
