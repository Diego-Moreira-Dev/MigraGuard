package parser

import (
	"slices"
	"strings"

	pg "github.com/pganalyze/pg_query_go/v6"

	"github.com/migraguard/migra-guard/internal/postgres/pgtypes"
	"github.com/migraguard/migra-guard/internal/schema"
)

// pendingConstraint is a constraint of a CREATE TABLE statement, applied once
// every column exists. column is set for a column constraint.
type pendingConstraint struct {
	c      *pg.Constraint
	column string
}

// generatedColumn is a stored generated column whose expression is checked
// once every column exists.
type generatedColumn struct {
	col  *schema.Column
	expr *pg.Node
	loc  int32
}

func (in *interpreter) createTable(stmt *pg.CreateStmt) {
	rv := stmt.Relation
	if !in.checkClauses(stmt, rv.Location, "CREATE TABLE", "relation", "table_elts", "oncommit", "if_not_exists") {
		return
	}
	switch {
	case rv.Relpersistence == "t":
		in.errorAt(rv.Location, "temporary tables do not belong in the desired schema")
		return
	case rv.Relpersistence == "u":
		in.errorAt(rv.Location, "UNLOGGED tables are not supported yet")
		return
	case stmt.Oncommit != pg.OnCommitAction_ONCOMMIT_NOOP:
		in.errorAt(rv.Location, "ON COMMIT is only valid for temporary tables")
		return
	}
	schemaName, name, ok := in.relationName(rv, "CREATE TABLE")
	if !ok {
		return
	}
	sch := in.schemas[schemaName]
	switch {
	case sch == nil:
		in.errorAt(rv.Location, "schema %q does not exist; create it with CREATE SCHEMA before its tables, in this file or an earlier one", schemaName)
		return
	case sch.tables[name] != nil:
		// With IF NOT EXISTS, PostgreSQL would silently keep the first
		// definition: in a desired schema that is always a mistake.
		in.errorAt(rv.Location, "table %s.%s is already defined%s; define each table once, in its final form",
			schemaName, name, definedAt(sch.tables[name].model.Source))
		return
	case sch.relations[name]:
		in.errorAt(rv.Location, "relation %q already exists in schema %q: an index or sequence has this name", name, schemaName)
		return
	}

	t := &tableState{
		model:        &schema.Table{Schema: schemaName, Name: name, Columns: []*schema.Column{}, Source: in.pos(rv.Location)},
		constraints:  make(map[string]bool),
		explicitNull: make(map[string]bool),
		creating:     true,
	}
	defer func() { t.creating = false }()
	sch.tables[name] = t
	sch.relations[name] = true
	sch.model.Tables = append(sch.model.Tables, t.model)

	var pending []pendingConstraint
	var generated []generatedColumn
	for _, elt := range stmt.TableElts {
		switch e := elt.Node.(type) {
		case *pg.Node_ColumnDef:
			p, g := in.column(sch, t, e.ColumnDef)
			pending = append(pending, p...)
			generated = append(generated, g...)
		case *pg.Node_Constraint:
			pending = append(pending, pendingConstraint{c: e.Constraint})
		case *pg.Node_TableLikeClause:
			in.errorAt(rv.Location, "LIKE is not supported in CREATE TABLE; list the columns explicitly")
		default:
			in.errorAt(rv.Location, "unsupported element in CREATE TABLE")
		}
	}
	for _, g := range generated {
		in.checkGenerated(t, g)
	}

	// PostgreSQL names check constraints when it creates the table, then
	// creates the primary key, the other unique constraints and finally the
	// foreign keys. Implicit names depend on this order.
	for _, kind := range []pg.ConstrType{pg.ConstrType_CONSTR_CHECK, pg.ConstrType_CONSTR_PRIMARY, pg.ConstrType_CONSTR_UNIQUE, pg.ConstrType_CONSTR_FOREIGN} {
		for _, p := range pending {
			if p.c.Contype == kind {
				in.addConstraint(sch, t, p.c, p.column)
			}
		}
	}
	for _, p := range pending {
		switch p.c.Contype {
		case pg.ConstrType_CONSTR_CHECK, pg.ConstrType_CONSTR_PRIMARY, pg.ConstrType_CONSTR_UNIQUE, pg.ConstrType_CONSTR_FOREIGN:
		default:
			in.errorAt(p.c.Location, "%s constraints are not supported", constraintKind(p.c.Contype))
		}
	}
}

