package parser

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/migraguard/migra-guard/internal/schema"
)

// errorCase is one case of testdata/errors.sql.
type errorCase struct {
	name     string
	postgres string // "rejects", "accepts" or "varies"
	why      string
	want     []wantedIssue
	sql      string
}

type wantedIssue struct {
	line, column int
	text         string
}

func (w wantedIssue) String() string { return fmt.Sprintf("%d:%d: %s", w.line, w.column, w.text) }

// readErrorCases parses testdata/errors.sql (see the format described at the
// top of that file).
func readErrorCases(t *testing.T) []errorCase {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", "errors.sql"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	var cases []errorCase
	var current *errorCase
	var sql strings.Builder
	flush := func() {
		if current != nil {
			current.sql = strings.TrimSpace(sql.String()) + "\n"
			cases = append(cases, *current)
		}
		sql.Reset()
	}
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		switch {
		case strings.HasPrefix(line, "-- case: "):
			flush()
			current = &errorCase{name: strings.TrimPrefix(line, "-- case: ")}
		case current == nil:
			// header comments
		case strings.HasPrefix(line, "-- postgres: "):
			current.postgres = strings.TrimPrefix(line, "-- postgres: ")
		case strings.HasPrefix(line, "-- why: "):
			current.why = strings.TrimPrefix(line, "-- why: ")
		case strings.HasPrefix(line, "-- want: "):
			current.want = append(current.want, parseWanted(t, strings.TrimPrefix(line, "-- want: ")))
		default:
			sql.WriteString(line)
			sql.WriteByte('\n')
		}
	}
	flush()
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	return cases
}

func parseWanted(t *testing.T, s string) wantedIssue {
	t.Helper()
	position, text, ok := strings.Cut(s, ": ")
	lineText, columnText, ok2 := strings.Cut(position, ":")
	line, err1 := strconv.Atoi(lineText)
	column, err2 := strconv.Atoi(columnText)
	if !ok || !ok2 || err1 != nil || err2 != nil {
		t.Fatalf("malformed want line %q", s)
	}
	return wantedIssue{line: line, column: column, text: text}
}

func TestErrorCases(t *testing.T) {
	t.Parallel()
	cases := readErrorCases(t)
	if len(cases) < 40 {
		t.Fatalf("only %d error cases read", len(cases))
	}
	seen := make(map[string]bool)
	for _, tc := range cases {
		if seen[tc.name] {
			t.Fatalf("duplicate case name %q", tc.name)
		}
		seen[tc.name] = true
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			switch {
			case tc.postgres != "rejects" && tc.postgres != "accepts" && tc.postgres != "varies":
				t.Fatalf("postgres: must be rejects, accepts or varies, got %q", tc.postgres)
			case tc.postgres != "rejects" && tc.why == "":
				t.Fatal("a case PostgreSQL does not always reject needs a why: line")
			case len(tc.want) == 0:
				t.Fatal("no want: line")
			}
			_, _, err := Parse([]Source{{Name: "case.sql", SQL: tc.sql}})
			var verr *schema.ValidationError
			if !errors.As(err, &verr) {
				t.Fatalf("Parse error = %v, want a *schema.ValidationError", err)
			}
			if len(verr.Issues) != len(tc.want) {
				t.Fatalf("got %d issues, want %d:\n%s", len(verr.Issues), len(tc.want), formatIssues(verr.Issues))
			}
			for i, want := range tc.want {
				got := verr.Issues[i]
				if got.Line != want.line || got.Column != want.column || !strings.Contains(got.Message, want.text) {
					t.Errorf("issue %d = %s\nwant %s", i, got, want)
				}
			}
		})
	}
}

func formatIssues(issues []schema.Issue) string {
	lines := make([]string, len(issues))
	for i, issue := range issues {
		lines[i] = fmt.Sprintf("  %d:%d: %s", issue.Line, issue.Column, issue.Message)
	}
	return strings.Join(lines, "\n")
}
