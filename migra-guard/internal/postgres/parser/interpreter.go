package parser

import (
	"cmp"
	"fmt"
	"strings"

	pg "github.com/pganalyze/pg_query_go/v6"

	"github.com/migraguard/migra-guard/internal/schema"
)

// defaultSchema is where unqualified names are created and looked up. It is
// PostgreSQL's default search_path for a role without a schema of its own.
const defaultSchema = "public"

// interpreter applies statements to an in-memory catalog that starts like an
// empty PostgreSQL database: only the "public" schema exists.
type interpreter struct {
	file    *sourceFile
	stmtPos int // byte offset of the current statement in file

	errs  []schema.Issue
	warns []schema.Issue

	schemas map[string]*schemaState
}

// schemaState is a schema of the catalog with the names it reserves.
type schemaState struct {
	model  *schema.Schema
	tables map[string]*tableState
	// relations holds the names of tables, indexes and sequences, which
	// share one namespace per schema in PostgreSQL.
	relations map[string]bool
	// constraints holds the names of every constraint in the schema.
	// Implicit names avoid them schema-wide.
	constraints map[string]bool
}

// tableState is a table of the catalog.
type tableState struct {
	model *schema.Table
	// constraints holds the names of the table's constraints: explicit
	// names must be unique per table.
	constraints map[string]bool
	// explicitNull holds the columns explicitly declared NULL.
	explicitNull map[string]bool
	// creating is true while the table's CREATE TABLE is interpreted.
	creating bool
}

func newInterpreter() *interpreter {
	in := &interpreter{schemas: make(map[string]*schemaState)}
	in.schemas[defaultSchema] = newSchemaState(&schema.Schema{Name: defaultSchema})
	return in
}

func newSchemaState(model *schema.Schema) *schemaState {
	return &schemaState{
		model:       model,
		tables:      make(map[string]*tableState),
		relations:   make(map[string]bool),
		constraints: make(map[string]bool),
	}
}

// pos returns the position of a parse tree location (a byte offset), or of
// the current statement when the location is unknown (-1).
func (in *interpreter) pos(loc int32) *schema.Position {
	offset := in.stmtPos
	if loc >= 0 {
		offset = int(loc)
	}
	p := in.file.position(offset)
	return &p
}

func (in *interpreter) errorAt(loc int32, format string, args ...any) {
	in.errs = append(in.errs, schema.Issue{Position: *in.pos(loc), Message: fmt.Sprintf(format, args...)})
}

func (in *interpreter) warnAt(loc int32, format string, args ...any) {
	in.warns = append(in.warns, schema.Issue{Position: *in.pos(loc), Message: fmt.Sprintf(format, args...)})
}

// statement interprets one top-level statement.
func (in *interpreter) statement(raw *pg.RawStmt) {
	in.stmtPos = skipTrivia(in.file.text, int(raw.StmtLocation))
	switch n := raw.Stmt.Node.(type) {
	case *pg.Node_CreateSchemaStmt:
		in.createSchema(n.CreateSchemaStmt)
	case *pg.Node_CreateStmt:
		in.createTable(n.CreateStmt)
	case *pg.Node_IndexStmt:
		in.createIndex(n.IndexStmt)
	case *pg.Node_AlterTableStmt:
		in.alterTable(n.AlterTableStmt)
	default:
		in.unsupportedStatement(raw.Stmt)
	}
}

// statementNames gives the SQL names of statements the interpreter rejects.
var statementNames = map[string]string{
	"AlterOwnerStmt":      "ALTER ... OWNER",
	"CommentStmt":         "COMMENT",
	"CompositeTypeStmt":   "CREATE TYPE",
	"CreateDomainStmt":    "CREATE DOMAIN",
	"CreateEnumStmt":      "CREATE TYPE ... AS ENUM",
	"CreateExtensionStmt": "CREATE EXTENSION",
	"CreateFunctionStmt":  "CREATE FUNCTION",
	"CreatePolicyStmt":    "CREATE POLICY",
	"CreateRoleStmt":      "CREATE ROLE",
	"CreateSeqStmt":       "CREATE SEQUENCE",
	"CreateTableAsStmt":   "CREATE TABLE ... AS",
	"CreateTrigStmt":      "CREATE TRIGGER",
	"DoStmt":              "DO",
	"DropStmt":            "DROP",
	"GrantStmt":           "GRANT",
	"RenameStmt":          "ALTER ... RENAME",
	"TransactionStmt":     "a transaction statement",
	"VariableSetStmt":     "SET",
	"ViewStmt":            "CREATE VIEW",
}

// dataStatements change data, not structure.
var dataStatements = map[string]string{
	"CopyStmt":   "COPY",
	"DeleteStmt": "DELETE",
	"InsertStmt": "INSERT",
	"MergeStmt":  "MERGE",
	"SelectStmt": "SELECT",
	"UpdateStmt": "UPDATE",
}

