package parser

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	pg "github.com/pganalyze/pg_query_go/v6"

	"github.com/migraguard/migra-guard/internal/schema"
)

// parseIssues parses sources that must be invalid and returns the issues.
func parseIssues(t *testing.T, sources ...Source) []schema.Issue {
	t.Helper()
	_, _, err := Parse(sources)
	var verr *schema.ValidationError
	if !errors.As(err, &verr) {
		t.Fatalf("Parse error = %v, want a *schema.ValidationError", err)
	}
	return verr.Issues
}

func TestParseRequiresSources(t *testing.T) {
	t.Parallel()
	issues := parseIssues(t)
	if len(issues) != 1 || !strings.Contains(issues[0].Message, "no SQL files") {
		t.Errorf("issues = %v", issues)
	}
}

func TestParseFilesInOrder(t *testing.T) {
	t.Parallel()
	general := Source{Name: "schema/001_general.sql", SQL: "CREATE SCHEMA general;\nCREATE TABLE general.site (site_id serial PRIMARY KEY);\n"}
	user := Source{Name: "schema/002_user.sql", SQL: "CREATE TABLE department (site_id int REFERENCES general.site);\n"}

	db, warnings, err := Parse([]Source{general, user})
	if err != nil || len(warnings) != 0 {
		t.Fatalf("Parse = %v, warnings %v", err, warnings)
	}
	if got := len(db.Schemas); got != 2 {
		t.Errorf("got %d schemas, want general and public", got)
	}

	// In the reverse order, the reference comes before the table, as it
	// would for PostgreSQL running the files in this order.
	issues := parseIssues(t, user, general)
	if len(issues) != 1 || issues[0].File != "schema/002_user.sql" || !strings.Contains(issues[0].Message, `schema "general" does not exist`) {
		t.Errorf("issues = %v", issues)
	}
}

func TestIssuesAreSortedByFileAndPosition(t *testing.T) {
	t.Parallel()
	issues := parseIssues(t,
		Source{Name: "b.sql", SQL: "CREATE TABLE t (a real,\n b real);\n"},
		Source{Name: "a.sql", SQL: "CREATE VIEW v AS SELECT 1;\n"},
	)
	var got []string
	for _, issue := range issues {
		got = append(got, issue.Position.String())
	}
	// Files keep the order they were given in; positions are ascending.
	if want := []string{"b.sql:1:19", "b.sql:2:4", "a.sql:1:1"}; !slices.Equal(got, want) {
		t.Errorf("positions = %v, want %v", got, want)
	}
}

func TestSyntaxErrorsInEveryFileAreReported(t *testing.T) {
	t.Parallel()
	issues := parseIssues(t,
		Source{Name: "a.sql", SQL: "CREATE TABLE a (x int,);\n"},
		Source{Name: "b.sql", SQL: "CREATE TABLE b (y int);\n"},
		Source{Name: "c.sql", SQL: "CREAT TABLE c (z int);\n"},
	)
	if len(issues) != 2 || issues[0].File != "a.sql" || issues[1].File != "c.sql" {
		t.Errorf("issues = %v", issues)
	}
}

func TestSourceEncoding(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		sql  string
		want string // position and message of the single issue
	}{
		{"NUL byte", "CREATE TABLE t (a int);\x00 DROP TABLE t;", "f.sql:1:24: the file contains a NUL byte"},
		{"invalid UTF-8", "CREATE TABLE t (\xff int);", "f.sql:1:17: the file is not valid UTF-8"},
		{"syntax error after multibyte characters", "CREATE TABLE é (x int,, y int);", "f.sql:1:23: syntax error at or near \",\""},
		{"syntax error on a later line", "CREATE TABLE t (\n  a int\n  b int);", "f.sql:3:3: syntax error at or near \"b\""},
	}
	for _, tt := range tests {
		issues := parseIssues(t, Source{Name: "f.sql", SQL: tt.sql})
		if len(issues) != 1 || issues[0].String() != tt.want {
			t.Errorf("%s: issues = %v, want [%s]", tt.name, issues, tt.want)
		}
	}
}

func TestByteOrderMarkIsIgnored(t *testing.T) {
	t.Parallel()
	db, _, err := Parse([]Source{{Name: "bom.sql", SQL: "\xEF\xBB\xBFCREATE TABLE t (a int);\n"}})
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if source := db.Schemas[0].Tables[0].Source; source.Line != 1 || source.Column != 14 {
		t.Errorf("table position = %v, want 1:14 (the BOM does not count)", source)
	}
}

func TestStatementPositionSkipsComments(t *testing.T) {
	t.Parallel()
	sql := "CREATE TABLE t (a int);\n-- comment\n/* outer /* nested */ still a comment */\n  CREATE VIEW v AS SELECT 1;\n"
	issues := parseIssues(t, Source{Name: "f.sql", SQL: sql})
	if len(issues) != 1 || issues[0].Line != 4 || issues[0].Column != 3 {
		t.Errorf("issues = %v, want one at 4:3", issues)
	}
}

