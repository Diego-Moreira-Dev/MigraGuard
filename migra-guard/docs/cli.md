# CLI reference

```text
migra-guard [global flags] <command> [flags]
```

Every command prints detailed help with `--help`, for example
`migra-guard init --help`.

## Global flags

| Flag | Default | Description |
|---|---|---|
| `-c`, `--config <path>` | `migra-guard.yaml` | Configuration file. Overrides `MIGRAGUARD_CONFIG`. |
| `--json` | off | Write results to stdout as JSON. |
| `--color auto\|always\|never` | `auto` | Colorize output. `auto` colors terminals only and honors `NO_COLOR` and `TERM=dumb`. |
| `-v`, `--verbose` | off | Write debug logs to stderr. |
| `-q`, `--quiet` | off | Write only results and errors. Cannot be combined with `--verbose`. |
| `--log-format text\|json` | `text` | Format of the logs on stderr. |
| `--version` | | Print the version. |
| `-h`, `--help` | | Print help. |

## Commands

### `init`

Creates a project: the configuration file (`migra-guard.yaml`, or the file
given with `--config`), and the `schema/` and `migrations/` directories next
to it, each with a `.gitkeep` file so that version control keeps them.

- Existing directories and their content are left untouched.
- An existing configuration file is never replaced unless `--force` is
  given. The replacement is atomic and keeps the file's permissions.
- All preconditions are checked before anything is written: a refused `init`
  changes nothing.

```console
$ migra-guard init
$ migra-guard init --config database/migra-guard.yaml
$ migra-guard --json init
```

With `--json`, the result is
`{"directory": "...", "config_file": "...", "entries": [{"path": "schema/", "action": "created"}, ...]}`,
where `action` is `created`, `overwritten` or `kept`.

### `config`

Loads the configuration file, reports every problem in it and prints the
resolved settings: defaults applied, environment variables expanded, paths
made absolute. Passwords are always masked. The command does not connect to
the database, and it exits with status 3 when the file is missing or invalid,
which makes it usable as a CI check.

```console
$ migra-guard config
$ migra-guard config --json
```

The JSON document contains `file`, `version`, `database` (`driver`, the
masked `url` and, when variables are missing, `unresolved_env`), `schema`,
`migrations` and `warnings`.

### `validate`

Validates the configuration file and the desired schema, without connecting
to any database. The schema files are interpreted the way PostgreSQL would
run them on an empty database ([schema-format.md](schema-format.md)), and
every problem is reported with its file, line and column.

```console
$ migra-guard validate
$ migra-guard validate --json
```

The text output lists the files and the tables found, then warnings. With
`--json`, the document contains `config`, `files`, `warnings` and `schema`,
the complete normalized model. The exit status is 0 when the schema is valid
(warnings do not fail), 3 for an invalid configuration and 4 for an invalid
schema, a missing schema path or no schema files.

### `inspect`

Connects to the database of the configuration (`database.url`) and reads its
current schema from the system catalogs, in one read-only transaction: it
cannot modify the database ([postgresql.md](postgresql.md)). Objects
MigraGuard does not support yet are reported as warnings.

```console
$ migra-guard inspect
Database: postgres://app:xxxxx@localhost:5432/app (PostgreSQL 17.12)

  general.site     3 columns  primary key
  user.department  3 columns  primary key, 1 foreign key

Warnings:
  ! view general.active_sites is not supported yet and is ignored

Read 2 schemas, 2 tables, 0 indexes.
```

With `--json`, the document contains `database` (credentials masked),
`server_version`, `warnings` and `schema`, in the same format as
`validate --json`. The exit status is 3 when the configuration has no
database URL and 1 when the database cannot be reached or read; connection
errors never show the password.

### `version`

Prints the version, commit, commit date, Go version and platform.
`--json` prints the same fields as a JSON object.

### `completion`

Generates a shell completion script: `migra-guard completion bash|zsh|fish|powershell`.
Run `migra-guard completion <shell> --help` for installation instructions.

## Output

- **stdout** carries results: text, or exactly one JSON document with
  `--json`. JSON is never colored.
- **stderr** carries error messages and logs.
- `--quiet` suppresses informational text (such as the summary of `init`);
  results and errors are still written.

When a command fails, stderr shows the error and, when useful, a hint:

```text
Error: configuration file migra-guard.yaml not found
Hint: run 'migra-guard init' to create one, or select a file with --config
```

With `--json`, stdout also receives an error document:

```json
{
  "error": {
    "kind": "config",
    "exit_code": 3,
    "message": "invalid configuration file /home/you/app/migra-guard.yaml",
    "issues": [
      {"field": "database.driver", "line": 3, "message": "unsupported driver \"mysql\" (supported: postgres)"}
    ]
  }
}
```

`kind` is one of `error`, `usage`, `config`, `validation`, `blocked`,
`execution` or `interrupted`. `hint` and `issues` are present when
applicable. Each issue has a `message` and, when known, `file`, `line`,
`column` (schema issues) and `field` (configuration issues). An unknown command is detected before the flags are parsed, so it
is reported without a JSON document.

The JSON formats may still change before v1.0.0; such changes will be noted
in the changelog.

## Exit codes

The exit codes are a stable contract
([ADR 0004](adr/0004-cli-output-and-exit-codes.md)).

| Code | Meaning |
|---|---|
| 0 | Success |
| 1 | General error, such as an I/O failure, an unreachable database or a refused operation (`init` without `--force` over an existing file) |
| 2 | Invalid command line: unknown command or flag, invalid flag value, unexpected arguments |
| 3 | Missing or invalid configuration file |
| 4 | Invalid desired schema, missing schema path or no schema files (`validate`) |
| 5 | Changes blocked by the risk policy (reserved for milestone 5) |
| 6 | Migration execution failed (reserved for milestone 7) |
| 130 | Interrupted by SIGINT or SIGTERM |

## Environment variables

| Variable | Effect |
|---|---|
| `MIGRAGUARD_CONFIG` | Configuration file, when `--config` is not given. |
| `MIGRAGUARD_DATABASE_URL` | Not read directly: the configuration file generated by `init` references it with `url: ${MIGRAGUARD_DATABASE_URL}`. |
| `PGPASSWORD`, `PGPASSFILE`, `PGSERVICEFILE`, ... | libpq variables and files, honored by the driver when the URL does not set the corresponding value. |
| `NO_COLOR` | Disables colors in `auto` mode when set to a non-empty value. |
| `TERM` | `dumb` disables colors in `auto` mode. |
