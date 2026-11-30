package logging

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
)

func TestNewFiltersByLevel(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	logger := New(&buf, Options{Level: slog.LevelWarn, Format: FormatText})
	logger.Info("info message")
	logger.Warn("warn message")

	out := buf.String()
	if strings.Contains(out, "info message") {
		t.Errorf("record below the minimum level was written:\n%s", out)
	}
	if !strings.Contains(out, "warn message") {
		t.Errorf("record at the minimum level is missing:\n%s", out)
	}
}

func TestNewJSONFormat(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	New(&buf, Options{Level: slog.LevelDebug, Format: FormatJSON}).Debug("hello", "count", 3)

	var record map[string]any
	if err := json.Unmarshal(buf.Bytes(), &record); err != nil {
		t.Fatalf("record is not valid JSON: %v\n%s", err, buf.String())
	}
	if record["msg"] != "hello" || record["level"] != "DEBUG" || record["count"] != float64(3) {
		t.Errorf("unexpected record: %v", record)
	}
}

func TestSecretAttributesAreRedacted(t *testing.T) {
	t.Parallel()
	for _, format := range []Format{FormatText, FormatJSON} {
		t.Run(string(format), func(t *testing.T) {
			t.Parallel()
			var buf bytes.Buffer
			logger := New(&buf, Options{Level: slog.LevelInfo, Format: format})
			logger.Info("connecting",
				"password", "hunter2",
				"Token", "tok-123",
				slog.Group("db", slog.String("dsn", "postgres://app:s3cret@localhost/app")),
				"host", "db.internal",
			)

			out := buf.String()
			for _, secret := range []string{"hunter2", "tok-123", "s3cret"} {
				if strings.Contains(out, secret) {
					t.Errorf("log output contains secret %q:\n%s", secret, out)
				}
			}
			if !strings.Contains(out, redactedValue) {
				t.Errorf("log output has no redaction placeholder:\n%s", out)
			}
			if !strings.Contains(out, "db.internal") {
				t.Errorf("non-secret attribute is missing:\n%s", out)
			}
		})
	}
}

func TestParseFormat(t *testing.T) {
	t.Parallel()
	for _, s := range []string{"text", "json"} {
		if f, err := ParseFormat(s); err != nil || string(f) != s {
			t.Errorf("ParseFormat(%q) = %q, %v; want %q, nil", s, f, err, s)
		}
	}
	for _, s := range []string{"", "xml", "JSON"} {
		if _, err := ParseFormat(s); err == nil {
			t.Errorf("ParseFormat(%q) succeeded, want an error", s)
		}
	}
}
