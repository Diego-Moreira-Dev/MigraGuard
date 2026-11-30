// Package schema defines MigraGuard's engine-neutral model of a database
// schema.
//
// Both sides of a comparison are expressed in this model: the desired schema,
// interpreted from SQL files, and (from milestone 2) the current schema, read
// from a live database. The code that builds a model normalizes it (canonical
// type names, the names PostgreSQL gives to unnamed constraints, sorted
// collections), so that two models describing the same database are equal
// field by field, Source positions aside.
package schema

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Database is the set of schemas of a database.
type Database struct {
	// Schemas are ordered by name.
	Schemas []*Schema `json:"schemas"`
}

// Schema is a namespace of tables.
type Schema struct {
	Name string `json:"name"`
	// Tables are ordered by name.
	Tables []*Table `json:"tables"`
	// Source is where the schema is created, or nil for a schema that exists
	// without being created (PostgreSQL's "public").
	Source *Position `json:"source,omitempty"`
}

// Table is a table with its columns, constraints and indexes.
type Table struct {
	Schema string `json:"schema"`
	Name   string `json:"name"`
	// Columns are in definition order, which is significant.
	Columns    []*Column   `json:"columns"`
	PrimaryKey *PrimaryKey `json:"primary_key,omitempty"`
	// Uniques, Checks, ForeignKeys and Indexes are ordered by name. Indexes
	// lists the indexes that do not implement a constraint.
	Uniques     []*Unique     `json:"uniques,omitempty"`
	Checks      []*Check      `json:"checks,omitempty"`
	ForeignKeys []*ForeignKey `json:"foreign_keys,omitempty"`
	Indexes     []*Index      `json:"indexes,omitempty"`
	Source      *Position     `json:"source,omitempty"`
}

// QualifiedName returns "schema.table", unquoted, for messages.
func (t *Table) QualifiedName() string {
	return t.Schema + "." + t.Name
}

