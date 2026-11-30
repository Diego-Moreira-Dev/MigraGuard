package cli

import (
	"context"
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/migraguard/migra-guard/internal/config"
	"github.com/migraguard/migra-guard/internal/schema"
)

// Execute runs migra-guard with the given command-line arguments, excluding
// the program name, and returns the process exit code.
func Execute(ctx context.Context, args []string, env Env) int {
	a := newApp(env)
	root := newRootCommand(a)
	if args == nil {
		args = []string{} // a nil slice would make cobra read os.Args
	}
	root.SetArgs(args)
	root.SetOut(env.Stdout)
	root.SetErr(env.Stderr)

	cmd, err := root.ExecuteContextC(ctx)
	if err == nil {
		return int(ExitOK)
	}
	code := exitCodeOf(ctx, err)
	a.reportError(cmd, err, code)
	return int(code)
}

// reportError explains a failure: a message for people on stderr and, with
// --json, an error document on stdout, so that programs reading stdout always
// receive valid JSON.
func (a *app) reportError(cmd *cobra.Command, err error, code ExitCode) {
	// Flags may have failed validation, so the output is rebuilt from what
	// can be trusted rather than taken from setup.
	mode, modeErr := parseColorMode(a.colorMode)
	if modeErr != nil {
		mode = colorNever
	}
	out := newOutput(a.env, a.jsonOutput, mode, a.quiet)

	message := err.Error()
	if code == ExitInterrupted && errors.Is(err, context.Canceled) {
		message = "interrupted"
	}
	var hint string
	var coded *exitError
	if errors.As(err, &coded) {
		hint = coded.hint
	}
	if code == ExitUsage && cmd != nil {
		hint = fmt.Sprintf("run '%s --help' for usage", cmd.CommandPath())
	}

	out.printError(message, hint)
	if a.jsonOutput {
		_ = out.writeJSON(newErrorDocument(code, err, message, hint)) // nothing more can be done if stdout fails
	}
}

// errorDocument is written to stdout when a command fails with --json.
type errorDocument struct {
	Error errorBody `json:"error"`
}

type errorBody struct {
	Kind     string      `json:"kind"`
	ExitCode int         `json:"exit_code"`
	Message  string      `json:"message"`
	Hint     string      `json:"hint,omitempty"`
	Issues   []issueView `json:"issues,omitempty"`
}

// issueView is the JSON form of a configuration or schema issue.
type issueView struct {
	File    string `json:"file,omitempty"`
	Line    int    `json:"line,omitempty"`
	Column  int    `json:"column,omitempty"`
	Field   string `json:"field,omitempty"`
	Message string `json:"message"`
}

func configIssueViews(file string, issues []config.Issue) []issueView {
	views := make([]issueView, len(issues))
	for i, issue := range issues {
		views[i] = issueView{File: file, Line: issue.Line, Field: issue.Field, Message: issue.Message}
	}
	return views
}

func schemaIssueViews(issues []schema.Issue) []issueView {
	views := make([]issueView, len(issues))
	for i, issue := range issues {
		views[i] = issueView{File: issue.File, Line: issue.Line, Column: issue.Column, Message: issue.Message}
	}
	return views
}

func newErrorDocument(code ExitCode, err error, message, hint string) errorDocument {
	body := errorBody{Kind: code.kind(), ExitCode: int(code), Message: message, Hint: hint}
	var invalidConfig *config.ValidationError
	var invalidSchema *schema.ValidationError
	switch {
	case errors.As(err, &invalidConfig):
		body.Message = "invalid configuration file " + invalidConfig.File
		body.Issues = configIssueViews(invalidConfig.File, invalidConfig.Issues)
	case errors.As(err, &invalidSchema):
		body.Message = "invalid schema"
		body.Issues = schemaIssueViews(invalidSchema.Issues)
	}
	return errorDocument{Error: body}
}
