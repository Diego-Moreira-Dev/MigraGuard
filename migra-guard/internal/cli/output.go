package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
)

// output renders command results on stdout and messages for people on stderr.
//
// In JSON mode stdout carries exactly one JSON document and nothing else, and
// JSON is never colored, whatever --color says.
type output struct {
	stdout   io.Writer
	stderr   io.Writer
	json     bool
	quiet    bool
	color    bool // ANSI colors on stdout
	errColor bool // ANSI colors on stderr
}

func newOutput(env Env, jsonOutput bool, mode colorMode, quiet bool) *output {
	return &output{
		stdout:   env.Stdout,
		stderr:   env.Stderr,
		json:     jsonOutput,
		quiet:    quiet,
		color:    !jsonOutput && useColor(mode, env.Stdout, env.LookupEnv),
		errColor: useColor(mode, env.Stderr, env.LookupEnv),
	}
}

// writeJSON writes v to stdout as an indented JSON document.
func (o *output) writeJSON(v any) error {
	enc := json.NewEncoder(o.stdout)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return fmt.Errorf("writing JSON output: %w", err)
	}
	return nil
}

// printf writes part of a command's result to stdout.
func (o *output) printf(format string, args ...any) {
	fmt.Fprintf(o.stdout, format, args...)
}

// infof writes an informational message to stdout, unless --quiet or --json
// is set.
func (o *output) infof(format string, args ...any) {
	if o.quiet || o.json {
		return
	}
	fmt.Fprintf(o.stdout, format, args...)
}

// printError writes an error message, and an optional hint, to stderr.
func (o *output) printError(message, hint string) {
	message = strings.TrimRight(message, "\n") // cobra's suggestions end with a newline
	fmt.Fprintf(o.stderr, "%s %s\n", paint(o.errColor, ansiBold+ansiRed, "Error:"), message)
	if hint != "" {
		fmt.Fprintf(o.stderr, "%s %s\n", paint(o.errColor, ansiYellow, "Hint:"), hint)
	}
}

const (
	ansiReset  = "\x1b[0m"
	ansiBold   = "\x1b[1m"
	ansiRed    = "\x1b[31m"
	ansiGreen  = "\x1b[32m"
	ansiYellow = "\x1b[33m"
)

// paint wraps s in the given ANSI style when enabled is true.
func paint(enabled bool, style, s string) string {
	if !enabled || s == "" {
		return s
	}
	return style + s + ansiReset
}

// colorMode is the value of the --color flag.
type colorMode string

const (
	colorAuto   colorMode = "auto"
	colorAlways colorMode = "always"
	colorNever  colorMode = "never"
)

func parseColorMode(s string) (colorMode, error) {
	switch m := colorMode(s); m {
	case colorAuto, colorAlways, colorNever:
		return m, nil
	}
	return "", fmt.Errorf("invalid --color value %q (valid: %s, %s, %s)", s, colorAuto, colorAlways, colorNever)
}

// useColor decides whether to write ANSI colors to w. "always" and "never"
// are explicit choices. "auto" enables colors on terminals only, unless
// NO_COLOR is set (https://no-color.org) or TERM is "dumb".
func useColor(mode colorMode, w io.Writer, lookupEnv func(string) (string, bool)) bool {
	switch mode {
	case colorAlways:
		return true
	case colorNever:
		return false
	}
	if v, ok := lookupEnv("NO_COLOR"); ok && v != "" {
		return false
	}
	if v, _ := lookupEnv("TERM"); v == "dumb" {
		return false
	}
	if !isTerminal(w) {
		return false
	}
	if runtime.GOOS == "windows" {
		return windowsTerminalSupportsANSI(lookupEnv)
	}
	return true
}

// isTerminal reports whether w is a character device, such as a terminal.
func isTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

// windowsTerminalSupportsANSI reports whether the Windows terminal is known to
// interpret ANSI escape sequences. The classic console does so only when a
// program opts in through the console API, which migra-guard does not do, so
// colors are limited to terminals that identify themselves.
func windowsTerminalSupportsANSI(lookupEnv func(string) (string, bool)) bool {
	for _, key := range []string{"WT_SESSION", "ANSICON", "TERM", "TERM_PROGRAM"} {
		if v, ok := lookupEnv(key); ok && v != "" {
			return true
		}
	}
	v, _ := lookupEnv("ConEmuANSI")
	return v == "ON"
}
