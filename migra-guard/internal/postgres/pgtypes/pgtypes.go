// Package pgtypes converts PostgreSQL types and catalog codes to the schema
// model. The parser and introspection share it, so that both sides of a
// comparison describe the database identically.
package pgtypes

import "github.com/migraguard/migra-guard/internal/schema"

// Modifiers tells which type modifiers a type accepts.
type Modifiers int

const (
	// None means the type accepts no modifier.
	None Modifiers = iota
	// Length is the maximum length of varchar(n) and char(n).
	Length
	// Numeric is the precision and scale of numeric(p,s).
	Numeric
	// TimePrecision is the fractional seconds precision of timestamp(p).
	TimePrecision
)

// Type is a supported built-in type.
type Type struct {
	// Name is the canonical name, as PostgreSQL's format_type prints it.
	Name      string
	Modifiers Modifiers
}

// builtins maps internal type names (pg_type.typname) to supported types.
var builtins = map[string]Type{
	"int2":        {Name: "smallint"},
	"int4":        {Name: "integer"},
	"int8":        {Name: "bigint"},
	"bool":        {Name: "boolean"},
	"varchar":     {Name: "character varying", Modifiers: Length},
	"bpchar":      {Name: "character", Modifiers: Length},
	"text":        {Name: "text"},
	"uuid":        {Name: "uuid"},
	"date":        {Name: "date"},
	"timestamp":   {Name: "timestamp without time zone", Modifiers: TimePrecision},
	"timestamptz": {Name: "timestamp with time zone", Modifiers: TimePrecision},
	"numeric":     {Name: "numeric", Modifiers: Numeric},
	"json":        {Name: "json"},
	"jsonb":       {Name: "jsonb"},
}

// Supported lists the supported types for messages.
const Supported = "smallint, integer, bigint, smallserial, serial, bigserial, boolean, varchar, char, text, uuid, date, timestamp, timestamptz, numeric, json, jsonb, and arrays of these"

// Lookup returns the supported type whose internal name is typname.
func Lookup(typname string) (Type, bool) {
	t, ok := builtins[typname]
	return t, ok
}

// varHeaderSize is PostgreSQL's VARHDRSZ, added to lengths and numeric
// modifiers in atttypmod.
const varHeaderSize = 4

// FromCatalog converts a column type read from the catalog: the internal name
// of the type (or of the element type, for an array), the attribute's
// atttypmod and whether the column is an array. It reports false for an
// unsupported type.
func FromCatalog(typname string, typmod int32, array bool) (schema.DataType, bool) {
	t, ok := Lookup(typname)
	if !ok {
		return schema.DataType{}, false
	}
	typ := schema.DataType{Name: t.Name, Array: array}
	switch t.Modifiers {
	case Length:
		if typmod >= varHeaderSize {
			typ.Length = intPtr(int(typmod - varHeaderSize))
		}
	case Numeric:
		if typmod >= varHeaderSize {
			mod := typmod - varHeaderSize
			precision := int((mod >> 16) & 0xffff)
			// Since PostgreSQL 15 the scale is an 11-bit signed number.
			scale := int(((mod & 0x7ff) ^ 1024) - 1024)
			typ.Precision, typ.Scale = &precision, &scale
		}
	case TimePrecision:
		if typmod >= 0 {
			typ.Precision = intPtr(int(typmod))
		}
	}
	return typ, true
}

func intPtr(n int) *int { return &n }

// ReferentialAction converts a foreign key action code, as stored in
// pg_constraint.confupdtype/confdeltype and in the parse tree.
func ReferentialAction(code string) (schema.Action, bool) {
	action, ok := map[string]schema.Action{
		"a": schema.ActionNoAction,
		"r": schema.ActionRestrict,
		"c": schema.ActionCascade,
		"n": schema.ActionSetNull,
		"d": schema.ActionSetDefault,
	}[code]
	return action, ok
}

// MatchType converts a foreign key match code (pg_constraint.confmatchtype).
// MATCH PARTIAL ("p") is not implemented by PostgreSQL.
func MatchType(code string) (schema.Match, bool) {
	match, ok := map[string]schema.Match{"s": schema.MatchSimple, "f": schema.MatchFull}[code]
	return match, ok
}
