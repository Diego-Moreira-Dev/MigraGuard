# Changelog

All notable changes to this project are documented in this file. The format
follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and the
project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- `inspect` command: reads the current schema of a PostgreSQL 14 to 18
  database from the system catalogs, in one read-only transaction, into the
  same model as `validate`. Objects not supported yet (views, enums,
  functions, triggers, extensions, ...) are reported as warnings.
  Connection errors never show the password.
- Integration tests against real PostgreSQL servers (`make db-up`,
  `make test-integration`, `docker-compose.yml`), run in CI on PostgreSQL 14,
  17 and 18.
- `validate` command: interprets the desired schema, written in PostgreSQL
  DDL, without connecting to any database. Files are read in path order and
  interpreted the way PostgreSQL would run them on an empty database: its
  parser (pg_query), its rules and the names it gives to unnamed
  constraints, indexes and sequences. Problems are reported with file, line
  and column (exit status 4); suspicious definitions produce warnings.
  `--json` prints the normalized schema model.
- Supported DDL: `CREATE SCHEMA`, `CREATE TABLE` (common column types,
  serial and identity columns, defaults, stored generated columns, primary
  key, unique, check and foreign key constraints), `CREATE INDEX` and
  `ALTER TABLE ... ADD CONSTRAINT`. Anything else is reported as an error.
- Example project in `examples/basic`.
- `migra-guard` command-line interface with the `init`, `config` and
  `version` commands, the global `--config`, `--json`, `--color`,
  `--verbose`, `--quiet` and `--log-format` flags, and documented exit codes.
- YAML configuration (`migra-guard.yaml`, format version 1): strict
  validation with line-accurate messages, `${VAR}` environment variable
  interpolation in `database.url`, and paths resolved relative to the
  configuration file.
- Masking of database credentials in all output and logs.
- Structured logging to stderr, as text or JSON.
- Makefile, golangci-lint configuration, GitHub Actions CI and Dependabot
  configuration.
- Architecture documentation and architecture decision records.
