# ADR 0003: Configuration format and loading

- Status: Accepted
- Date: 2026-11-30

## Context

MigraGuard needs a per-project configuration file: where the desired schema
and the migrations are, how to reach the database. In a tool that changes
database schemas, a mistyped setting must never be ignored silently, and
credentials must stay out of version control.

## Decision

1. **YAML, read with `go.yaml.in/yaml/v3`**, the maintained continuation of
   `gopkg.in/yaml.v3`. Cobra already depends on it, so it adds no module.
   **No Viper.**
2. **Strict loading.** Before decoding, the YAML node tree is checked against
   the configuration structs: unknown settings and values of the wrong kind
   are reported with their line, the setting's path and the valid
   alternatives. Every problem in the file is reported in one run. The file
   must hold a single YAML document of at most 1 MiB, and aliases are
   rejected.
3. **A `version` setting is required** (currently `1`), so that the format
   can evolve.
4. **Environment variables with `${NAME}`, in `database.url` only.** They are
   expanded after parsing, in the decoded value, never in the raw file, so
   a variable's value cannot inject YAML. `$$` is a literal `$`, and
   expanded values are not expanded again. A reference in any other setting
   is an error, not literal text.
5. **Unset variables leave the URL unset.** The URL is never kept partially
   expanded (for example, without its password), and commands that do not
   need a database keep working. Commands that need one (milestone 2) fail
   with a message that names the missing variable.
6. **Plain-text passwords are allowed but warned about.**
7. **Relative paths are resolved against the configuration file's
   directory**, never the working directory, so a command behaves the same
   wherever it runs.
8. **File selection:** `--config`, then `$MIGRAGUARD_CONFIG`, then
   `./migra-guard.yaml`. Parent directories are not searched.
9. **Settings exist only for implemented features.** The `risk`, `execution`
   and `renames` sections are added by the milestones that implement them
   (5, 7 and 3). Because unknown settings are rejected, adding settings later
   is backward compatible: existing files stay valid.
10. **No output settings.** Output format and colors are chosen per
    invocation ([ADR 0004](0004-cli-output-and-exit-codes.md)).

## Consequences

- Typos fail fast and clearly ("unknown setting; valid settings in schema:
  path, file_pattern, exclude").
- The structural check relies on `yaml` struct tags; a test guards that every
  setting has one, and another that the `init` template sets every setting.
- Copying the specification's example configuration, which contains `risk`,
  `execution` and `output`, fails until those sections exist. This is
  intentional: accepting settings that do nothing would mislead.

## Alternatives considered

- **Viper.** It pulls in about ten modules (afero, cast, fsnotify,
  mapstructure, ...), treats keys case-insensitively, ignores unknown keys
  and merges values from several sources implicitly. That is convenient for
  services, but it works against strictness and predictability here.
- **Expanding variables in the raw file**, as `os.ExpandEnv` on the file
  content would. Rejected: a value containing a newline and `key: value`
  would inject settings.
- **goccy/go-yaml.** It has better native error messages, but it is an extra
  dependency; the structural check gives equally precise messages.
- **go.yaml.in/yaml/v4** (v4.0.0 is out). v3 was kept because Cobra pins it:
  one YAML library in the binary instead of two. To be revisited when Cobra
  moves.
- **Requiring explicit opt-in for each risk setting now.** Deferred:
  designing `block_critical: true` and `block_high: false` as independent
  booleans would allow "block HIGH but allow CRITICAL"; a threshold is likely
  better, and that is the risk engine's decision.
