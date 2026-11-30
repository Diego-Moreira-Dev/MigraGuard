package config

import (
	"cmp"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// Issue is a problem found in a configuration file.
type Issue struct {
	// Field is the dotted path of the setting concerned, such as
	// "database.driver" or "schema.exclude[0]". It is empty for problems that
	// concern the whole file.
	Field string `json:"field,omitempty"`
	// Line is the 1-based line of the setting in the file, or 0 when unknown
	// (for instance when the setting is absent and its default is invalid).
	Line int `json:"line,omitempty"`
	// Message describes the problem. It never contains secrets.
	Message string `json:"message"`
}

// String formats the issue as "line N: field: message".
func (i Issue) String() string {
	var b strings.Builder
	if i.Line > 0 {
		fmt.Fprintf(&b, "line %d: ", i.Line)
	}
	if i.Field != "" {
		b.WriteString(i.Field)
		b.WriteString(": ")
	}
	b.WriteString(i.Message)
	return b.String()
}

// ValidationError reports every problem that makes a configuration file
// unusable.
type ValidationError struct {
	// File is the absolute path of the configuration file.
	File string
	// Issues lists the problems, ordered by line.
	Issues []Issue
}

func (e *ValidationError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "invalid configuration file %s:", e.File)
	for _, issue := range e.Issues {
		b.WriteString("\n  - ")
		b.WriteString(issue.String())
	}
	return b.String()
}

// sortIssues orders issues by line, keeping issues without a line last and the
// discovery order among equals.
func sortIssues(issues []Issue) {
	slices.SortStableFunc(issues, func(a, b Issue) int {
		if (a.Line == 0) != (b.Line == 0) {
			if a.Line == 0 {
				return 1
			}
			return -1
		}
		return cmp.Compare(a.Line, b.Line)
	})
}

// validator accumulates issues, attaching to each the line of its setting.
type validator struct {
	lines map[string]int
	errs  []Issue
	warns []Issue
}

func (v *validator) errorf(field, format string, args ...any) {
	v.errs = append(v.errs, Issue{Field: field, Line: v.lines[field], Message: fmt.Sprintf(format, args...)})
}

func (v *validator) warnf(field, format string, args ...any) {
	v.warns = append(v.warns, Issue{Field: field, Line: v.lines[field], Message: fmt.Sprintf(format, args...)})
}

// validate checks every setting once defaults, environment variables and
// paths have been resolved.
func (c *Config) validate(v *validator) {
	switch c.Version {
	case CurrentVersion:
	case 0:
		v.errorf("version", "is required; add \"version: %d\" at the top of the file", CurrentVersion)
	default:
		v.errorf("version", "unsupported configuration version %d (this build of migra-guard reads version %d)", c.Version, CurrentVersion)
	}

	if c.Database.Driver != DriverPostgres {
		v.errorf("database.driver", "unsupported driver %q (supported: %s)", c.Database.Driver, DriverPostgres)
	}
	if c.Database.URL != "" {
		if err := checkConnString(c.Database.URL); err != nil {
			source := ""
			if c.Database.fromEnv {
				// The line shows ${NAME}; point at the variable's value instead.
				source = " (value obtained from environment variables)"
			}
			v.errorf("database.url", "%v%s", err, source)
		}
	}

	v.checkPattern("schema.file_pattern", c.Schema.FilePattern)
	for i, pattern := range c.Schema.Exclude {
		v.checkPattern(fmt.Sprintf("schema.exclude[%d]", i), pattern)
	}

	if err := checkQualifiedName(c.Migrations.Table); err != nil {
		v.errorf("migrations.table", "%v", err)
	}
	if pathsOverlap(c.Schema.Path, c.Migrations.Directory) {
		v.errorf("migrations.directory", "overlaps schema.path (%s); keep the desired schema and the migration files apart so that neither is read as the other", c.Schema.Path)
	}
}

// checkPattern validates a file name pattern.
func (v *validator) checkPattern(field, pattern string) {
	switch {
	case pattern == "":
		v.errorf(field, "must not be empty")
	case strings.ContainsAny(pattern, `/\`):
		v.errorf(field, "%q must match file names only and cannot contain path separators", pattern)
	default:
		// path.Match validates the whole pattern even when the name does not match.
		if _, err := path.Match(pattern, ""); err != nil {
			v.errorf(field, "%q is not a valid file name pattern: %v", pattern, err)
		}
	}
}

// maxIdentifierLength is PostgreSQL's identifier limit (NAMEDATALEN - 1).
// The server silently truncates longer names, which would make the configured
// name and the real one differ.
const maxIdentifierLength = 63

// checkQualifiedName validates a schema-qualified table name. Qualification
// is required: an unqualified name would be resolved through the connecting
// role's search_path, so the migration history could be written to, or read
// from, a different schema depending on who connects.
func checkQualifiedName(name string) error {
	schema, table, ok := strings.Cut(name, ".")
	if !ok || schema == "" || table == "" || strings.Contains(table, ".") {
		return fmt.Errorf("%q must be a schema-qualified table name, such as %q", name, DefaultMigrationsTable)
	}
	for _, id := range []string{schema, table} {
		if err := checkIdentifier(id); err != nil {
			return err
		}
	}
	return nil
}

// checkIdentifier accepts lowercase unquoted-style identifiers only. Generated
// SQL always quotes identifiers; restricting the alphabet keeps the names
// unambiguous to people and tools that do not.
func checkIdentifier(id string) error {
	if len(id) > maxIdentifierLength {
		return fmt.Errorf("identifier %q is longer than %d bytes, the PostgreSQL limit", id, maxIdentifierLength)
	}
	for i := range len(id) {
		c := id[i]
		if c == '_' || ('a' <= c && c <= 'z') || (i > 0 && '0' <= c && c <= '9') {
			continue
		}
		return fmt.Errorf("identifier %q must start with a lowercase letter or an underscore and contain only lowercase letters, digits and underscores", id)
	}
	return nil
}

// pathsOverlap reports whether one of two clean absolute paths contains the
// other or both are the same.
func pathsOverlap(a, b string) bool {
	return isWithin(a, b) || isWithin(b, a)
}

func isWithin(dir, target string) bool {
	rel, err := filepath.Rel(dir, target)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}