// addConstraint adds a check, primary key, unique or foreign key constraint.
func (in *interpreter) addConstraint(sch *schemaState, t *tableState, c *pg.Constraint, column string) {
	switch c.Contype {
	case pg.ConstrType_CONSTR_CHECK:
		in.addCheck(sch, t, c)
	case pg.ConstrType_CONSTR_PRIMARY:
		in.addPrimaryKey(sch, t, c, column)
	case pg.ConstrType_CONSTR_UNIQUE:
		in.addUnique(sch, t, c, column)
	case pg.ConstrType_CONSTR_FOREIGN:
		in.addForeignKey(sch, t, c, column)
	}
}

// column adds a column definition to t. It returns the column's constraints
// that need every column to exist, and its generation expression.
func (in *interpreter) column(sch *schemaState, t *tableState, def *pg.ColumnDef) ([]pendingConstraint, []generatedColumn) {
	if t.model.Column(def.Colname) != nil {
		in.errorAt(def.Location, "column %q specified more than once", def.Colname)
		return nil, nil
	}
	col := &schema.Column{Name: def.Colname, Source: in.pos(def.Location)}
	// The column is added even when invalid, so that later references to it
	// do not produce misleading errors.
	t.model.Columns = append(t.model.Columns, col)
	in.checkClauses(def, def.Location, "a column definition", "colname", "type_name", "is_local", "constraints")
	typ, serial, typeOK := in.dataType(def.TypeName)
	col.Type = typ

	var (
		pending                                []pendingConstraint
		generated                              []generatedColumn
		sawNull, sawNotNull, sawDefault        bool
		target                                 *pg.Constraint // the constraint DEFERRABLE and INITIALLY clauses apply to
		sawDeferrability, sawInitiallyDeferred bool
	)
	for _, node := range def.Constraints {
		c := node.GetConstraint()
		switch c.Contype {
		case pg.ConstrType_CONSTR_NULL, pg.ConstrType_CONSTR_NOTNULL:
			if !in.checkClauses(c, c.Location, "a NULL or NOT NULL clause", "contype") {
				continue
			}
			notNull := c.Contype == pg.ConstrType_CONSTR_NOTNULL
			if (notNull && sawNull) || (!notNull && sawNotNull) {
				in.errorAt(c.Location, "conflicting NULL/NOT NULL declarations for column %q", col.Name)
				continue
			}
			sawNull, sawNotNull = sawNull || !notNull, sawNotNull || notNull
			col.NotNull = col.NotNull || notNull
			if !notNull {
				t.explicitNull[col.Name] = true
			}
		case pg.ConstrType_CONSTR_DEFAULT:
			if !in.checkClauses(c, c.Location, "DEFAULT", "contype", "raw_expr") {
				continue
			}
			if sawDefault {
				in.errorAt(c.Location, "multiple default values specified for column %q", col.Name)
				continue
			}
			sawDefault = true
			in.columnDefault(col, c)
		case pg.ConstrType_CONSTR_IDENTITY:
			if len(c.Options) > 0 {
				in.errorAt(c.Location, "identity sequence options (START WITH, INCREMENT BY, ...) are not supported yet")
				continue
			}
			if !in.checkClauses(c, c.Location, "GENERATED ... AS IDENTITY", "contype", "generated_when") {
				continue
			}
			if col.Identity != "" {
				in.errorAt(c.Location, "multiple identity specifications for column %q", col.Name)
				continue
			}
			col.Identity = schema.IdentityByDefault
			if c.GeneratedWhen == "a" {
				col.Identity = schema.IdentityAlways
			}
		case pg.ConstrType_CONSTR_GENERATED:
			if !in.checkClauses(c, c.Location, "GENERATED ALWAYS AS", "contype", "raw_expr", "generated_when") {
				continue
			}
			if col.Generated != "" {
				in.errorAt(c.Location, "multiple generation clauses specified for column %q", col.Name)
				continue
			}
			if sql, ok := in.expression(c.RawExpr, c.Location); ok {
				col.Generated = sql
				generated = append(generated, generatedColumn{col: col, expr: c.RawExpr, loc: c.Location})
			}
		case pg.ConstrType_CONSTR_CHECK, pg.ConstrType_CONSTR_PRIMARY, pg.ConstrType_CONSTR_UNIQUE, pg.ConstrType_CONSTR_FOREIGN:
			pending = append(pending, pendingConstraint{c: c, column: col.Name})
			target, sawDeferrability, sawInitiallyDeferred = c, false, false
		case pg.ConstrType_CONSTR_ATTR_DEFERRABLE, pg.ConstrType_CONSTR_ATTR_NOT_DEFERRABLE,
			pg.ConstrType_CONSTR_ATTR_DEFERRED, pg.ConstrType_CONSTR_ATTR_IMMEDIATE:
			in.constraintAttribute(c, target, &sawDeferrability, &sawInitiallyDeferred)
		default:
			in.errorAt(c.Location, "%s constraints are not supported", constraintKind(c.Contype))
		}
	}

	if serial {
		in.serialColumn(sch, t, col, def.Location, sawDefault, sawNull)
	} else if col.Identity != "" {
		in.identityColumn(sch, t, col, def.Location, typeOK, sawDefault, sawNull)
	}
	if col.Generated != "" && sawDefault {
		in.errorAt(def.Location, "both default and generation expression specified for column %q", col.Name)
	}
	return pending, generated
}

