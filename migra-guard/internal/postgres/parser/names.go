package parser

import (
	"strconv"
	"strings"
	"unicode/utf8"

	pg "github.com/pganalyze/pg_query_go/v6"
)

// maxIdentifierLength is PostgreSQL's identifier limit (NAMEDATALEN - 1).
const maxIdentifierLength = 63

// The functions below reproduce how PostgreSQL names the objects it creates
// implicitly (src/backend/commands/indexcmds.c and catalog/pg_constraint.c),
// so that the model of the desired schema carries the names introspection
// will find in the database.

// makeObjectName builds "name1_name2_label", truncating name1 and name2 (the
// longer one first) so that the result fits the identifier limit. It mirrors
// makeObjectName in indexcmds.c; an empty name2 means none.
func makeObjectName(name1, name2, label string) string {
	overhead := len(label) + 1
	if name2 != "" {
		overhead++ // separating underscore
	}
	avail := maxIdentifierLength - overhead
	n1, n2 := len(name1), len(name2)
	for n1+n2 > avail {
		if n1 > n2 {
			n1--
		} else {
			n2--
		}
	}
	var b strings.Builder
	b.WriteString(clipUTF8(name1, n1))
	if name2 != "" {
		b.WriteByte('_')
		b.WriteString(clipUTF8(name2, n2))
	}
	b.WriteByte('_')
	b.WriteString(label)
	return b.String()
}