func TestUnhandledClausesAreReported(t *testing.T) {
	t.Parallel()
	issues := parseIssues(t, Source{Name: "f.sql", SQL: "CREATE TABLE t (a int) TABLESPACE fast;\n"})
	if len(issues) != 1 || !strings.Contains(issues[0].Message, "TABLESPACE is not supported in CREATE TABLE") {
		t.Errorf("issues = %v", issues)
	}
	// Fields the guard does not know get a generic but explicit message.
	tree, err := pg.Parse("CREATE TABLE t (a int)")
	if err != nil {
		t.Fatal(err)
	}
	stmt := tree.Stmts[0].Stmt.GetCreateStmt()
	if got := unhandledFields(stmt, []string{"relation", "table_elts"}); !slices.Equal(got, []string{"oncommit"}) {
		t.Errorf("unhandledFields = %v, want [oncommit] (location fields are ignored)", got)
	}
	if got := clauseName("unknown_field"); got != "the clause unknown_field" {
		t.Errorf("clauseName = %q", got)
	}
}

func TestMakeObjectName(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("a", 60)
	tests := []struct {
		name1, name2, label string
		want                string
	}{
		{"site", "", "pkey", "site_pkey"},
		{"department", "site_id", "fkey", "department_site_id_fkey"},
		{long, "id", "seq", strings.Repeat("a", 56) + "_id_seq"},
		{long, long, "key", strings.Repeat("a", 29) + "_" + strings.Repeat("a", 29) + "_key"},
		// Truncation never splits a multibyte character.
		{strings.Repeat("é", 40), "", "pkey", strings.Repeat("é", 29) + "_pkey"},
	}
	for _, tt := range tests {
		got := makeObjectName(tt.name1, tt.name2, tt.label)
		if got != tt.want {
			t.Errorf("makeObjectName(%q, %q, %q) = %q, want %q", tt.name1, tt.name2, tt.label, got, tt.want)
		}
		if len(got) > maxIdentifierLength {
			t.Errorf("%q is longer than %d bytes", got, maxIdentifierLength)
		}
	}
}

func TestNameAddition(t *testing.T) {
	t.Parallel()
	if got := nameAddition([]string{"a", "b", "c"}); got != "a_b_c" {
		t.Errorf("nameAddition = %q", got)
	}
	// It stops after the name that reaches 64 bytes.
	names := []string{strings.Repeat("x", 40), strings.Repeat("y", 40), "z"}
	if got, want := nameAddition(names), names[0]+"_"+names[1]; got != want {
		t.Errorf("nameAddition = %q, want %q", got, want)
	}
}

func TestIndexColumnNames(t *testing.T) {
	t.Parallel()
	got := indexColumnNames([]string{"a", "", "", "a", "lower"})
	if want := []string{"a", "expr", "expr1", "a1", "lower"}; !slices.Equal(got, want) {
		t.Errorf("indexColumnNames = %v, want %v", got, want)
	}
}

func TestFigureColname(t *testing.T) {
	t.Parallel()
	tests := map[string]string{
		"lower(name)":            "lower",
		"public.lower(name)":     "lower",
		"name":                   "name",
		"t.name":                 "name",
		"payload ->> 'k'":        "",
		"name::text":             "name",
		"(1 + 2)::bigint":        "int8",
		"coalesce(a, b)":         "coalesce",
		"greatest(a, b)":         "greatest",
		"CASE WHEN a THEN 1 END": "case",
		"CURRENT_TIMESTAMP(3)":   "current_timestamp",
		"nullif(a, b)":           "nullif",
		"(row_data).field":       "field",
		"ARRAY[a, b]":            "array",
	}
	for expr, want := range tests {
		tree, err := pg.Parse("SELECT " + expr)
		if err != nil {
			t.Fatalf("%s: %v", expr, err)
		}
		node := tree.Stmts[0].Stmt.GetSelectStmt().TargetList[0].GetResTarget().Val
		if got, _ := figureColname(node); got != want {
			t.Errorf("figureColname(%s) = %q, want %q", expr, got, want)
		}
	}
}

func TestQuoting(t *testing.T) {
	t.Parallel()
	idents := map[string]string{
		"site":       "site",
		"site_id2":   "site_id2",
		"user":       `"user"`, // reserved keyword
		"name":       "name",   // unreserved keyword
		"integer":    `"integer"`,
		"siteId":     `"siteId"`,
		"2fa":        `"2fa"`,
		`say"hi`:     `"say""hi"`,
		"with space": `"with space"`,
	}
	for in, want := range idents {
		if got := quoteIdent(in); got != want {
			t.Errorf("quoteIdent(%q) = %s, want %s", in, got, want)
		}
	}
	literals := map[string]string{
		"plain":   "'plain'",
		"it's":    "'it''s'",
		`back\sl`: `E'back\\sl'`,
	}
	for in, want := range literals {
		if got := quoteLiteral(in); got != want {
			t.Errorf("quoteLiteral(%q) = %s, want %s", in, got, want)
		}
	}
}

func BenchmarkParse(b *testing.B) {
	// A schema of 200 tables, each referencing the previous one.
	var sql strings.Builder
	sql.WriteString("CREATE SCHEMA app;\n")
	for i := range 200 {
		sql.WriteString("CREATE TABLE app.t")
		sql.WriteString(strings.Repeat("x", i%5))
		sql.WriteString(strconv.Itoa(i))
		sql.WriteString(" (id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, name varchar(100) NOT NULL UNIQUE, price numeric(10,2) CHECK (price >= 0), created_at timestamptz NOT NULL DEFAULT now()")
		if i > 0 {
			sql.WriteString(", parent_id bigint REFERENCES app.t" + strings.Repeat("x", (i-1)%5) + strconv.Itoa(i-1))
		}
		sql.WriteString(");\n")
	}
	sources := []Source{{Name: "bench.sql", SQL: sql.String()}}
	b.ResetTimer()
	for b.Loop() {
		if _, _, err := Parse(sources); err != nil {
			b.Fatal(err)
		}
	}
}
