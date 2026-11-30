package parser

import (
	"slices"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// clauseNames maps parse tree fields to the SQL clauses they come from, for
// error messages.
var clauseNames = map[string]string{
	"access_method":          "USING (table access method)",
	"alias":                  "an alias",
	"authrole":               "AUTHORIZATION",
	"catalogname":            "a database name qualifier",
	"coll_clause":            "COLLATE",
	"collation":              "COLLATE",
	"compression":            "COMPRESSION",
	"constraints":            "inherited constraints",
	"exclusions":             "EXCLUDE",
	"fdwoptions":             "OPTIONS",
	"fk_del_set_cols":        "ON DELETE SET NULL/SET DEFAULT with a column list",
	"including":              "INCLUDE",
	"index_including_params": "INCLUDE",
	"indexname":              "USING INDEX",
	"indexspace":             "USING INDEX TABLESPACE",
	"inh_relations":          "INHERITS",
	"is_no_inherit":          "NO INHERIT",
	"name":                   "a name",
	"nulls_not_distinct":     "NULLS NOT DISTINCT",
	"of_typename":            "OF type",
	"opclass":                "an operator class",
	"opclassopts":            "operator class options",
	"options":                "WITH (...) options",
	"partbound":              "PARTITION OF",
	"partspec":               "PARTITION BY",
	"pct_type":               "%TYPE",
	"schema_elts":            "schema elements (CREATE SCHEMA ... CREATE TABLE ...)",
	"setof":                  "SETOF",
	"skip_validation":        "NOT VALID",
	"storage":                "STORAGE",
	"storage_name":           "STORAGE",
	"table_space":            "TABLESPACE",
	"tablespacename":         "TABLESPACE",
}

func clauseName(field string) string {
	if name, ok := clauseNames[field]; ok {
		return name
	}
	return "the clause " + field
}

// unhandledFields returns the fields set in m, other than its location, that
// are not listed in handled.
//
// The interpreter calls it for every parse tree node it accepts. Any syntax
// it does not handle explicitly, including syntax added by future PostgreSQL
// versions, is therefore reported instead of being silently ignored.
func unhandledFields(m proto.Message, handled []string) []string {
	var fields []string
	m.ProtoReflect().Range(func(fd protoreflect.FieldDescriptor, _ protoreflect.Value) bool {
		name := string(fd.Name())
		if name != "location" && !slices.Contains(handled, name) {
			fields = append(fields, name)
		}
		return true
	})
	return fields
}

// checkClauses reports, at loc, each clause of node that is not handled.
// what names the construct, for example "CREATE TABLE". It reports whether
// every clause is handled.
func (in *interpreter) checkClauses(node proto.Message, loc int32, what string, handled ...string) bool {
	unhandled := unhandledFields(node, handled)
	for _, field := range unhandled {
		in.errorAt(loc, "%s is not supported in %s", clauseName(field), what)
	}
	return len(unhandled) == 0
}
