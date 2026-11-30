package config

import (
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
)

// redactedSecret replaces secrets in redacted connection strings. It is the
// placeholder net/url's URL.Redacted uses for passwords.
const redactedSecret = "xxxxx"

// redactedAll replaces a connection string that cannot be parsed: when its
// structure is unknown, no part of it can be shown safely.
const redactedAll = "[REDACTED]"

// secretParams are connection parameters whose values are credentials.
var secretParams = []string{"password", "sslpassword"}

// RedactURL returns conn with its credentials masked, for display. conn may be
// a URL ("postgres://user:pass@host/db") or a libpq keyword/value string
// ("host=db user=app password=secret"). A value that cannot be parsed is
// masked entirely.
func RedactURL(conn string) string {
	switch {
	case conn == "":
		return ""
	case isURLForm(conn):
		return redactURLForm(conn)
	default:
		return redactKeywordForm(conn)
	}
}

// isURLForm reports whether conn uses the URL syntax. As in libpq and pgx, only
// the postgres:// and postgresql:// prefixes select it. Looking for "://"
// anywhere instead would send a keyword/value string whose password contains
// "://" through URL parsing, which can accept it as a relative path and
// return it, password included, unmasked.
func isURLForm(conn string) bool {
	return strings.HasPrefix(conn, "postgres://") || strings.HasPrefix(conn, "postgresql://")
}

// urlScheme returns the scheme of a URL-shaped conn ("mysql" for
// "mysql://..."), to report unsupported schemes clearly.
func urlScheme(conn string) (string, bool) {
	scheme, _, found := strings.Cut(conn, "://")
	if !found || scheme == "" {
		return "", false
	}
	// RFC 3986: scheme = ALPHA *( ALPHA / DIGIT / "+" / "-" / "." )
	for i := range len(scheme) {
		switch c := scheme[i]; {
		case 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z':
		case i > 0 && ('0' <= c && c <= '9' || c == '+' || c == '-' || c == '.'):
		default:
			return "", false
		}
	}
	return scheme, true
}

func redactURLForm(conn string) string {
	u, err := url.Parse(conn)
	if err != nil {
		return redactedAll
	}
	if u.RawQuery != "" {
		query, err := url.ParseQuery(u.RawQuery)
		if err != nil {
			return redactedAll
		}
		masked := false
		for _, key := range secretParams {
			if query.Has(key) {
				query.Set(key, redactedSecret)
				masked = true
			}
		}
		if masked {
			u.RawQuery = query.Encode()
		}
	}
	return u.Redacted()
}

func redactKeywordForm(conn string) string {
	params, err := parseKeywordValue(conn)
	if err != nil {
		return redactedAll
	}
	parts := make([]string, len(params))
	for i, p := range params {
		value := p.value
		if slices.Contains(secretParams, p.key) {
			value = redactedSecret
		}
		parts[i] = p.key + "=" + quoteKeywordValue(value)
	}
	return strings.Join(parts, " ")
}

// hasPassword reports whether conn embeds a non-empty password.
func hasPassword(conn string) bool {
	if isURLForm(conn) {
		u, err := url.Parse(conn)
		if err != nil {
			return false
		}
		if u.User != nil {
			if password, ok := u.User.Password(); ok && password != "" {
				return true
			}
		}
		query, err := url.ParseQuery(u.RawQuery)
		return err == nil && query.Get("password") != ""
	}
	params, err := parseKeywordValue(conn)
	if err != nil {
		return false
	}
	for _, p := range params {
		if p.key == "password" && p.value != "" {
			return true
		}
	}
	return false
}

// checkConnString validates the syntax of a connection string without
// connecting. Its messages never include conn, which may contain secrets.
func checkConnString(conn string) error {
	if isURLForm(conn) {
		if _, err := url.Parse(conn); err != nil {
			return errors.New("is not a valid URL")
		}
		return nil
	}
	if scheme, ok := urlScheme(conn); ok {
		return fmt.Errorf("unsupported URL scheme %q (expected postgres:// or postgresql://, in lowercase)", scheme)
	}
	if _, err := parseKeywordValue(conn); err != nil {
		return errors.New("is neither a postgres:// URL nor a keyword/value connection string (host=... dbname=...)")
	}
	return nil
}

var errInvalidKeywordValue = errors.New("invalid keyword/value connection string")

// keywordValue is one parameter of a keyword/value connection string.
type keywordValue struct {
	key   string
	value string
}

// parseKeywordValue parses a libpq keyword/value connection string: key=value
// pairs separated by whitespace, where whitespace may surround "=", values may
// be single-quoted and a backslash escapes the next character.
func parseKeywordValue(s string) ([]keywordValue, error) {
	var params []keywordValue
	i := 0
	for {
		i = skipSpaces(s, i)
		if i == len(s) {
			break
		}
		start := i
		for i < len(s) && s[i] != '=' && !isSpace(s[i]) {
			i++
		}
		key := s[start:i]
		i = skipSpaces(s, i)
		if key == "" || i == len(s) || s[i] != '=' {
			return nil, errInvalidKeywordValue
		}
		value, next, err := readKeywordValue(s, skipSpaces(s, i+1))
		if err != nil {
			return nil, err
		}
		params = append(params, keywordValue{key: key, value: value})
		i = next
	}
	if len(params) == 0 {
		return nil, errInvalidKeywordValue
	}
	return params, nil
}

// readKeywordValue reads the value starting at s[i] and returns it with the
// index just past it.
func readKeywordValue(s string, i int) (value string, next int, err error) {
	quoted := i < len(s) && s[i] == '\''
	if quoted {
		i++
	}
	var b strings.Builder
	for i < len(s) {
		c := s[i]
		switch {
		case c == '\\' && i+1 < len(s):
			b.WriteByte(s[i+1])
			i += 2
			continue
		case quoted && c == '\'':
			return b.String(), i + 1, nil
		case !quoted && isSpace(c):
			return b.String(), i, nil
		}
		b.WriteByte(c)
		i++
	}
	if quoted {
		return "", 0, errInvalidKeywordValue // unterminated quoted value
	}
	return b.String(), i, nil
}

// quoteKeywordValue renders value so that parseKeywordValue reads it back
// unchanged.
func quoteKeywordValue(value string) string {
	if value != "" && !strings.ContainsAny(value, " \t\n\v\f\r'\\") {
		return value
	}
	return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(value) + "'"
}

func isSpace(c byte) bool {
	switch c {
	case ' ', '\t', '\n', '\v', '\f', '\r':
		return true
	}
	return false
}

func skipSpaces(s string, i int) int {
	for i < len(s) && isSpace(s[i]) {
		i++
	}
	return i
}