// serialColumn expands a serial column the way PostgreSQL does: an integer
// column, NOT NULL, with an owned sequence and a nextval default.
func (in *interpreter) serialColumn(sch *schemaState, t *tableState, col *schema.Column, loc int32, sawDefault, sawNull bool) {
	switch {
	case sawDefault:
		in.errorAt(loc, "multiple default values specified for column %q: a serial column has an implicit default", col.Name)
	case col.Identity != "":
		in.errorAt(loc, "both default and identity specified for column %q: a serial column has an implicit default", col.Name)
	case col.Generated != "":
		in.errorAt(loc, "both default and generation expression specified for column %q: a serial column has an implicit default", col.Name)
	case sawNull:
		in.errorAt(loc, "conflicting NULL/NOT NULL declarations for column %q: a serial column is NOT NULL", col.Name)
	default:
		col.Sequence = in.ownedSequence(sch, t, col)
		col.Default = "nextval(" + quoteLiteral(quoteIdent(sch.model.Name)+"."+quoteIdent(col.Sequence)) + "::regclass)"
		col.NotNull = true
	}
}

// identityColumn checks an identity column and names its sequence.
func (in *interpreter) identityColumn(sch *schemaState, t *tableState, col *schema.Column, loc int32, typeOK, sawDefault, sawNull bool) {
	switch {
	case typeOK && !isIntegerType(col.Type):
		in.errorAt(loc, "identity column type must be smallint, integer, or bigint")
	case sawDefault:
		in.errorAt(loc, "both default and identity specified for column %q", col.Name)
	case col.Generated != "":
		in.errorAt(loc, "both identity and generation expression specified for column %q", col.Name)
	case sawNull:
		in.errorAt(loc, "conflicting NULL/NOT NULL declarations for column %q: an identity column is NOT NULL", col.Name)
	default:
		col.Sequence = in.ownedSequence(sch, t, col)
		col.NotNull = true
	}
}

// ownedSequence names, and reserves, the sequence of a serial or identity
// column.
func (in *interpreter) ownedSequence(sch *schemaState, t *tableState, col *schema.Column) string {
	name := sch.chooseRelationName(t.model.Name, col.Name, "seq", false)
	sch.relations[name] = true
	return name
}

