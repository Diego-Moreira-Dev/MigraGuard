package config

import (
	"slices"
	"strings"
	"testing"
)

func TestExpandEnvRefs(t *testing.T) {
	t.Parallel()
	vars := env(map[string]string{"A": "alpha", "B": "beta", "EMPTY": "", "NESTED": "${A}"})
	tests := []struct {
		name        string
		in          string
		want        string
		wantMissing []string
	}{
		{"no reference", "postgres://localhost/app", "postgres://localhost/app", nil},
		{"whole value", "${A}", "alpha", nil},
		{"embedded", "x-${A}-y", "x-alpha-y", nil},
		{"adjacent", "${A}${B}", "alphabeta", nil},
		{"empty value counts as set", "[${EMPTY}]", "[]", nil},
		{"values are not expanded again", "${NESTED}", "${A}", nil},
		{"escaped dollar", "$$", "$", nil},
		{"escaped reference", "$${A}", "${A}", nil},
		{"lone dollar", "cost $5", "cost $5", nil},
		{"trailing dollar", "pa$", "pa$", nil},
		{"missing variables reported once each", "${X}-${Y}-${X}", "--", []string{"X", "Y"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, missing, err := expandEnvRefs(tt.in, vars)
			if err != nil {
				t.Fatalf("expandEnvRefs(%q): %v", tt.in, err)
			}
			if got != tt.want || !slices.Equal(missing, tt.wantMissing) {
				t.Errorf("expandEnvRefs(%q) = %q, %q; want %q, %q", tt.in, got, missing, tt.want, tt.wantMissing)
			}
		})
	}
}

func TestExpandEnvRefsRejectsMalformedReferences(t *testing.T) {
	t.Parallel()
	const secret = "pa55word"
	for _, ref := range []string{"${", "${A", "${}", "${1A}", "${A-B}", "${A B}"} {
		_, _, err := expandEnvRefs(secret+ref, env(nil))
		if err == nil {
			t.Errorf("expandEnvRefs(%q) succeeded, want an error", secret+ref)
			continue
		}
		if strings.Contains(err.Error(), secret) {
			t.Errorf("error for %q quotes the input: %v", ref, err)
		}
	}
}
