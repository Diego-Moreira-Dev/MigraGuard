package parser

import (
	"strings"

	pg "github.com/pganalyze/pg_query_go/v6"

	"github.com/migraguard/migra-guard/internal/postgres/pgtypes"
	"github.com/migraguard/migra-guard/internal/schema"
)

// serialTypes maps the serial pseudo-types to the internal name of the
// integer type they expand to.
var serialTypes = map[string]string{
	"smallserial": "int2",
	"serial2":     "int2",
	"serial":      "int4",
	"serial4":     "int4",
	"bigserial":   "int8",
	"serial8":     "int8",
}

// typeSpec is a supported type as written in the parse tree. SQL keywords
// arrive already translated by the grammar (INTEGER becomes pg_catalog.int4,
// VARCHAR pg_catalog.varchar, CHAR(n) pg_catalog.bpchar).
type typeSpec struct {
	pgtypes.Type
	serial bool // an integer type with an owned sequence
}

func lookupType(name string) (typeSpec, bool) {
	if internal, ok := serialTypes[name]; ok {
		t, _ := pgtypes.Lookup(internal)
		return typeSpec{Type: t, serial: true}, true
	}
	t, ok := pgtypes.Lookup(name)
	return typeSpec{Type: t}, ok
}

// displayNames spells, for messages, pg_catalog types that the grammar
// produces from SQL keywords.
var displayNames = map[string]string{
	"float4":   "real",
	"float8":   "double precision",
	"time":     "time",
	"timetz":   "time with time zone",
	"interval": "interval",
	"bit":      "bit",
	"varbit":   "bit varying",
}

// PostgreSQL limits.
const (
	maxCharLength       = 10485760
	maxNumericPrecision = 1000
	maxNumericScale     = 1000
	maxTimePrecision    = 6
)

// dataType converts a type name to the model. serial reports a serial
// pseudo-type; ok is false when an error was reported.
func (in *interpreter) dataType(tn *pg.TypeName) (typ schema.DataType, serial, ok bool) {
	if !in.checkClauses(tn, tn.Location, "a column type", "names", "typmods", "typemod", "array_bounds") {
		return typ, false, false
	}
	names := stringList(tn.Names)
	written := strings.Join(names, ".")
	base, qualified := names[len(names)-1], len(names) > 1
	if qualified && (len(names) != 2 || names[0] != "pg_catalog") {
		in.errorAt(tn.Location, "type %s is not supported: user-defined types are not supported yet (supported types: %s)", written, pgtypes.Supported)
		return typ, false, false
	}
	spec, found := lookupType(base)
	// PostgreSQL recognizes serial only when it is written unqualified.
	if !found || (spec.serial && qualified) || tn.Typemod != -1 {
		if display, ok := displayNames[base]; ok && qualified {
			written = display
		}
		in.errorAt(tn.Location, "type %s is not supported (supported types: %s)", written, pgtypes.Supported)
		return typ, false, false
	}

	typ = schema.DataType{Name: spec.Name, Array: len(tn.ArrayBounds) > 0}
	if typ.Array && spec.serial {
		in.errorAt(tn.Location, "array of serial is not implemented")
		return typ, false, false
	}
	for _, bound := range tn.ArrayBounds {
		if bound.GetInteger().GetIval() != -1 {
			in.warnAt(tn.Location, "array sizes are not enforced by PostgreSQL; %s is the same type without them", typ)
			break
		}
	}

	mods, ok := in.typeModifierValues(tn)
	if !ok {
		return typ, false, false
	}
	if !in.applyModifiers(&typ, spec, mods, tn.Location) {
		return typ, false, false
	}
	return typ, spec.serial, true
}

// typeModifierValues returns the integer modifiers of a type, such as 50 in
// varchar(50).
func (in *interpreter) typeModifierValues(tn *pg.TypeName) ([]int, bool) {
	values := make([]int, 0, len(tn.Typmods))
	for _, mod := range tn.Typmods {
		ival := mod.GetAConst().GetIval()
		if ival == nil {
			in.errorAt(tn.Location, "type modifiers must be integer constants")
			return nil, false
		}
		values = append(values, int(ival.Ival))
	}
	return values, true
}

func (in *interpreter) applyModifiers(typ *schema.DataType, spec typeSpec, mods []int, loc int32) bool {
	fail := func(format string, args ...any) bool {
		in.errorAt(loc, format, args...)
		return false
	}
	switch {
	case len(mods) == 0:
		if spec.Name == "character" {
			// Only an explicitly written "bpchar" can lack a length: CHAR alone means char(1).
			return fail("type bpchar without a length is not supported; use char(n)")
		}
		return true
	case spec.Modifiers == pgtypes.None:
		return fail("type %s does not accept modifiers", spec.Name)
	}

	switch spec.Modifiers {
	case pgtypes.Length:
		if len(mods) != 1 || mods[0] < 1 || mods[0] > maxCharLength {
			return fail("length for type %s must be between 1 and %d", spec.Name, maxCharLength)
		}
		typ.Length = &mods[0]
	case pgtypes.Numeric:
		if len(mods) > 2 {
			return fail("invalid NUMERIC type modifier: expected numeric(precision) or numeric(precision, scale)")
		}
		if mods[0] < 1 || mods[0] > maxNumericPrecision {
			return fail("NUMERIC precision %d must be between 1 and %d", mods[0], maxNumericPrecision)
		}
		scale := 0 // numeric(p) means numeric(p,0)
		if len(mods) == 2 {
			scale = mods[1]
		}
		if scale < -maxNumericScale || scale > maxNumericScale {
			return fail("NUMERIC scale %d must be between %d and %d", scale, -maxNumericScale, maxNumericScale)
		}
		typ.Precision, typ.Scale = &mods[0], &scale
	case pgtypes.TimePrecision:
		if len(mods) != 1 || mods[0] < 0 || mods[0] > maxTimePrecision {
			// PostgreSQL silently reduces a larger precision to 6.
			return fail("timestamp precision must be between 0 and %d", maxTimePrecision)
		}
		typ.Precision = &mods[0]
	}
	return true
}

// isIntegerType reports whether a type can be an identity column.
func isIntegerType(typ schema.DataType) bool {
	switch typ.Name {
	case "smallint", "integer", "bigint":
		return !typ.Array
	}
	return false
}

// typeCategory groups types whose values PostgreSQL can compare for foreign
// keys without an explicit cast. Different categories are incompatible.
func typeCategory(typ schema.DataType) string {
	category := typ.Name
	switch typ.Name {
	case "smallint", "integer", "bigint", "numeric":
		category = "numeric"
	case "character varying", "character", "text":
		category = "string"
	case "timestamp without time zone", "timestamp with time zone", "date":
		category = "datetime"
	}
	if typ.Array {
		category += "[]"
	}
	return category
}

// stringList returns the values of a list of String nodes.
func stringList(nodes []*pg.Node) []string {
	values := make([]string, 0, len(nodes))
	for _, n := range nodes {
		values = append(values, n.GetString_().GetSval())
	}
	return values
}