// constraintAttribute applies a DEFERRABLE or INITIALLY clause to the
// preceding column constraint, like PostgreSQL's transformConstraintAttrs.
func (in *interpreter) constraintAttribute(attr, target *pg.Constraint, sawDeferrability, sawInitially *bool) {
	clause := map[pg.ConstrType]string{
		pg.ConstrType_CONSTR_ATTR_DEFERRABLE:     "DEFERRABLE",
		pg.ConstrType_CONSTR_ATTR_NOT_DEFERRABLE: "NOT DEFERRABLE",
		pg.ConstrType_CONSTR_ATTR_DEFERRED:       "INITIALLY DEFERRED",
		pg.ConstrType_CONSTR_ATTR_IMMEDIATE:      "INITIALLY IMMEDIATE",
	}[attr.Contype]
	if target == nil || target.Contype == pg.ConstrType_CONSTR_CHECK {
		in.errorAt(attr.Location, "misplaced %s clause", clause)
		return
	}
	switch attr.Contype {
	case pg.ConstrType_CONSTR_ATTR_DEFERRABLE, pg.ConstrType_CONSTR_ATTR_NOT_DEFERRABLE:
		if *sawDeferrability {
			in.errorAt(attr.Location, "multiple DEFERRABLE/NOT DEFERRABLE clauses not allowed")
			return
		}
		*sawDeferrability = true
		target.Deferrable = attr.Contype == pg.ConstrType_CONSTR_ATTR_DEFERRABLE
		if target.Initdeferred && !target.Deferrable {
			in.errorAt(attr.Location, "constraint declared INITIALLY DEFERRED must be DEFERRABLE")
		}
	default:
		if *sawInitially {
			in.errorAt(attr.Location, "multiple INITIALLY IMMEDIATE/DEFERRED clauses not allowed")
			return
		}
		*sawInitially = true
		target.Initdeferred = attr.Contype == pg.ConstrType_CONSTR_ATTR_DEFERRED
		if target.Initdeferred {
			if !*sawDeferrability {
				target.Deferrable = true // INITIALLY DEFERRED alone implies DEFERRABLE
			} else if !target.Deferrable {
				in.errorAt(attr.Location, "constraint declared INITIALLY DEFERRED must be DEFERRABLE")
			}
		}
	}
}

func (in *interpreter) columnDefault(col *schema.Column, c *pg.Constraint) {
	info := inspectExpr(c.RawExpr)
	switch {
	case len(info.refs) > 0:
		in.errorAt(info.refs[0].loc, "cannot use column reference in DEFAULT expression")
	case info.subquery:
		in.errorAt(info.subqueryAt, "cannot use subquery in DEFAULT expression")
	case isNullConstant(c.RawExpr):
		// PostgreSQL stores no default for DEFAULT NULL: it is the absence of a default.
	default:
		if sql, ok := in.expression(c.RawExpr, c.Location); ok {
			col.Default = sql
		}
	}
}

func (in *interpreter) checkGenerated(t *tableState, g generatedColumn) {
	columns, _ := in.tableColumns(t, g.expr, "a column generation expression")
	for _, name := range columns {
		if t.model.Column(name).Generated != "" {
			in.errorAt(g.loc, "cannot use generated column %q in column generation expression", name)
		}
	}
}

// keyColumns returns the columns of a primary key or unique constraint.
func (in *interpreter) keyColumns(t *tableState, c *pg.Constraint, column, what string) ([]string, bool) {
	if column != "" {
		return []string{column}, true
	}
	columns := stringList(c.Keys)
	return columns, in.checkColumnList(t, columns, c.Location, what)
}

// checkColumnList checks that a constraint's columns exist in t and appear once.
func (in *interpreter) checkColumnList(t *tableState, columns []string, loc int32, what string) bool {
	ok := true
	for i, name := range columns {
		switch {
		case t.model.Column(name) == nil:
			in.errorAt(loc, "column %q named in %s does not exist in table %s", name, what, t.model.QualifiedName())
			ok = false
		case slices.Contains(columns[:i], name):
			in.errorAt(loc, "column %q appears twice in %s", name, what)
			ok = false
		}
	}
	return ok
}

