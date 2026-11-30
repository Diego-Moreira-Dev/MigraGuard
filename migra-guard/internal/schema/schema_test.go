package schema

import "testing"

func intp(n int) *int { return &n }

func TestDataTypeString(t *testing.T) {
	t.Parallel()
	tests := []struct {
		typ  DataType
		want string
	}{
		{DataType{Name: "integer"}, "integer"},
		{DataType{Name: "integer", Array: true}, "integer[]"},
		{DataType{Name: "character varying"}, "character varying"},
		{DataType{Name: "character varying", Length: intp(50)}, "character varying(50)"},
		{DataType{Name: "character", Length: intp(1)}, "character(1)"},
		{DataType{Name: "numeric"}, "numeric"},
		{DataType{Name: "numeric", Precision: intp(10), Scale: intp(2)}, "numeric(10,2)"},
		{DataType{Name: "timestamp without time zone"}, "timestamp without time zone"},
		{DataType{Name: "timestamp with time zone", Precision: intp(3)}, "timestamp(3) with time zone"},
		{DataType{Name: "text", Array: true}, "text[]"},
	}
	for _, tt := range tests {
		if got := tt.typ.String(); got != tt.want {
			t.Errorf("String() = %q, want %q", got, tt.want)
		}
	}
}

func TestDataTypeEqual(t *testing.T) {
	t.Parallel()
	a := DataType{Name: "numeric", Precision: intp(10), Scale: intp(2)}
	if !a.Equal(DataType{Name: "numeric", Precision: intp(10), Scale: intp(2)}) {
		t.Error("identical types are not equal")
	}
	for _, b := range []DataType{
		{Name: "numeric"},
		{Name: "numeric", Precision: intp(10), Scale: intp(3)},
		{Name: "numeric", Precision: intp(10), Scale: intp(2), Array: true},
		{Name: "integer"},
	} {
		if a.Equal(b) {
			t.Errorf("%s equals %s", a, b)
		}
	}
}

func TestIssueString(t *testing.T) {
	t.Parallel()
	issue := Issue{Position: Position{File: "schema/001.sql", Line: 3, Column: 7}, Message: "boom"}
	if got := issue.String(); got != "schema/001.sql:3:7: boom" {
		t.Errorf("String() = %q", got)
	}
	err := &ValidationError{Issues: []Issue{issue, {Message: "no files"}}}
	if want := "invalid schema:\n  - schema/001.sql:3:7: boom\n  - no files"; err.Error() != want {
		t.Errorf("Error() = %q, want %q", err.Error(), want)
	}
}
