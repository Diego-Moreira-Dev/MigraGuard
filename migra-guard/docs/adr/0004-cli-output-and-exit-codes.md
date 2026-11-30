# ADR 0004: CLI output contract and exit codes

- Status: Accepted
- Date: 2026-11-30

## Context

MigraGuard is used by people in terminals and by scripts and CI pipelines.
Both must be able to rely on its output and on its exit status. Before
v1.0.0, the exit codes are the most important part of that contract: scripts
branch on them.

## Decision

### Streams

- **stdout carries results only:** human-readable text, or, with `--json`,
  exactly one JSON document.
- **stderr carries messages for people and logs:** errors (`Error: ...`,
  optionally followed by `Hint: ...`) and `log/slog` records.
- **With `--json`, a failure also writes an error document to stdout**, so
  that a program reading stdout always receives valid JSON:
  `{"error": {"kind", "exit_code", "message", "hint", "issues"}}`.
- **JSON is never colored.** Colors follow `--color auto|always|never`. In
  auto mode, colors are used only on terminals, and not when `NO_COLOR` is
  set or `TERM=dumb`. On Windows, auto mode colors only terminals that
  identify themselves (Windows Terminal, ConEmu, ANSICON, `TERM`), because
  the classic console needs an API call to interpret ANSI sequences.
- **Logging:** warnings and errors by default, debug with `--verbose`, errors
  only with `--quiet` (which also suppresses informational text), as text or
  JSON (`--log-format`).
- Output settings are flags, not configuration file settings: a format
  committed to the repository would apply to every developer and pipeline
  alike.

### Exit codes

| Code | Name | Meaning |
|---|---|---|
| 0 | OK | Success |
| 1 | Error | Failure without a more specific code (I/O error, refused operation) |
| 2 | Usage | Unknown command or flag, invalid flag value, unexpected arguments |
| 3 | Config | Missing or invalid configuration file |
| 4 | Validation | Invalid desired schema (milestone 1) or migration files (milestone 7) |
| 5 | Blocked | Changes refused by the risk policy (milestone 5) |
| 6 | Execution | A migration failed while being applied (milestone 7) |
| 130 | Interrupted | Stopped by SIGINT or SIGTERM |

Compared with the initial proposal (2 = validation, 3 = dangerous changes,
4 = execution, 5 = configuration):

- **A usage code was added and given 2**, the value Go's `flag` package and
  POSIX utilities use. Without it, a mistyped flag would be reported as a
  general error, or worse, as a validation failure.
- **The other codes follow the order of the pipeline:** configuration,
  validation, policy, execution.
- **"Dangerous changes detected" became "blocked by the risk policy".**
  Detecting a risk is a normal result; only a refusal is a failure.

### Mechanism

Every command implementation is wrapped (`run` in `internal/cli`) so that any
error it returns carries an exit code, `ExitError` unless the command chose
another. Errors without a code can therefore only come from cobra parsing the
command line, and are reported as usage errors with a pointer to `--help`.
This covers every cobra validation path (flags, arguments, unknown commands)
without enumerating them.

## Consequences

- The numeric values are guarded by a test and documented in
  [docs/cli.md](../cli.md); changing one is a breaking change.
- Codes 4, 5 and 6 are reserved now so that their meaning is stable before
  the features exist.
- Errors detected before flags are parsed (an unknown command) are reported
  without colors or a JSON document, because `--color` and `--json` are not
  known yet at that point.