func (in *interpreter) unsupportedStatement(stmt *pg.Node) {
	kind := strings.TrimPrefix(fmt.Sprintf("%T", stmt.Node), "*pg_query.Node_")
	if name, ok := dataStatements[kind]; ok {
		in.errorAt(-1, "%s does not belong in the desired schema, which describes structure only", name)
		return
	}
	name, ok := statementNames[kind]
	if !ok {
		name = kind
	}
	in.errorAt(-1, "%s is not supported yet; the desired schema may contain CREATE SCHEMA, CREATE TABLE, CREATE INDEX and ALTER TABLE ... ADD CONSTRAINT", name)
}

func (in *interpreter) createSchema(stmt *pg.CreateSchemaStmt) {
	if !in.checkClauses(stmt, -1, "CREATE SCHEMA", "schemaname", "if_not_exists") {
		return
	}
	name := stmt.Schemaname
	if strings.HasPrefix(name, "pg_") || name == "information_schema" {
		in.errorAt(-1, "unacceptable schema name %q: the name is reserved for system schemas", name)
		return
	}
	if existing := in.schemas[name]; existing != nil {
		// Repeating "CREATE SCHEMA IF NOT EXISTS" in several files is a
		// common, harmless pattern: a schema has no definition to differ.
		if !stmt.IfNotExists {
			in.errorAt(-1, "schema %q already exists%s", name, definedAt(existing.model.Source))
		}
		return
	}
	in.schemas[name] = newSchemaState(&schema.Schema{Name: name, Source: in.pos(-1)})
}

// relationName resolves a table reference to its schema and name.
func (in *interpreter) relationName(rv *pg.RangeVar, what string) (schemaName, name string, ok bool) {
	ok = in.checkClauses(rv, rv.Location, what, "schemaname", "relname", "inh", "relpersistence")
	schemaName = cmp.Or(rv.Schemaname, defaultSchema)
	return schemaName, rv.Relname, ok
}

// lookupTable resolves a reference to an existing table.
func (in *interpreter) lookupTable(rv *pg.RangeVar, what string) (*schemaState, *tableState) {
	schemaName, name, ok := in.relationName(rv, what)
	if !ok {
		return nil, nil
	}
	sch := in.schemas[schemaName]
	if sch == nil {
		in.errorAt(rv.Location, "schema %q does not exist", schemaName)
		return nil, nil
	}
	t := sch.tables[name]
	if t == nil {
		in.errorAt(rv.Location, "table %s.%s does not exist; a table must be created before it is referenced, and files are read in order", schemaName, name)
		return nil, nil
	}
	return sch, t
}

func (in *interpreter) alterTable(stmt *pg.AlterTableStmt) {
	rv := stmt.Relation
	if !in.checkClauses(stmt, rv.Location, "ALTER TABLE", "relation", "cmds", "objtype", "missing_ok") {
		return
	}
	if stmt.Objtype != pg.ObjectType_OBJECT_TABLE {
		in.errorAt(rv.Location, "only ALTER TABLE ... ADD CONSTRAINT is supported")
		return
	}
	sch, t := in.lookupTable(rv, "ALTER TABLE")
	if t == nil {
		return
	}
	for _, node := range stmt.Cmds {
		cmd := node.GetAlterTableCmd()
		if cmd.Subtype != pg.AlterTableType_AT_AddConstraint {
			in.errorAt(rv.Location, "only ALTER TABLE ... ADD CONSTRAINT is supported; describe columns and their properties in CREATE TABLE")
			continue
		}
		if !in.checkClauses(cmd, rv.Location, "ALTER TABLE", "subtype", "def", "behavior") {
			continue
		}
		c := cmd.Def.GetConstraint()
		switch c.Contype {
		case pg.ConstrType_CONSTR_CHECK:
			in.addCheck(sch, t, c)
		case pg.ConstrType_CONSTR_PRIMARY:
			in.addPrimaryKey(sch, t, c, "")
		case pg.ConstrType_CONSTR_UNIQUE:
			in.addUnique(sch, t, c, "")
		case pg.ConstrType_CONSTR_FOREIGN:
			in.addForeignKey(sch, t, c, "")
		default:
			in.errorAt(c.Location, "%s constraints are not supported", constraintKind(c.Contype))
		}
	}
}

// database builds the normalized model from the catalog.
func (in *interpreter) database() *schema.Database {
	db := &schema.Database{}
	for _, s := range in.schemas {
		db.Schemas = append(db.Schemas, s.model)
	}
	db.Normalize()
	return db
}

// definedAt returns " (defined at file:line:column)", or "" without a position.
func definedAt(p *schema.Position) string {
	if p == nil {
		return ""
	}
	return " (defined at " + p.String() + ")"
}