// clipUTF8 returns the longest prefix of s that is at most n bytes long and
// does not split a UTF-8 sequence (PostgreSQL's pg_mbcliplen).
func clipUTF8(s string, n int) string {
	if n >= len(s) {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// nameAddition joins column names with underscores, stopping once the result
// reaches NAMEDATALEN bytes, like ChooseIndexNameAddition and
// ChooseForeignKeyConstraintNameAddition.
func nameAddition(names []string) string {
	var b strings.Builder
	for _, name := range names {
		if b.Len() > 0 {
			b.WriteByte('_')
		}
		b.WriteString(name)
		if b.Len() >= maxIdentifierLength+1 {
			break
		}
	}
	return b.String()
}

// figureColname returns the name PostgreSQL derives from an expression and
// the strength of that guess (FigureColnameInternal in parse_target.c): 2 for
// a real name (a column, a function), 1 for a fallback (a type name), 0 for
// none. Index keys that are expressions are named this way.
//
// XML and SQL/JSON constructors are not covered; they get "expr", which may
// differ from PostgreSQL in the rare indexes built on them.
func figureColname(node *pg.Node) (string, int) {
	if node == nil {
		return "", 0
	}
	switch n := node.Node.(type) {
	case *pg.Node_ColumnRef:
		if names := stringFields(n.ColumnRef.Fields); len(names) > 0 {
			return names[len(names)-1], 2
		}
	case *pg.Node_AIndirection:
		if names := stringFields(n.AIndirection.Indirection); len(names) > 0 {
			return names[len(names)-1], 2
		}
		return figureColname(n.AIndirection.Arg)
	case *pg.Node_FuncCall:
		names := stringList(n.FuncCall.Funcname)
		return names[len(names)-1], 2
	case *pg.Node_AExpr:
		if n.AExpr.Kind == pg.A_Expr_Kind_AEXPR_NULLIF {
			return "nullif", 2
		}
	case *pg.Node_TypeCast:
		name, strength := figureColname(n.TypeCast.Arg)
		if strength <= 1 && n.TypeCast.TypeName != nil {
			names := stringList(n.TypeCast.TypeName.Names)
			return names[len(names)-1], 1
		}
		return name, strength
	case *pg.Node_CollateClause:
		return figureColname(n.CollateClause.Arg)
	case *pg.Node_SubLink:
		switch n.SubLink.SubLinkType {
		case pg.SubLinkType_EXISTS_SUBLINK:
			return "exists", 2
		case pg.SubLinkType_ARRAY_SUBLINK:
			return "array", 2
		}
	case *pg.Node_CaseExpr:
		name, strength := figureColname(n.CaseExpr.Defresult)
		if strength <= 1 {
			return "case", 1
		}
		return name, strength
	case *pg.Node_AArrayExpr:
		return "array", 2
	case *pg.Node_RowExpr:
		return "row", 2
	case *pg.Node_CoalesceExpr:
		return "coalesce", 2
	case *pg.Node_MinMaxExpr:
		switch n.MinMaxExpr.Op {
		case pg.MinMaxOp_IS_GREATEST:
			return "greatest", 2
		case pg.MinMaxOp_IS_LEAST:
			return "least", 2
		}
	case *pg.Node_SqlvalueFunction:
		// CURRENT_TIMESTAMP(3) is named like CURRENT_TIMESTAMP.
		op := strings.TrimSuffix(strings.TrimPrefix(n.SqlvalueFunction.Op.String(), "SVFOP_"), "_N")
		return strings.ToLower(op), 2
	}
	return "", 0
}

// stringFields returns the String nodes of a list, skipping others ("*",
// subscripts).
func stringFields(nodes []*pg.Node) []string {
	var names []string
	for _, n := range nodes {
		if s := n.GetString_(); s != nil {
			names = append(names, s.Sval)
		}
	}
	return names
}

// indexColumnNames returns the names an index's keys contribute to its
// generated name: the column name, or the name derived from an expression
// ("expr" when none), with numeric suffixes that make them unique
// (ChooseIndexColumnNames).
func indexColumnNames(columns []string) []string {
	used := make(map[string]bool, len(columns))
	names := make([]string, 0, len(columns))
	for _, orig := range columns {
		if orig == "" {
			orig = "expr"
		}
		name := orig
		for i := 1; used[name]; i++ {
			suffix := strconv.Itoa(i)
			name = clipUTF8(orig, maxIdentifierLength-len(suffix)) + suffix
		}
		used[name] = true
		names = append(names, name)
	}
	return names
}

// chooseRelationName picks a name for an implicitly created relation (index
// or sequence) that is not taken in the schema, appending 1, 2, ... to the
// label on conflict (ChooseRelationName). Relations implementing a
// constraint must also avoid the names of the schema's constraints.
func (s *schemaState) chooseRelationName(name1, name2, label string, isConstraint bool) string {
	modLabel := label
	for pass := 1; ; pass++ {
		name := makeObjectName(name1, name2, modLabel)
		if !s.relations[name] && (!isConstraint || !s.constraints[name]) {
			return name
		}
		modLabel = label + strconv.Itoa(pass)
	}
}

// chooseConstraintName picks a constraint name that no constraint of the
// schema uses (ChooseConstraintName).
func (s *schemaState) chooseConstraintName(name1, name2, label string) string {
	modLabel := label
	for pass := 1; ; pass++ {
		name := makeObjectName(name1, name2, modLabel)
		if !s.constraints[name] {
			return name
		}
		modLabel = label + strconv.Itoa(pass)
	}
}

// quoteIdent quotes an identifier when PostgreSQL's quote_identifier would:
// when it is not a lowercase simple name, or when it is a keyword other than
// an unreserved one. Keywords are classified by PostgreSQL's own scanner.
func quoteIdent(id string) string {
	if isSafeIdent(id) {
		return id
	}
	return `"` + strings.ReplaceAll(id, `"`, `""`) + `"`
}

func isSafeIdent(id string) bool {
	if id == "" || isDigit(id[0]) {
		return false
	}
	for i := range len(id) {
		if c := id[i]; c != '_' && !isLower(c) && !isDigit(c) {
			return false
		}
	}
	scan, err := pg.Scan(id)
	if err != nil || len(scan.Tokens) != 1 {
		return false
	}
	kind := scan.Tokens[0].KeywordKind
	return kind == pg.KeywordKind_NO_KEYWORD || kind == pg.KeywordKind_UNRESERVED_KEYWORD
}

func isLower(c byte) bool { return 'a' <= c && c <= 'z' }

func isDigit(c byte) bool { return '0' <= c && c <= '9' }

// quoteLiteral quotes a string literal like PostgreSQL's quote_literal.
func quoteLiteral(s string) string {
	quoted := "'" + strings.ReplaceAll(s, "'", "''") + "'"
	if strings.Contains(s, `\`) {
		return "E" + strings.ReplaceAll(quoted, `\`, `\\`)
	}
	return quoted
}
