# Security model

MigraGuard handles database credentials, reads configuration and schema files
that may come from untrusted pull requests in CI, and, in later milestones,
generates and executes DDL. This document lists the guarantees implemented
today and the commitments for later milestones, clearly separated.

## Implemented

### Credentials stay out of files and output

- The configuration file references credentials through environment
  variables (`url: ${MIGRAGUARD_DATABASE_URL}`), and `init` generates it that
  way. A password written directly in the file produces a warning.
- Connection strings are masked wherever a configuration can be printed:
  `fmt` (`%v`, `%+v`, `%#v`), `log/slog`, JSON and YAML encoding all go
  through the same redaction. Both URL and keyword/value
  (`host=... password=...`) forms are understood, `password` and
  `sslpassword` parameters included. A string that cannot be parsed is
  masked entirely.
- Error messages never quote a connection string or an interpolated value;
  malformed references are located by position only.
- As a safety net, the logger masks attributes named like secrets
  (`password`, `token`, `dsn`, ...).
- Redaction is fuzz-tested: the property "for any password, the masked
  output is exactly the expected string" is checked in both forms. Fuzzing
  found that detecting the URL form by looking for `://` anywhere let a
  crafted keyword/value password be returned unmasked. Detection now follows
  libpq and pgx (a `postgres://` or `postgresql://` prefix), and the input is
  kept as a regression test.

### The desired schema is never executed

The schema files are parsed with PostgreSQL's parser and interpreted in
memory ([ADR 0005](adr/0005-schema-interpretation.md)); `validate` does not
connect to any database. Files containing a NUL byte, which the C parser
would silently truncate at, or invalid UTF-8 are rejected, and so is any
syntax the interpreter does not handle explicitly.

### Reading a database is read-only

`inspect` reads the catalogs in a `READ ONLY` transaction, so PostgreSQL
itself refuses any write, with statement and lock timeouts; its session
settings end with the transaction. The catalog queries take no parameters
and no user input. Connection errors name the user and database, never the
password, and an unparsable URL produces a fixed message rather than the
driver's, whose password redaction is best effort. Prefer
`sslmode=verify-full` in production URLs: the driver's default, `prefer`,
does not authenticate the server.

### Strict and safe configuration loading

- Environment variables are expanded in the decoded value, never in the raw
  file, so a variable's content cannot inject YAML. Expanded values are not
  expanded again.
- Unknown settings and malformed values are errors, never ignored.
- Files are limited to 1 MiB and one YAML document, and YAML aliases are
  rejected in settings.
- The migration history table must be schema-qualified and use plain
  lowercase identifiers, so that its location does not depend on a role's
  `search_path`.

### Safe file system changes

- `init` never replaces an existing configuration file without `--force`.
  The replacement is atomic, and new files are created exclusively
  (`O_EXCL`), so a concurrently created file is never overwritten.
- All preconditions are checked before anything is written.

### Supply chain

- Third-party modules linked into the binary: cobra, pflag,
  go.yaml.in/yaml/v3, pg_query_go (with the PostgreSQL parser's C code),
  google.golang.org/protobuf, pgx and its dependencies (pgpassfile,
  pgservicefile, golang.org/x/text), plus mousetrap on Windows (checked with
  `go version -m`).
- CI runs `go mod verify`, `govulncheck` and gosec (through golangci-lint).
- GitHub Actions are pinned to commit SHAs and updated by Dependabot. The
  workflow has read-only permissions, and checkout does not persist
  credentials.

## Planned

| Commitment | Milestone |
|---|---|
| Every identifier in generated SQL is validated and quoted; values are never interpolated | 6 |
| Destructive operations are shown explicitly and blocked by default; renames are never guessed | 3, 5 |
| No migration runs without an explicit `apply`; dangerous ones require explicit approval | 5, 7 |
| `--dry-run` changes nothing in the database, enforced by tests | 7 |
| Concurrent runs are prevented with PostgreSQL advisory locks | 7 |
| Checksums detect migrations modified after they were applied | 7 |
| Production safeguards based on explicit configuration, not on environment names | 7 |

## Reporting a vulnerability

A private reporting channel will be published with the repository, before
the first release. Until then, do not disclose vulnerabilities in public
issues.