// claimConstraintName reserves an explicit constraint name, which must be
// unique among the table's constraints.
func (in *interpreter) claimConstraintName(sch *schemaState, t *tableState, name string, loc int32) bool {
	if t.constraints[name] {
		in.errorAt(loc, "constraint %q for table %s already exists", name, t.model.QualifiedName())
		return false
	}
	t.constraints[name] = true
	sch.constraints[name] = true
	return true
}

// claimIndexName reserves the explicit name of a primary key or unique
// constraint, which is also the name of its index, a relation.
func (in *interpreter) claimIndexName(sch *schemaState, t *tableState, name string, loc int32) bool {
	if sch.relations[name] {
		in.errorAt(loc, "relation %q already exists in schema %q", name, sch.model.Name)
		return false
	}
	if !in.claimConstraintName(sch, t, name, loc) {
		return false
	}
	sch.relations[name] = true
	return true
}

// implicitIndexName names, and reserves, the index of a primary key or
// unique constraint without an explicit name.
func (in *interpreter) implicitIndexName(sch *schemaState, t *tableState, columns []string, label string) string {
	name := sch.chooseRelationName(t.model.Name, nameAddition(columns), label, true)
	t.constraints[name] = true
	sch.constraints[name] = true
	sch.relations[name] = true
	return name
}

func (in *interpreter) addCheck(sch *schemaState, t *tableState, c *pg.Constraint) {
	if !in.checkClauses(c, c.Location, "a CHECK constraint", "contype", "conname", "raw_expr", "initially_valid") {
		return
	}
	columns, ok := in.tableColumns(t, c.RawExpr, "a check constraint")
	sql, sqlOK := in.expression(c.RawExpr, c.Location)
	if !ok || !sqlOK {
		return
	}
	name := c.Conname
	if name != "" {
		if !in.claimConstraintName(sch, t, name, c.Location) {
			return
		}
	} else {
		// PostgreSQL names a check after its column when it references
		// exactly one, whether written as a column or a table constraint.
		single := ""
		if len(columns) == 1 {
			single = columns[0]
		}
		name = sch.chooseConstraintName(t.model.Name, single, "check")
		t.constraints[name] = true
		sch.constraints[name] = true
	}
	t.model.Checks = append(t.model.Checks, &schema.Check{Name: name, Expression: sql, Source: in.pos(c.Location)})
}

func (in *interpreter) addPrimaryKey(sch *schemaState, t *tableState, c *pg.Constraint, column string) {
	if !in.checkClauses(c, c.Location, "a PRIMARY KEY constraint", "contype", "conname", "keys", "deferrable", "initdeferred") {
		return
	}
	if t.model.PrimaryKey != nil {
		in.errorAt(c.Location, "multiple primary keys for table %s are not allowed", t.model.QualifiedName())
		return
	}
	columns, ok := in.keyColumns(t, c, column, "the primary key")
	if !ok {
		return
	}
	name := c.Conname
	if name != "" {
		if !in.claimIndexName(sch, t, name, c.Location) {
			return
		}
	} else {
		name = in.implicitIndexName(sch, t, nil, "pkey")
	}
	for _, colName := range columns {
		// PostgreSQL 18 rejects a NULL column in a primary key of the same
		// CREATE TABLE; earlier versions silently ignore NULL. The desired
		// schema must run on every supported version.
		if t.creating && t.explicitNull[colName] {
			in.errorAt(c.Location, "conflicting NULL/NOT NULL declarations for column %q: primary key columns are NOT NULL (PostgreSQL 18 rejects this, earlier versions ignore NULL)", colName)
			return
		}
	}
	for _, colName := range columns {
		t.model.Column(colName).NotNull = true
	}
	t.model.PrimaryKey = &schema.PrimaryKey{
		Name: name, Columns: columns,
		Deferrable: c.Deferrable, InitiallyDeferred: c.Initdeferred,
		Source: in.pos(c.Location),
	}
}

