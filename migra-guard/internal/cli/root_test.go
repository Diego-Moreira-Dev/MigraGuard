package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/migraguard/migra-guard/internal/version"
)

func TestHelp(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{}, {"--help"}, {"help"}} {
		r := invoke(t, nil, args...)
		r.assertCode(t, ExitOK)
		for _, want := range []string{"standalone database schema migration", "init", "config", "version", "--json", "--config", "--color"} {
			if !strings.Contains(r.stdout, want) {
				t.Errorf("help for %q does not mention %q:\n%s", args, want, r.stdout)
			}
		}
	}
}

func TestVersionFlag(t *testing.T) {
	t.Parallel()
	r := invoke(t, nil, "--version")
	r.assertCode(t, ExitOK)
	if want := "migra-guard " + version.Get().Version + "\n"; r.stdout != want {
		t.Errorf("stdout = %q, want %q", r.stdout, want)
	}
}

func TestUsageErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		args     []string
		wantErr  string
		wantHelp string
	}{
		{"unknown command", []string{"frobnicate"}, `unknown command "frobnicate"`, "migra-guard --help"},
		{"misspelled command", []string{"initt"}, "Did you mean this?\n\tinit", "migra-guard --help"},
		{"unknown flag", []string{"version", "--frobnicate"}, "unknown flag: --frobnicate", "migra-guard version --help"},
		{"unexpected argument", []string{"version", "extra"}, `unknown command "extra"`, "migra-guard version --help"},
		{"verbose and quiet", []string{"--verbose", "--quiet", "version"}, "cannot be used together", "migra-guard version --help"},
		{"invalid color mode", []string{"--color=sometimes", "version"}, `invalid --color value "sometimes"`, "migra-guard version --help"},
		{"invalid log format", []string{"--log-format=xml", "version"}, `--log-format: invalid log format "xml"`, "migra-guard version --help"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := invoke(t, nil, tt.args...)
			r.assertCode(t, ExitUsage)
			if !strings.HasPrefix(r.stderr, "Error: ") || !strings.Contains(r.stderr, tt.wantErr) {
				t.Errorf("stderr does not start with \"Error: \" or lacks %q:\n%s", tt.wantErr, r.stderr)
			}
			if !strings.Contains(r.stderr, tt.wantHelp) {
				t.Errorf("stderr does not point to %q:\n%s", tt.wantHelp, r.stderr)
			}
			if r.stdout != "" {
				t.Errorf("stdout = %q, want nothing", r.stdout)
			}
		})
	}
}

func TestErrorDocumentWithJSON(t *testing.T) {
	t.Parallel()
	r := invoke(t, nil, "--json", "version", "extra")
	r.assertCode(t, ExitUsage)
	var doc errorDocument
	decodeJSON(t, r.stdout, &doc)
	if doc.Error.Kind != "usage" || doc.Error.ExitCode != int(ExitUsage) || !strings.Contains(doc.Error.Message, `"extra"`) {
		t.Errorf("error document = %+v", doc.Error)
	}
	if !strings.Contains(r.stderr, "Error:") {
		t.Errorf("stderr lacks the human-readable error:\n%s", r.stderr)
	}
}

// TestExitCodesAreStable guards the exit code contract documented in
// docs/cli.md: scripts depend on these values, so changing one is a breaking
// change.
func TestExitCodesAreStable(t *testing.T) {
	t.Parallel()
	want := map[ExitCode]int{
		ExitOK:          0,
		ExitError:       1,
		ExitUsage:       2,
		ExitConfig:      3,
		ExitValidation:  4,
		ExitBlocked:     5,
		ExitExecution:   6,
		ExitInterrupted: 130,
	}
	for code, value := range want {
		if int(code) != value {
			t.Errorf("exit code %s = %d, want %d", code.kind(), int(code), value)
		}
	}
}

func TestExitCodeOf(t *testing.T) {
	t.Parallel()
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	tests := []struct {
		name string
		ctx  context.Context
		err  error
		want ExitCode
	}{
		{"coded error", t.Context(), withCode(ExitConfig, errors.New("bad")), ExitConfig},
		{"wrapped coded error", t.Context(), fmt.Errorf("context: %w", withCode(ExitConfig, errors.New("bad"))), ExitConfig},
		{"uncoded error comes from cobra", t.Context(), errors.New(`unknown flag: --x`), ExitUsage},
		{"canceled context", canceled, withCode(ExitError, context.Canceled), ExitInterrupted},
	}
	for _, tt := range tests {
		if got := exitCodeOf(tt.ctx, tt.err); got != tt.want {
			t.Errorf("%s: exitCodeOf() = %d, want %d", tt.name, got, tt.want)
		}
	}
}

func TestRunCodesEveryError(t *testing.T) {
	t.Parallel()
	failing := func(err error) func(*cobra.Command, []string) error {
		return run(func(*cobra.Command, []string) error { return err })
	}
	if err := failing(nil)(nil, nil); err != nil {
		t.Errorf("run(nil error) = %v, want nil", err)
	}
	if got := exitCodeOf(t.Context(), failing(errors.New("boom"))(nil, nil)); got != ExitError {
		t.Errorf("uncoded command error mapped to %d, want ExitError", got)
	}
	if got := exitCodeOf(t.Context(), failing(withCode(ExitConfig, errors.New("bad")))(nil, nil)); got != ExitConfig {
		t.Errorf("coded command error mapped to %d, want ExitConfig", got)
	}
}
