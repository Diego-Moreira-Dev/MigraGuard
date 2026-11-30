// Package logging builds the structured logger used by MigraGuard.
//
// Logs are diagnostics for operators. The CLI writes them to stderr, never to
// stdout, which is reserved for command results (text or JSON) so that output
// stays machine-readable whatever the log level.
package logging

import (
	"fmt"
	"io"
	"log/slog"
	"strings"
)

// Format selects how log records are encoded.
type Format string

const (
	// FormatText writes key=value records, readable in a terminal.
	FormatText Format = "text"
	// FormatJSON writes one JSON object per record, for log collectors.
	FormatJSON Format = "json"
)

// ParseFormat validates a user-supplied log format name.
func ParseFormat(s string) (Format, error) {
	switch f := Format(s); f {
	case FormatText, FormatJSON:
		return f, nil
	}
	return "", fmt.Errorf("invalid log format %q (valid: %s, %s)", s, FormatText, FormatJSON)
}

// Options configures New.
type Options struct {
	// Level is the minimum level of the records written.
	Level slog.Leveler
	// Format is the record encoding; the zero value means FormatText.
	Format Format
}

// New returns a logger writing records at or above opts.Level to w.
//
// Attributes whose key names a secret ("password", "token", "dsn", ...) are
// replaced with a placeholder. This is a safety net only: code must not log
// secrets in the first place, and types that hold credentials implement
// slog.LogValuer to redact themselves.
func New(w io.Writer, opts Options) *slog.Logger {
	handlerOpts := &slog.HandlerOptions{Level: opts.Level, ReplaceAttr: redactSecrets}
	if opts.Format == FormatJSON {
		return slog.New(slog.NewJSONHandler(w, handlerOpts))
	}
	return slog.New(slog.NewTextHandler(w, handlerOpts))
}

// redactedValue replaces the value of attributes whose key marks a secret.
const redactedValue = "REDACTED"

// secretKeys lists attribute keys (compared case-insensitively) whose values
// are never written to logs.
var secretKeys = map[string]bool{
	"password":          true,
	"passwd":            true,
	"secret":            true,
	"token":             true,
	"dsn":               true,
	"database_url":      true,
	"connection_string": true,
}

func redactSecrets(_ []string, a slog.Attr) slog.Attr {
	if secretKeys[strings.ToLower(a.Key)] {
		return slog.String(a.Key, redactedValue)
	}
	return a
}
