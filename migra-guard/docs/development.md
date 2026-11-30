# Development

## Prerequisites

- Go 1.27 or later. `go.mod` sets `go 1.27.0` as the minimum and suggests
  `toolchain go1.27.4`, the version CI uses.
- `make` and `git`.
- A C compiler (GCC or Clang; MinGW-w64 on Windows) and cgo enabled
  (`CGO_ENABLED=1`, the default when a compiler is found): the PostgreSQL
  parser is C code ([ADR 0002](adr/0002-sql-parser.md)). The first build
  compiles it in about 30 seconds; later builds use the cache.
- Docker or Podman, for the integration tests against a real PostgreSQL.

golangci-lint and govulncheck need no installation: the Makefile runs pinned
versions with `go run`. The first run compiles them, which takes a few
minutes. To use installed binaries instead, run for example
`make lint GOLANGCI_LINT=golangci-lint`.

## Tasks

```sh
make help        # list the targets
make build       # bin/migra-guard, with version information from git
make test        # tests with the race detector
make cover       # tests with coverage (coverage.out)
make fuzz        # fuzz the credential masking (FUZZTIME=1m)
make fmt         # format the code
make lint        # golangci-lint
make vuln        # govulncheck
make check       # everything CI checks: formatting, modules, vet, lint, tests, vulnerabilities

make db-up                     # start PostgreSQL 17 in a container (CONTAINER_RUNTIME=podman, POSTGRES_VERSION=18)
make test-integration          # unit and integration tests against it
make db-down                   # stop it
```

`docker compose up -d --wait` starts the same server from
`docker-compose.yml`.

Run `make check` before opening a pull request.

## Code organization

See [architecture.md](architecture.md). In short: `cmd/migra-guard` is a thin
`main`; `internal/cli` handles commands, output and exit codes; domain
packages return values and errors and never print or exit.

## Conventions

- Errors are wrapped with `%w` and context ("reading configuration: ...").
  Domain packages expose typed errors or sentinel errors; `cli` maps them to
  exit codes.
- Secrets never appear in errors, logs or output. Types that hold
  credentials redact themselves (`String`, `GoString`, `LogValue`,
  `MarshalJSON`, `MarshalYAML`).
- Every exported identifier is documented (the linter enforces it).
- `//nolint` directives name the linter and give a reason.
- Code, comments, documentation and messages are in English.
- No placeholder code: no empty packages, no `TODO` instead of an
  implementation.

## Testing

| Kind | Where | What it covers |
|---|---|---|
| Unit tests | `*_test.go` next to the code; fixtures in `testdata/` | Each package's behavior, table-driven, including error paths |
| CLI tests | `internal/cli` | The complete command tree in-process, through `cli.Execute` with an injected environment and buffers: output, JSON documents, exit codes, colors |
| Process tests | `cmd/migra-guard` | The real binary: the test binary re-executes itself as `migra-guard` to check process exit statuses and the separation of stdout and stderr |
| Golden tests | `internal/postgres/parser/testdata/golden` | Each `.sql` file is interpreted and the model, as JSON, compared with the `.json` file next to it. After an intended change, run `go test ./internal/postgres/parser -run TestGolden -update` and review the diff |
| Error cases | `internal/postgres/parser/testdata/errors.sql` | Each case gives SQL, the expected errors with their line and column, and whether PostgreSQL rejects the SQL too or MigraGuard is stricter, with the reason |
| Fuzz tests | `internal/config` (`make fuzz`) | Credential masking for arbitrary passwords. Inputs that once failed are kept in `testdata/fuzz/` and run by `go test` |
| Benchmarks | `internal/postgres/parser` | `go test ./internal/postgres/parser -run '^$' -bench .` interprets a 200-table schema |
| Integration tests | `*_integration_test.go`, build tag `integration` | Against a real PostgreSQL given by `MIGRAGUARD_TEST_DATABASE_URL`; each test gets its own throwaway database (`internal/postgres/pgtest`). They check that introspecting each golden schema yields the model the parser predicted, run every interpreter error case on PostgreSQL, report unsupported objects, keep credentials out of connection errors, and compare `inspect` with `validate` end to end. Without the variable they fail rather than skip |

Tests must not depend on the developer's environment: CLI tests inject
environment variables instead of reading the real ones, and every file is
written to `t.TempDir()`.

## Continuous integration

`.github/workflows/ci.yml` runs on pushes to `main` and on pull requests:

| Job | Checks |
|---|---|
| Format, modules, vet, lint | `gofmt -s`, `go mod tidy -diff`, `go mod verify`, `go vet`, golangci-lint (including gosec) |
| Unit tests | `go test` on Linux and macOS (with `-race`) and on Windows |
| Integration tests | `go test -race -tags integration` against PostgreSQL 14, 17 and 18 service containers |
| Build | A build with version information, plus a smoke test that validates `examples/basic` (the test job also builds natively on Linux, macOS and Windows; cross-compiling the release targets comes with milestone 9) |
| Vulnerability scan | `govulncheck` |

Tool versions are pinned in the Makefile and in the workflow; keep them in
sync.

## Releases

Releases (GoReleaser, binaries for five platforms, checksums) are set up in
milestone 9. Versions follow [Semantic Versioning](https://semver.org), and
changes are recorded in [CHANGELOG.md](../CHANGELOG.md).
