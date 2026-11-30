package config

import (
	"fmt"
	"slices"
	"strings"
)

// expandEnvRefs replaces each ${NAME} in s with the value of the environment
// variable NAME. "$$" stands for a literal "$"; any other "$" is kept as is,
// so a value such as a password containing "$" rarely needs escaping. Values
// are inserted verbatim and never expanded again.
//
// Expansion happens on the decoded setting, never on the raw file: expanding
// the raw text would let a variable's value inject YAML, i.e. other settings.
//
// It returns the names of referenced variables that are not set, without
// duplicates, in order of first reference. Errors locate malformed references
// by position only, because s may contain secrets.
func expandEnvRefs(s string, lookupEnv LookupEnvFunc) (expanded string, missing []string, err error) {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '$' || i+1 == len(s) {
			b.WriteByte(s[i])
			continue
		}
		switch s[i+1] {
		case '$':
			b.WriteByte('$')
			i++
		case '{':
			end := strings.IndexByte(s[i+2:], '}')
			if end < 0 {
				return "", nil, fmt.Errorf("unterminated environment variable reference at character %d: missing \"}\"", i+1)
			}
			name := s[i+2 : i+2+end]
			if !isEnvName(name) {
				return "", nil, fmt.Errorf("invalid environment variable reference at character %d: expected ${NAME}, where NAME contains only letters, digits and underscores and does not start with a digit", i+1)
			}
			if value, ok := lookupEnv(name); ok {
				b.WriteString(value)
			} else if !slices.Contains(missing, name) {
				missing = append(missing, name)
			}
			i += 2 + end
		default:
			b.WriteByte('$')
		}
	}
	return b.String(), missing, nil
}

func isEnvName(name string) bool {
	if name == "" {
		return false
	}
	for i := range len(name) {
		c := name[i]
		if c == '_' || ('A' <= c && c <= 'Z') || ('a' <= c && c <= 'z') || (i > 0 && '0' <= c && c <= '9') {
			continue
		}
		return false
	}
	return true
}
