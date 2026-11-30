package cli

import (
	"strings"
	"testing"

	"github.com/migraguard/migra-guard/internal/version"
)

func TestVersionCommand(t *testing.T) {
	t.Parallel()
	r := invoke(t, nil, "version")
	r.assertCode(t, ExitOK)
	info := version.Get()
	for _, want := range []string{"migra-guard " + info.Version + "\n", "go:", info.GoVersion, "platform:", info.Platform} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("stdout does not contain %q:\n%s", want, r.stdout)
		}
	}
	if r.stderr != "" {
		t.Errorf("stderr = %q, want nothing", r.stderr)
	}
}

func TestVersionCommandJSON(t *testing.T) {
	t.Parallel()
	r := invoke(t, nil, "version", "--json")
	r.assertCode(t, ExitOK)
	var got version.Info
	decodeJSON(t, r.stdout, &got)
	if want := version.Get(); got != want {
		t.Errorf("JSON = %+v, want %+v", got, want)
	}
}
