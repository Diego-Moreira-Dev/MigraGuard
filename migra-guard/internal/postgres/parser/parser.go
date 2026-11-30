// Package parser interprets the desired schema, written as PostgreSQL DDL,
// into the engine-neutral model of package schema.
//
// Nothing is executed against a database. The SQL is parsed with PostgreSQL's
// own parser (pg_query), then interpreted statement by statement, in file
// order, the way PostgreSQL would execute it on an empty database: a table
// must exist before it is referenced, PostgreSQL's errors are reproduced, and
// unnamed constraints, indexes and sequences receive the names PostgreSQL
// would give them. See docs/adr/0005-schema-interpretation.md.
//
// Anything the interpreter does not understand is reported as an error,
// never ignored.
package parser

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	pg "github.com/pganalyze/pg_query_go/v6"
	pgparser "github.com/pganalyze/pg_query_go/v6/parser"

	"github.com/migraguard/migra-guard/internal/schema"
)

// Parse interprets sources, in order, as the desired schema.
//
// It returns the normalized model and non-fatal warnings. When the sources
// cannot be interpreted, the error is a *schema.ValidationError that lists
// every problem found.
func Parse(sources []Source) (*schema.Database, []schema.Issue, error) {
	if len(sources) == 0 {
		return nil, nil, &schema.ValidationError{Issues: []schema.Issue{{Message: "the desired schema has no SQL files"}}}
	}

	files := make([]*sourceFile, len(sources))
	trees := make([]*pg.ParseResult, len(sources))
	var issues []schema.Issue
	for i, src := range sources {
		files[i] = newSourceFile(src)
		tree, fileIssues := parseFile(files[i])
		trees[i] = tree
		issues = append(issues, fileIssues...)
	}
	// Interpreting files after a syntax error would mostly report its
	// consequences (missing tables), so syntax is checked for every file first.
	if len(issues) > 0 {
		return nil, nil, &schema.ValidationError{Issues: issues}
	}

	in := newInterpreter()
	statements := 0
	for i, tree := range trees {
		in.file = files[i]
		for _, stmt := range tree.Stmts {
			statements++
			in.statement(stmt)
		}
	}
	if statements == 0 {
		in.errs = append(in.errs, schema.Issue{Message: "the desired schema contains no statements; an empty desired schema would mean dropping everything"})
	}
	// Checks run in PostgreSQL's order, not the reading order: sort the
	// issues by file, then line and column.
	sortIssues(in.errs, sources)
	sortIssues(in.warns, sources)
	if len(in.errs) > 0 {
		return nil, nil, &schema.ValidationError{Issues: in.errs}
	}
	return in.database(), in.warns, nil
}

// sortIssues orders issues by the position of their file in sources, then
// by line and column. Issues without a file come last.
func sortIssues(issues []schema.Issue, sources []Source) {
	order := make(map[string]int, len(sources))
	for i, src := range sources {
		order[src.Name] = i
	}
	rank := func(issue schema.Issue) int {
		if i, ok := order[issue.File]; ok && issue.File != "" {
			return i
		}
		return len(sources)
	}
	slices.SortStableFunc(issues, func(a, b schema.Issue) int {
		return cmp.Or(cmp.Compare(rank(a), rank(b)), cmp.Compare(a.Line, b.Line), cmp.Compare(a.Column, b.Column))
	})
}

// parseFile checks the encoding of a file and parses it.
func parseFile(f *sourceFile) (*pg.ParseResult, []schema.Issue) {
	issueAt := func(offset int, format string, args ...any) []schema.Issue {
		return []schema.Issue{{Position: f.position(offset), Message: fmt.Sprintf(format, args...)}}
	}
	if i := strings.IndexByte(f.text, 0); i >= 0 {
		// pg_query reads C strings: everything after a NUL byte would be ignored.
		return nil, issueAt(i, "the file contains a NUL byte")
	}
	if !utf8.ValidString(f.text) {
		return nil, issueAt(firstInvalidUTF8(f.text), "the file is not valid UTF-8")
	}

	tree, err := pg.Parse(f.text)
	if err != nil {
		var syntaxErr *pgparser.Error
		if errors.As(err, &syntaxErr) && syntaxErr.Cursorpos > 0 {
			return nil, issueAt(f.runeOffset(syntaxErr.Cursorpos-1), "%s", syntaxErr.Message)
		}
		return nil, issueAt(0, "%v", err)
	}
	if issues := checkIdentifierLengths(f); len(issues) > 0 {
		return nil, issues
	}
	return tree, nil
}

func firstInvalidUTF8(s string) int {
	for i, r := range s {
		if r == utf8.RuneError {
			if _, size := utf8.DecodeRuneInString(s[i:]); size <= 1 {
				return i
			}
		}
	}
	return len(s)
}

// checkIdentifierLengths reports identifiers longer than PostgreSQL's limit.
// PostgreSQL, and pg_query with it, silently truncates them, so the parse
// tree no longer shows the problem: the source tokens are checked instead.
func checkIdentifierLengths(f *sourceFile) []schema.Issue {
	scan, err := pg.Scan(f.text)
	if err != nil {
		return []schema.Issue{{Position: f.position(0), Message: err.Error()}}
	}
	var issues []schema.Issue
	for _, tok := range scan.Tokens {
		if tok.Token != pg.Token_IDENT {
			continue
		}
		raw := f.text[tok.Start:tok.End]
		name := raw
		if strings.HasPrefix(raw, `"`) && len(raw) >= 2 {
			name = strings.ReplaceAll(raw[1:len(raw)-1], `""`, `"`)
		}
		if len(name) > maxIdentifierLength {
			issues = append(issues, schema.Issue{
				Position: f.position(int(tok.Start)),
				Message: fmt.Sprintf("identifier %s is %d bytes long; PostgreSQL truncates identifiers to %d bytes, so the object would be named %q",
					raw, len(name), maxIdentifierLength, clipUTF8(name, maxIdentifierLength)),
			})
		}
	}
	return issues
}
