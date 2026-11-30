package cli

import (
	"bytes"
	"strings"
	"testing"
)

func TestUseColor(t *testing.T) {
	t.Parallel()
	var notATerminal bytes.Buffer
	tests := []struct {
		name string
		mode colorMode
		vars map[string]string
		want bool
	}{
		{"always forces colors", colorAlways, nil, true},
		{"always takes precedence over NO_COLOR", colorAlways, map[string]string{"NO_COLOR": "1"}, true},
		{"never disables colors", colorNever, nil, false},
		{"auto disables colors when not writing to a terminal", colorAuto, nil, false},
		{"auto honors NO_COLOR", colorAuto, map[string]string{"NO_COLOR": "1"}, false},
		{"auto honors TERM=dumb", colorAuto, map[string]string{"TERM": "dumb"}, false},
	}
	for _, tt := range tests {
		lookup := func(key string) (string, bool) {
			v, ok := tt.vars[key]
			return v, ok
		}
		if got := useColor(tt.mode, &notATerminal, lookup); got != tt.want {
			t.Errorf("%s: useColor() = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestColorsAreAppliedOnlyWhereAllowed(t *testing.T) {
	t.Parallel()
	const escape = "\x1b["

	r := invoke(t, nil, "--color=always", "version")
	r.assertCode(t, ExitOK)
	if !strings.Contains(r.stdout, escape) {
		t.Errorf("--color=always produced no colors:\n%q", r.stdout)
	}

	r = invoke(t, nil, "--color=always", "--json", "version")
	r.assertCode(t, ExitOK)
	if strings.Contains(r.stdout, escape) {
		t.Errorf("JSON output contains color codes:\n%q", r.stdout)
	}

	r = invoke(t, nil, "--color=always", "version", "extra")
	r.assertCode(t, ExitUsage)
	if !strings.Contains(r.stderr, escape) {
		t.Errorf("error message is not colored with --color=always:\n%q", r.stderr)
	}

	r = invoke(t, nil, "version")
	if strings.Contains(r.stdout+r.stderr, escape) {
		t.Errorf("colors written to a non-terminal in auto mode:\n%q", r.stdout)
	}
}
