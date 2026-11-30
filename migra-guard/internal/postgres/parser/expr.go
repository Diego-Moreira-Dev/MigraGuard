package parser

import (
	"fmt"
	"slices"
	"strings"
	"sync"

	pg "github.com/pganalyze/pg_query_go/v6"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// selectTemplate is the parse tree of "SELECT 1". Deparsing an expression
// means putting it in place of the 1 and deparsing the statement.
var selectTemplate = sync.OnceValues(func() (*pg.ParseResult, error) {
	return pg.Parse("SELECT 1")
})

// deparseExpr renders an expression as normalized SQL, with PostgreSQL's
// deparser: whitespace and keyword case no longer depend on how the source
// was written.
func deparseExpr(expr *pg.Node) (string, error) {
	tmpl, err := selectTemplate()
	if err != nil {
		return "", err
	}
	tree, ok := proto.Clone(tmpl).(*pg.ParseResult)
	if !ok {
		return "", fmt.Errorf("cloning the deparse template")
	}
	tree.Stmts[0].Stmt.GetSelectStmt().TargetList[0].GetResTarget().Val = expr
	sql, err := pg.Deparse(tree)
	if err != nil {
		return "", err
	}
	text, found := strings.CutPrefix(sql, "SELECT ")
	if !found {
		return "", fmt.Errorf("unexpected deparser output %q", sql)
	}
	return text, nil
}

// expression deparses expr, reporting failures at loc.
func (in *interpreter) expression(expr *pg.Node, loc int32) (string, bool) {
	sql, err := deparseExpr(expr)
	if err != nil {
		in.errorAt(loc, "cannot render the expression: %v", err)
		return "", false
	}
	return sql, true
}

// columnRef is a column reference found in an expression.
type columnRef struct {
	names []string // qualifiers and column name; "*" for a star
	loc   int32
}

// exprInfo describes what an expression references.
type exprInfo struct {
	refs       []columnRef
	subquery   bool
	subqueryAt int32
}

// inspectExpr collects the column references of an expression and detects
// subqueries, by walking every node of the parse tree.
func inspectExpr(expr *pg.Node) exprInfo {
	var info exprInfo
	walk(expr.ProtoReflect(), func(m protoreflect.Message) {
		switch n := m.Interface().(type) {
		case *pg.ColumnRef:
			ref := columnRef{loc: n.Location}
			for _, f := range n.Fields {
				if f.GetAStar() != nil {
					ref.names = append(ref.names, "*")
				} else {
					ref.names = append(ref.names, f.GetString_().GetSval())
				}
			}
			info.refs = append(info.refs, ref)
		case *pg.SubLink:
			if !info.subquery {
				info.subquery, info.subqueryAt = true, n.Location
			}
		}
	})
	return info
}

// walk calls visit for m and every message nested in it, depth first.
func walk(m protoreflect.Message, visit func(protoreflect.Message)) {
	visit(m)
	m.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		switch {
		case fd.Message() == nil || fd.IsMap():
		case fd.IsList():
			list := v.List()
			for i := range list.Len() {
				walk(list.Get(i).Message(), visit)
			}
		default:
			walk(v.Message(), visit)
		}
		return true
	})
}

// tableColumns resolves the column references of an expression evaluated on
// table t (a CHECK constraint, a generated column, an index key or
// predicate). It returns the distinct columns in order of first reference.
// what names the construct for messages.
func (in *interpreter) tableColumns(t *tableState, expr *pg.Node, what string) ([]string, bool) {
	info := inspectExpr(expr)
	ok := true
	if info.subquery {
		in.errorAt(info.subqueryAt, "cannot use subquery in %s", what)
		ok = false
	}
	var columns []string
	for _, ref := range info.refs {
		column := ref.names[len(ref.names)-1]
		qualifiers := ref.names[:len(ref.names)-1]
		switch {
		case column == "*" || slices.Contains(qualifiers, "*"):
			in.errorAt(ref.loc, "cannot use * in %s", what)
			ok = false
			continue
		case !qualifiesTable(qualifiers, t):
			in.errorAt(ref.loc, "reference to %s is not allowed in %s of table %s: only the table's own columns can be used",
				strings.Join(ref.names, "."), what, t.model.QualifiedName())
			ok = false
			continue
		case t.model.Column(column) == nil:
			in.errorAt(ref.loc, "column %q does not exist in table %s", column, t.model.QualifiedName())
			ok = false
			continue
		}
		if !slices.Contains(columns, column) {
			columns = append(columns, column)
		}
	}
	return columns, ok
}

// qualifiesTable reports whether qualifiers ("", "t" or "s.t") designate t.
func qualifiesTable(qualifiers []string, t *tableState) bool {
	switch len(qualifiers) {
	case 0:
		return true
	case 1:
		return qualifiers[0] == t.model.Name
	case 2:
		return qualifiers[0] == t.model.Schema && qualifiers[1] == t.model.Name
	}
	return false
}

// isNullConstant reports whether expr is NULL, possibly cast (NULL::text).
// PostgreSQL stores no default at all for DEFAULT NULL.
func isNullConstant(expr *pg.Node) bool {
	for {
		if cast := expr.GetTypeCast(); cast != nil {
			expr = cast.Arg
			continue
		}
		c := expr.GetAConst()
		return c != nil && c.Isnull
	}
}
