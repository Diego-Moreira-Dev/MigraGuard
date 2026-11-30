# Configuration reference

MigraGuard reads a YAML file, `migra-guard.yaml` by default, which
`migra-guard init` creates. The design is explained in
[ADR 0003](adr/0003-configuration.md).

## Selecting the file

1. `--config <path>` (or `-c <path>`)
2. the `MIGRAGUARD_CONFIG` environment variable
3. `migra-guard.yaml` in the current directory

Parent directories are not searched.

## Example

```yaml
version: 1

database:
  driver: postgres
  url: ${MIGRAGUARD_DATABASE_URL}

schema:
  path: ./schema
  file_pattern: "*.sql"
  exclude:
    - "*.example.sql"

migrations:
  directory: ./migrations
  table: migra_guard.migrations
```

Only `version` is required. `version: 1` alone is a valid file that uses
every default.

## Settings

| Setting | Default | Description |
|---|---|---|
| `version` | *required* | Configuration format version. Must be `1`. |
| `database.driver` | `postgres` | Database engine. Only `postgres` is supported. |
| `database.url` | *unset* | Connection string of the target database: a `postgres://` or `postgresql://` URL, or a libpq keyword/value string (`host=localhost dbname=app`). Supports `${VAR}` references. |
| `schema.path` | `./schema` | The desired schema: a `.sql` file or a directory of `.sql` files. |
| `schema.file_pattern` | `*.sql` | When `schema.path` is a directory, only files whose name matches this pattern are read. |
| `schema.exclude` | `[]` | Name patterns of files to skip. |
| `migrations.directory` | `./migrations` | Directory holding the versioned migration files. |
| `migrations.table` | `migra_guard.migrations` | Schema-qualified table that records the applied migrations. |

In a directory, files are read recursively, in the byte order of their
relative path; hidden files and directories are skipped. See
[schema-format.md](schema-format.md). How the migrations directory and table
are used is defined by milestone 7.

## Paths

Relative paths are resolved against the directory that contains the
configuration file, not the current directory. `migra-guard config` prints
the resolved absolute paths.

`schema.path` and `migrations.directory` must not overlap, so that migration
files are never read as part of the desired schema, or the reverse.

## Patterns

`schema.file_pattern` and the `schema.exclude` entries match file names only,
so they cannot contain `/` or `\`. Syntax: `*` matches any sequence of
characters, `?` one character, `[abc]` and `[a-z]` character classes.

## Environment variables

`database.url` may reference environment variables:

```yaml
database:
  url: ${MIGRAGUARD_DATABASE_URL}
  # or, assembled from parts:
  # url: postgres://app:${DB_PASSWORD}@db.internal:5432/app?sslmode=verify-full
```

- `${NAME}` is replaced with the value of `NAME`. Names contain letters,
  digits and underscores and do not start with a digit.
- `$$` is a literal `$`. Any other `$` is kept as is.
- Values are inserted literally; a `${...}` inside a value is not expanded.
- If a referenced variable is not set, the URL is treated as unset, never as
  partially expanded. `migra-guard config` names the missing variable.
- References in any other setting are rejected.

A password written directly in `database.url` produces a warning: keep
credentials in the environment.

## Validation

Loading fails, with exit status 3, if the file:

- is missing, empty, larger than 1 MiB, or holds several YAML documents;
- contains an unknown setting (the message lists the valid ones), a value of
  the wrong kind (a list where a single value is expected, ...) or a YAML
  alias;
- has a missing or unsupported `version`;
- names an unsupported `database.driver`;
- has a `database.url` that is not a `postgres://`/`postgresql://` URL or a
  keyword/value string, or a malformed `${...}` reference;
- has an empty or malformed pattern, or one that contains a path separator;
- has a `migrations.table` that is not `schema.table`, where both parts are
  lowercase letters, digits and underscores, start with a letter or an
  underscore, and are at most 63 bytes long (PostgreSQL's limit). A
  qualified name is required because an unqualified one would depend on the
  connecting role's `search_path`;
- has overlapping `schema.path` and `migrations.directory`.

Every problem is reported in one run, with its line and setting:

```text
Error: invalid configuration file /home/you/app/migra-guard.yaml:
  - line 3: database.driver: unsupported driver "mysql" (supported: postgres)
  - line 6: schema.file_patern: unknown setting; valid settings in schema: path, file_pattern, exclude
```

Error messages never quote the database URL, which may contain credentials.

## Planned settings

Settings for the risk policy (milestone 5), migration execution such as
timeouts and transactions (milestone 7), and explicit renames (milestone 3)
will be added by those milestones. They are rejected until then, so that no
setting is accepted without effect.