func (in *interpreter) addUnique(sch *schemaState, t *tableState, c *pg.Constraint, column string) {
	if !in.checkClauses(c, c.Location, "a UNIQUE constraint", "contype", "conname", "keys", "deferrable", "initdeferred") {
		return
	}
	columns, ok := in.keyColumns(t, c, column, "a unique constraint")
	if !ok {
		return
	}
	// PostgreSQL silently drops a unique constraint that repeats the primary
	// key or another unique constraint of the same CREATE TABLE.
	if pk := t.model.PrimaryKey; pk != nil && slices.Equal(pk.Columns, columns) {
		in.errorAt(c.Location, "UNIQUE (%s) is redundant with primary key %q", strings.Join(columns, ", "), pk.Name)
		return
	}
	for _, u := range t.model.Uniques {
		if slices.Equal(u.Columns, columns) {
			in.errorAt(c.Location, "UNIQUE (%s) is redundant with unique constraint %q", strings.Join(columns, ", "), u.Name)
			return
		}
	}
	name := c.Conname
	if name != "" {
		if !in.claimIndexName(sch, t, name, c.Location) {
			return
		}
	} else {
		name = in.implicitIndexName(sch, t, columns, "key")
	}
	t.model.Uniques = append(t.model.Uniques, &schema.Unique{
		Name: name, Columns: columns,
		Deferrable: c.Deferrable, InitiallyDeferred: c.Initdeferred,
		Source: in.pos(c.Location),
	})
}

func (in *interpreter) addForeignKey(sch *schemaState, t *tableState, c *pg.Constraint, column string) {
	if !in.checkClauses(c, c.Location, "a FOREIGN KEY constraint", "contype", "conname", "pktable", "fk_attrs", "pk_attrs",
		"fk_matchtype", "fk_upd_action", "fk_del_action", "deferrable", "initdeferred", "initially_valid") {
		return
	}
	columns := []string{column}
	if column == "" {
		columns = stringList(c.FkAttrs)
		if !in.checkColumnList(t, columns, c.Location, "a foreign key") {
			return
		}
	}
	_, ref := in.lookupTable(c.Pktable, "REFERENCES")
	if ref == nil {
		return
	}
	refColumns := stringList(c.PkAttrs)
	if len(refColumns) == 0 {
		if ref.model.PrimaryKey == nil {
			in.errorAt(c.Pktable.Location, "there is no primary key for referenced table %s", ref.model.QualifiedName())
			return
		}
		refColumns = ref.model.PrimaryKey.Columns
	} else if !in.checkColumnList(ref, refColumns, c.Pktable.Location, "the referenced columns of a foreign key") {
		return
	}
	if len(columns) != len(refColumns) {
		in.errorAt(c.Location, "number of referencing and referenced columns for foreign key disagree")
		return
	}
	if !in.checkReferencedKey(ref, refColumns, c.Pktable.Location) {
		return
	}

	onUpdate, updOK := pgtypes.ReferentialAction(c.FkUpdAction)
	onDelete, delOK := pgtypes.ReferentialAction(c.FkDelAction)
	match, matchOK := pgtypes.MatchType(c.FkMatchtype)
	switch {
	case !matchOK:
		// The grammar already rejects MATCH PARTIAL; this guards other codes.
		in.errorAt(c.Location, "unsupported foreign key MATCH type %q", c.FkMatchtype)
		return
	case !updOK || !delOK:
		in.errorAt(c.Location, "unknown referential action")
		return
	}
	fk := &schema.ForeignKey{
		Columns: columns, RefSchema: ref.model.Schema, RefTable: ref.model.Name, RefColumns: refColumns,
		OnUpdate: onUpdate, OnDelete: onDelete, Match: match,
		Deferrable: c.Deferrable, InitiallyDeferred: c.Initdeferred,
		Source: in.pos(c.Location),
	}
	if !in.checkForeignKeyTypes(t, ref, fk, c.Location) {
		return
	}
	in.warnSetNullOnNotNull(t, fk, c.Location)

	fk.Name = c.Conname
	if fk.Name != "" {
		if !in.claimConstraintName(sch, t, fk.Name, c.Location) {
			return
		}
	} else {
		fk.Name = sch.chooseConstraintName(t.model.Name, nameAddition(columns), "fkey")
		t.constraints[fk.Name] = true
		sch.constraints[fk.Name] = true
	}
	t.model.ForeignKeys = append(t.model.ForeignKeys, fk)
}

