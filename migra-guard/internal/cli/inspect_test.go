package cli

import (
	"strings"
	"testing"
)

func TestInspectWithoutDatabaseURL(t *testing.T) {
	t.Parallel()
	cfgPath := newProject(t, nil)
	writeTo(t, cfgPath, "version: 1\ndatabase:\n  url: ${MIGRAGUARD_DATABASE_URL}\n")
	r := invoke(t, nil, "inspect", "-c", cfgPath)
	r.assertCode(t, ExitConfig)
	if !strings.Contains(r.stderr, "environment variable MIGRAGUARD_DATABASE_URL is not set") || !strings.Contains(r.stderr, "Hint: export MIGRAGUARD_DATABASE_URL=") {
		t.Errorf("stderr:\n%s", r.stderr)
	}

	writeTo(t, cfgPath, "version: 1\n")
	r = invoke(t, nil, "inspect", "-c", cfgPath)
	r.assertCode(t, ExitConfig)
	if !strings.Contains(r.stderr, "database.url is not set") {
		t.Errorf("stderr:\n%s", r.stderr)
	}
}

func TestInspectConnectionFailureHidesThePassword(t *testing.T) {
	t.Parallel()
	cfgPath := newProject(t, nil)
	writeTo(t, cfgPath, "version: 1\ndatabase:\n  url: ${DB}\n")
	for _, url := range []string{
		"postgres://app:" + testSecret + "@127.0.0.1:1/app?sslmode=disable",
		"postgres://app:" + testSecret + "@localhost/app?sslmode=bogus",
	} {
		r := invoke(t, map[string]string{"DB": url}, "--verbose", "inspect", "-c", cfgPath)
		r.assertCode(t, ExitError)
		if strings.Contains(r.stdout+r.stderr, testSecret) {
			t.Fatalf("the password leaked:\n%s%s", r.stdout, r.stderr)
		}
		if !strings.Contains(r.stderr, "Hint: check database.url") {
			t.Errorf("stderr:\n%s", r.stderr)
		}
	}
}
