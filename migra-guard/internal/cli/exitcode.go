package cli

import (
	"context"
	"errors"

	"github.com/spf13/cobra"
)

// ExitCode is a migra-guard process exit status.
//
// The values are a public contract, documented in docs/cli.md: scripts and CI
// pipelines branch on them, so a value must never be renumbered or reused
// with a different meaning.
type ExitCode int

const (
	// ExitOK reports success.
	ExitOK ExitCode = 0
	// ExitError reports a failure without a more specific code, such as an
	// I/O error or a refused operation.
	ExitError ExitCode = 1
	// ExitUsage reports an invalid command line: unknown command or flag,
	// invalid flag value or unexpected arguments.
	ExitUsage ExitCode = 2
	// ExitConfig reports a missing or invalid configuration file.
	ExitConfig ExitCode = 3
	// ExitValidation reports an invalid desired schema (or, from milestone
	// 7, invalid migration files).
	ExitValidation ExitCode = 4
	// ExitBlocked reports changes refused by the risk policy.
	// Reserved for the risk engine (milestone 5).
	ExitBlocked ExitCode = 5
	// ExitExecution reports a migration that failed while being applied.
	// Reserved for the migration runner (milestone 7).
	ExitExecution ExitCode = 6
	// ExitInterrupted reports a command stopped by SIGINT or SIGTERM, with
	// the value shells use for SIGINT (128 + 2).
	ExitInterrupted ExitCode = 130
)

// kind is the stable name of the code in JSON error documents.
func (c ExitCode) kind() string {
	switch c {
	case ExitUsage:
		return "usage"
	case ExitConfig:
		return "config"
	case ExitValidation:
		return "validation"
	case ExitBlocked:
		return "blocked"
	case ExitExecution:
		return "execution"
	case ExitInterrupted:
		return "interrupted"
	default:
		return "error"
	}
}

// exitError attaches an exit code, and optionally a hint on how to fix the
// problem, to an error returned by a command.
type exitError struct {
	code ExitCode
	err  error
	hint string
}

func (e *exitError) Error() string { return e.err.Error() }

func (e *exitError) Unwrap() error { return e.err }

// withCode annotates the non-nil error err with code.
func withCode(code ExitCode, err error) error {
	return &exitError{code: code, err: err}
}

// withHint annotates the non-nil error err with code and a hint for the user.
func withHint(code ExitCode, err error, hint string) error {
	return &exitError{code: code, err: err, hint: hint}
}

// run adapts a command implementation to cobra's RunE. It guarantees that
// every error returned by the implementation carries an exit code (ExitError
// unless the implementation chose another one). exitCodeOf relies on this to
// tell command failures apart from command-line errors detected by cobra.
func run(fn func(cmd *cobra.Command, args []string) error) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		err := fn(cmd, args)
		var coded *exitError
		if err == nil || errors.As(err, &coded) {
			return err
		}
		return withCode(ExitError, err)
	}
}

// exitCodeOf maps an error returned by the command tree to an exit code.
func exitCodeOf(ctx context.Context, err error) ExitCode {
	if ctx.Err() != nil {
		return ExitInterrupted
	}
	var coded *exitError
	if errors.As(err, &coded) {
		return coded.code
	}
	// Command implementations only return coded errors (see run), so an
	// uncoded error comes from cobra parsing the command line: unknown
	// command or flag, invalid flag value, wrong number of arguments.
	return ExitUsage
}