// Column returns the column named name, or nil.
func (t *Table) Column(name string) *Column {
	for _, c := range t.Columns {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// Column is a table column.
type Column struct {
	Name    string   `json:"name"`
	Type    DataType `json:"type"`
	NotNull bool     `json:"not_null"`
	// Default is the default expression, as normalized SQL, or "".
	Default string `json:"default,omitempty"`
	// Identity is set for identity columns.
	Identity Identity `json:"identity,omitempty"`
	// Generated is the expression of a stored generated column, or "".
	Generated string `json:"generated,omitempty"`
	// Sequence is the name of the sequence owned by the column (serial and
	// identity columns), in the table's schema, or "".
	Sequence string    `json:"sequence,omitempty"`
	Source   *Position `json:"source,omitempty"`
}

// Identity tells how an identity column generates values.
type Identity string

// Identity kinds; the zero value means the column is not an identity column.
const (
	IdentityAlways    Identity = "always"
	IdentityByDefault Identity = "by default"
)

// DataType is a column type.
type DataType struct {
	// Name is the canonical type name, such as "integer",
	// "character varying" or "timestamp with time zone".
	Name string `json:"name"`
	// Length is the maximum length of a character type, if limited.
	Length *int `json:"length,omitempty"`
	// Precision is the precision of numeric, or the fractional seconds
	// precision of a timestamp, if specified.
	Precision *int `json:"precision,omitempty"`
	// Scale is the scale of numeric, if a precision is specified.
	Scale *int `json:"scale,omitempty"`
	// Array marks an array of the type. PostgreSQL does not distinguish the
	// number of dimensions.
	Array bool `json:"array,omitempty"`
}

// String renders the type as PostgreSQL's format_type does, for example
// "character varying(50)", "numeric(10,2)" or "timestamp(3) with time zone".
func (t DataType) String() string {
	var b strings.Builder
	switch {
	case t.Name == "timestamp without time zone" || t.Name == "timestamp with time zone":
		b.WriteString("timestamp")
		if t.Precision != nil {
			fmt.Fprintf(&b, "(%d)", *t.Precision)
		}
		b.WriteString(strings.TrimPrefix(t.Name, "timestamp"))
	case t.Length != nil:
		fmt.Fprintf(&b, "%s(%d)", t.Name, *t.Length)
	case t.Precision != nil && t.Scale != nil:
		fmt.Fprintf(&b, "%s(%d,%d)", t.Name, *t.Precision, *t.Scale)
	case t.Precision != nil:
		fmt.Fprintf(&b, "%s(%d)", t.Name, *t.Precision)
	default:
		b.WriteString(t.Name)
	}
	if t.Array {
		b.WriteString("[]")
	}
	return b.String()
}

// Equal reports whether two types are the same.
func (t DataType) Equal(u DataType) bool {
	return t.Name == u.Name && t.Array == u.Array &&
		equalInt(t.Length, u.Length) && equalInt(t.Precision, u.Precision) && equalInt(t.Scale, u.Scale)
}

func equalInt(a, b *int) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

// PrimaryKey is a table's primary key constraint.
type PrimaryKey struct {
	Name              string    `json:"name"`
	Columns           []string  `json:"columns"`
	Deferrable        bool      `json:"deferrable,omitempty"`
	InitiallyDeferred bool      `json:"initially_deferred,omitempty"`
	Source            *Position `json:"source,omitempty"`
}

// Unique is a unique constraint.
type Unique struct {
	Name              string    `json:"name"`
	Columns           []string  `json:"columns"`
	Deferrable        bool      `json:"deferrable,omitempty"`
	InitiallyDeferred bool      `json:"initially_deferred,omitempty"`
	Source            *Position `json:"source,omitempty"`
}

// Check is a check constraint.
type Check struct {
	Name string `json:"name"`
	// Expression is the normalized SQL of the condition.
	Expression string    `json:"expression"`
	Source     *Position `json:"source,omitempty"`
}

// ForeignKey is a foreign key constraint.
type ForeignKey struct {
	Name              string    `json:"name"`
	Columns           []string  `json:"columns"`
	RefSchema         string    `json:"ref_schema"`
	RefTable          string    `json:"ref_table"`
	RefColumns        []string  `json:"ref_columns"`
	OnUpdate          Action    `json:"on_update"`
	OnDelete          Action    `json:"on_delete"`
	Match             Match     `json:"match"`
	Deferrable        bool      `json:"deferrable,omitempty"`
	InitiallyDeferred bool      `json:"initially_deferred,omitempty"`
	Source            *Position `json:"source,omitempty"`
}

// Action is a referential action of a foreign key.
type Action string

// Referential actions.
const (
	ActionNoAction   Action = "NO ACTION"
	ActionRestrict   Action = "RESTRICT"
	ActionCascade    Action = "CASCADE"
	ActionSetNull    Action = "SET NULL"
	ActionSetDefault Action = "SET DEFAULT"
)

// Match is the match type of a foreign key.
type Match string

// Foreign key match types.
const (
	MatchSimple Match = "SIMPLE"
	MatchFull   Match = "FULL"
)

// Index is an index that does not implement a constraint.
type Index struct {
	Name   string `json:"name"`
	Unique bool   `json:"unique,omitempty"`
	// Method is the access method, such as "btree" or "gin".
	Method string     `json:"method"`
	Keys   []IndexKey `json:"keys"`
	// Where is the predicate of a partial index, as normalized SQL, or "".
	Where  string    `json:"where,omitempty"`
	Source *Position `json:"source,omitempty"`
}

// IndexKey is one key of an index: a column or an expression.
type IndexKey struct {
	Column     string `json:"column,omitempty"`
	Expression string `json:"expression,omitempty"`
	Descending bool   `json:"descending,omitempty"`
	// NullsFirst is always set explicitly: PostgreSQL's default is NULLS
	// LAST for ascending keys and NULLS FIRST for descending ones.
	NullsFirst bool `json:"nulls_first,omitempty"`
}

// Position is a location in a source file.
type Position struct {
	// File is the path of the file, relative to the project directory and
	// slash-separated when possible.
	File string `json:"file"`
	// Line and Column are 1-based; Column counts characters, not bytes.
	Line   int `json:"line"`
	Column int `json:"column"`
}

// String formats the position as "file:line:column".
func (p Position) String() string {
	return p.File + ":" + strconv.Itoa(p.Line) + ":" + strconv.Itoa(p.Column)
}

// Normalize puts the model in its canonical form, so that models built in
// any order compare equal: collections are sorted as documented on each
// type, required collections are non-nil and optional ones are nil when
// empty.
func (db *Database) Normalize() {
	if db.Schemas == nil {
		db.Schemas = []*Schema{}
	}
	sortByName(db.Schemas, func(s *Schema) string { return s.Name })
	for _, s := range db.Schemas {
		if s.Tables == nil {
			s.Tables = []*Table{}
		}
		sortByName(s.Tables, func(t *Table) string { return t.Name })
		for _, t := range s.Tables {
			t.normalize()
		}
	}
}

func (t *Table) normalize() {
	if t.Columns == nil {
		t.Columns = []*Column{}
	}
	t.Uniques = nilIfEmpty(t.Uniques)
	t.Checks = nilIfEmpty(t.Checks)
	t.ForeignKeys = nilIfEmpty(t.ForeignKeys)
	t.Indexes = nilIfEmpty(t.Indexes)
	sortByName(t.Uniques, func(u *Unique) string { return u.Name })
	sortByName(t.Checks, func(c *Check) string { return c.Name })
	sortByName(t.ForeignKeys, func(f *ForeignKey) string { return f.Name })
	sortByName(t.Indexes, func(i *Index) string { return i.Name })
}

func sortByName[T any](items []T, name func(T) string) {
	slices.SortFunc(items, func(a, b T) int { return strings.Compare(name(a), name(b)) })
}

func nilIfEmpty[T any](items []T) []T {
	if len(items) == 0 {
		return nil
	}
	return items
}

// Schema returns the schema named name, or nil.
func (db *Database) Schema(name string) *Schema {
	for _, s := range db.Schemas {
		if s.Name == name {
			return s
		}
	}
	return nil
}

// Table returns the table named name, or nil.
func (s *Schema) Table(name string) *Table {
	for _, t := range s.Tables {
		if t.Name == name {
			return t
		}
	}
	return nil
}
