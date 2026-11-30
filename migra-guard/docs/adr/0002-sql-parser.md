# ADR 0002: SQL parser

- Status: Accepted (the dependency is added in milestone 1)
- Date: 2026-11-30

## Context

The desired schema is written in PostgreSQL DDL and must be interpreted
without executing it against the target database. Regular expressions cannot
parse SQL reliably. The parser must accept real-world PostgreSQL DDL exactly
as the server does, work with the current Go release and fit in a CLI that
is started many times, in terminals and in CI.

## Options evaluated

Facts were checked on 2026-11-30 against the module sources, and the
measurements were taken on Go 1.27.4 and GCC 16.2.1 (Fedora 45, x86-64). The
measurements come from a test program parsing a 5-statement DDL script.

| | pg_query_go v6.2.5 | wasilibs/go-pgquery | CockroachDB-derived parsers |
|---|---|---|---|
| Parser | libpg_query 17-6.2.5: the PostgreSQL 17 parser, in C, through cgo | The same libpg_query compiled to WebAssembly, run by wazero (pure Go) | CockroachDB's grammar ported to Go |
| Fidelity to PostgreSQL | Exact | Exact | Different dialect |
| License | BSD-3-Clause (+ PostgreSQL License) | MIT | Apache-2.0 |
| Maintenance | pganalyze; v6.2.5 released 2026-09-30 with security fixes | Individual maintainers; pseudo-versions only, no tagged release | Standalone extractions unmaintained |
| cgo / C compiler | Required | Not required | Not required |
| Cold build | 29 s (74 C files, then cached) | 10 s | n/a |
| Binary size | 8.2 MB | 12.6 MB | n/a |
| First parse in a process | 3.6 ms | 1.26 s (compiles the Wasm module) | n/a |
| Steady-state parse | 146 µs | 416 µs | n/a |
| Process wall time / peak RSS | 0.03 s / 15 MB | 1.34 s / 291 MB | n/a |
| Windows | Supported (changelog: "Add support for running on Windows") | Supported | n/a |

Two more approaches were considered:

- **A hand-written or regex-based parser.** Rejected: it cannot match
  PostgreSQL's grammar, and the specification forbids it.
- **Executing the desired schema in a disposable "shadow" database** and
  introspecting the result, as Atlas does with its dev database. This gives
  the highest fidelity, because PostgreSQL itself interprets the DDL, but it
  needs a running server for every operation, so it cannot be the default. It
  remains a candidate for an optional, explicitly isolated verification mode.

## Decision

Use **pg_query_go v6** (cgo).

- It runs the real PostgreSQL parser, maintained by a company that tracks
  PostgreSQL major versions and ships security fixes.
- The WebAssembly alternative costs more than a second and almost 300 MB of
  memory on every invocation, which is not acceptable for a CLI.
- Only `internal/postgres/parser` imports pg_query. go-pgquery returns the
  same AST types, so replacing the cgo build with the Wasm one remains a
  contained change if cgo ever becomes a burden. Its error type differs:
  `*pgerror.Error` instead of `*parser.Error`.

## Consequences

- **cgo becomes mandatory in milestone 1.** Building requires a C compiler
  (GCC or Clang; MinGW-w64 on Windows), and `CGO_ENABLED=0` builds stop
  working. The CI cross-compilation job, which uses `CGO_ENABLED=0` today,
  must change in milestone 1.
- **Releases need C cross-compilation** for the five targets (milestone 9):
  options are `zig cc`, the goreleaser-cross image or native runners per
  operating system. Linux binaries must be linked statically, or against an
  old glibc, to keep "no runtime needed" true.
- **Static parsing is not semantic analysis.** The parser returns the syntax
  tree before PostgreSQL's analyzer runs, so normalization must reproduce
  the analyzer's work:
  - `SERIAL` arrives as the type name `serial` (verified), not as `integer`
    plus an owned sequence, a `nextval(...)` default and `NOT NULL`, which is
    what introspection will report.
  - `VARCHAR(30)` arrives as `pg_catalog.varchar` with type modifier 30
    (verified).
  - The default and `CHECK` expressions stored by PostgreSQL carry implicit
    casts (`(0)::numeric`), so comparing them with the desired expressions
    needs expression normalization (milestone 3), possibly checked against an
    optional shadow database.
- **Grammar version.** The grammar is PostgreSQL 17's. DDL syntax introduced
  later fails to parse until pg_query_go is upgraded.
