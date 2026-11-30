package config

import (
	"net/url"
	"strings"
	"testing"
)

func TestRedactURL(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"postgres://app:s3cret@localhost:5432/app", "postgres://app:xxxxx@localhost:5432/app"},
		{"postgres://:s3cret@localhost/app", "postgres://:xxxxx@localhost/app"},
		{"postgresql://app@localhost/app?sslmode=disable", "postgresql://app@localhost/app?sslmode=disable"},
		{"postgres://app@localhost/app?password=s3cret&sslmode=require", "postgres://app@localhost/app?password=xxxxx&sslmode=require"},
		{"postgres://app:s3cret@localhost/app?sslpassword=k3y", "postgres://app:xxxxx@localhost/app?sslpassword=xxxxx"},
		{"host=localhost user=app password=s3cret dbname=app", "host=localhost user=app password=xxxxx dbname=app"},
		{"host=localhost password = 'with spaces' dbname=app", "host=localhost password=xxxxx dbname=app"},
		{"host=localhost application_name='my app'", "host=localhost application_name='my app'"},
		// Regression (found by FuzzRedactURLMasksPasswords): a keyword/value
		// password containing "://" must not switch parsing to the URL syntax,
		// which accepted this string as a relative path and returned it unmasked.
		{"host=localhost user=app password=x//y:// dbname=app", "host=localhost user=app password=xxxxx dbname=app"},
		{"host=localhost password=:// dbname=app", "host=localhost password=xxxxx dbname=app"},
		// Values that cannot be parsed are masked entirely.
		{"mysql://app:s3cret@localhost/app", redactedAll},
		{"postgres://app:s3cret@localhost:port/app", redactedAll},
		{"host=localhost password='s3cret", redactedAll},
		{"not a connection string", redactedAll},
	}
	for _, tt := range tests {
		if got := RedactURL(tt.in); got != tt.want {
			t.Errorf("RedactURL(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestHasPassword(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in   string
		want bool
	}{
		{"postgres://app:pw@localhost/app", true},
		{"postgres://app@localhost/app", false},
		{"postgres://app:@localhost/app", false},
		{"postgres://localhost/app?password=pw", true},
		{"host=localhost password=pw", true},
		{"host=localhost password=''", false},
		{"host=localhost user=app", false},
		{"postgres://app:pw@localhost:port/app", false}, // unparsable
	}
	for _, tt := range tests {
		if got := hasPassword(tt.in); got != tt.want {
			t.Errorf("hasPassword(%q) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

func TestCheckConnString(t *testing.T) {
	t.Parallel()
	for _, valid := range []string{
		"postgres://app@localhost:5432/app",
		"postgresql://localhost/app",
		"postgres:///app?host=/var/run/postgresql",
		"host=localhost dbname=app",
		"host=localhost password=x//y://",
	} {
		if err := checkConnString(valid); err != nil {
			t.Errorf("checkConnString(%q) = %v, want nil", valid, err)
		}
	}
	for invalid, wantMessage := range map[string]string{
		"mysql://localhost/app":         `unsupported URL scheme "mysql"`,
		"POSTGRES://localhost/app":      `unsupported URL scheme "POSTGRES"`, // libpq and pgx only accept lowercase
		"postgres://localhost:port/app": "is not a valid URL",
		"host=localhost dbname='app":    "is neither",
		"localhost":                     "is neither",
	} {
		err := checkConnString(invalid)
		if err == nil || !strings.Contains(err.Error(), wantMessage) {
			t.Errorf("checkConnString(%q) = %v, want an error containing %q", invalid, err, wantMessage)
		}
	}
}

// FuzzRedactURLMasksPasswords checks that, whatever the password, redaction
// yields exactly the expected masked string in both connection string forms.
func FuzzRedactURLMasksPasswords(f *testing.F) {
	for _, seed := range []string{"", "s3cret", "p@ss:w/rd?#", "with space", `quote'and\backslash`, "ünïcødé", "%41%", "$${}", "\x00\xff", "x//y://"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, password string) {
		u := &url.URL{Scheme: "postgres", User: url.UserPassword("app", password), Host: "localhost:5432", Path: "/app"}
		if got, want := RedactURL(u.String()), "postgres://app:xxxxx@localhost:5432/app"; got != want {
			t.Errorf("RedactURL(URL with password %q) = %q, want %q", password, got, want)
		}
		keywordValue := "host=localhost user=app password=" + quoteKeywordValue(password) + " dbname=app"
		if got, want := RedactURL(keywordValue), "host=localhost user=app password=xxxxx dbname=app"; got != want {
			t.Errorf("RedactURL(keyword/value with password %q) = %q, want %q", password, got, want)
		}
	})
}