// checkReferencedKey checks that the referenced columns are exactly those of
// a primary key, unique constraint or unique index of ref, in any order, as
// PostgreSQL requires.
func (in *interpreter) checkReferencedKey(ref *tableState, columns []string, loc int32) bool {
	want := slices.Sorted(slices.Values(columns))
	sameColumns := func(key []string) bool { return slices.Equal(slices.Sorted(slices.Values(key)), want) }

	deferrableOnly := false
	consider := func(key []string, deferrable bool) bool {
		if !sameColumns(key) {
			return false
		}
		if deferrable {
			deferrableOnly = true
			return false
		}
		return true
	}
	if pk := ref.model.PrimaryKey; pk != nil && consider(pk.Columns, pk.Deferrable) {
		return true
	}
	for _, u := range ref.model.Uniques {
		if consider(u.Columns, u.Deferrable) {
			return true
		}
	}
	for _, idx := range ref.model.Indexes {
		if key, ok := plainUniqueKey(idx); ok && consider(key, false) {
			return true
		}
	}
	if deferrableOnly {
		in.errorAt(loc, "cannot use a deferrable unique constraint for referenced table %s", ref.model.QualifiedName())
	} else {
		in.errorAt(loc, "there is no unique constraint matching given keys for referenced table %s", ref.model.QualifiedName())
	}
	return false
}

// plainUniqueKey returns the columns of a unique index made of plain
// columns, without predicate: the only kind that can back a foreign key.
func plainUniqueKey(idx *schema.Index) ([]string, bool) {
	if !idx.Unique || idx.Where != "" {
		return nil, false
	}
	columns := make([]string, 0, len(idx.Keys))
	for _, k := range idx.Keys {
		if k.Column == "" {
			return nil, false
		}
		columns = append(columns, k.Column)
	}
	return columns, true
}

// checkForeignKeyTypes rejects column types that cannot be compared and
// warns about types that differ but can.
func (in *interpreter) checkForeignKeyTypes(t, ref *tableState, fk *schema.ForeignKey, loc int32) bool {
	ok := true
	for i, name := range fk.Columns {
		local, remote := t.model.Column(name).Type, ref.model.Column(fk.RefColumns[i]).Type
		if local.Name == "" || remote.Name == "" || local.Equal(remote) {
			continue // an invalid type was already reported
		}
		if typeCategory(local) != typeCategory(remote) {
			in.errorAt(loc, "foreign key from %s(%s) to %s(%s) cannot be implemented: types %s and %s are incompatible",
				t.model.QualifiedName(), name, ref.model.QualifiedName(), fk.RefColumns[i], local, remote)
			ok = false
			continue
		}
		in.warnAt(loc, "foreign key from %s(%s) to %s(%s) compares different types (%s and %s); use the same type to avoid conversions and surprises",
			t.model.QualifiedName(), name, ref.model.QualifiedName(), fk.RefColumns[i], local, remote)
	}
	return ok
}

// warnSetNullOnNotNull warns about SET NULL actions that can only fail.
func (in *interpreter) warnSetNullOnNotNull(t *tableState, fk *schema.ForeignKey, loc int32) {
	for _, action := range []struct {
		event  string
		action schema.Action
	}{{"DELETE", fk.OnDelete}, {"UPDATE", fk.OnUpdate}} {
		if action.action != schema.ActionSetNull {
			continue
		}
		for _, name := range fk.Columns {
			if t.model.Column(name).NotNull {
				in.warnAt(loc, "ON %s SET NULL on table %s will fail: column %q is NOT NULL", action.event, t.model.QualifiedName(), name)
			}
		}
	}
}

// constraintKind names a constraint type for messages.
func constraintKind(kind pg.ConstrType) string {
	switch kind {
	case pg.ConstrType_CONSTR_EXCLUSION:
		return "EXCLUDE"
	default:
		return strings.ReplaceAll(strings.TrimPrefix(kind.String(), "CONSTR_"), "_", " ")
	}
}
