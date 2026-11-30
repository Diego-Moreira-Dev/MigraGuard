package parser

import (
	"cmp"
	"slices"
	"strings"

	pg "github.com/pganalyze/pg_query_go/v6"

	"github.com/migraguard/migra-guard/internal/schema"
)

// indexMethods are PostgreSQL's built-in index access methods.
var indexMethods = []string{"btree", "hash", "gist", "spgist", "gin", "brin"}

func (in *interpreter) createIndex(stmt *pg.IndexStmt) {
	rv := stmt.Relation
	if stmt.Concurrent {
		in.errorAt(rv.Location, "CONCURRENTLY describes how to build an index, not the desired state: remove it, MigraGuard plans how indexes are created")
		return
	}
	if !in.checkClauses(stmt, rv.Location, "CREATE INDEX", "idxname", "relation", "access_method", "index_params", "where_clause", "unique", "if_not_exists") {
		return
	}
	sch, t := in.lookupTable(rv, "CREATE INDEX")
	if t == nil {
		return
	}
	method := cmp.Or(stmt.AccessMethod, "btree")
	switch {
	case !slices.Contains(indexMethods, method):
		in.errorAt(rv.Location, "access method %q is not supported (supported: %s)", method, strings.Join(indexMethods, ", "))
		return
	case stmt.Unique && method != "btree":
		in.errorAt(rv.Location, "access method %q does not support unique indexes", method)
		return
	}

	idx := &schema.Index{Unique: stmt.Unique, Method: method, Keys: []schema.IndexKey{}, Source: in.pos(rv.Location)}
	ok := true
	keyColumns := make([]string, 0, len(stmt.IndexParams))
	for _, node := range stmt.IndexParams {
		elem := node.GetIndexElem()
		key, keyOK := in.indexKey(t, elem, method, rv.Location)
		ok = ok && keyOK
		idx.Keys = append(idx.Keys, key)
		name := key.Column
		if elem.Expr != nil {
			name, _ = figureColname(elem.Expr) // "" becomes "expr"
		}
		keyColumns = append(keyColumns, name)
	}
	if stmt.WhereClause != nil {
		_, whereOK := in.tableColumns(t, stmt.WhereClause, "an index predicate")
		sql, sqlOK := in.expression(stmt.WhereClause, rv.Location)
		ok = ok && whereOK && sqlOK
		idx.Where = sql
	}
	if !ok {
		return
	}

	if stmt.Idxname != "" {
		// With IF NOT EXISTS, PostgreSQL would silently keep the existing
		// relation; in a desired schema that is always a mistake.
		if sch.relations[stmt.Idxname] {
			in.errorAt(rv.Location, "relation %q already exists in schema %q", stmt.Idxname, sch.model.Name)
			return
		}
		idx.Name = stmt.Idxname
	} else {
		idx.Name = sch.chooseRelationName(t.model.Name, nameAddition(indexColumnNames(keyColumns)), "idx", false)
	}
	sch.relations[idx.Name] = true
	in.warnDuplicateIndex(t, idx, rv.Location)
	t.model.Indexes = append(t.model.Indexes, idx)
}

// indexKey converts one key of CREATE INDEX.
func (in *interpreter) indexKey(t *tableState, elem *pg.IndexElem, method string, loc int32) (schema.IndexKey, bool) {
	var key schema.IndexKey
	if !in.checkClauses(elem, loc, "an index key", "name", "expr", "ordering", "nulls_ordering") {
		return key, false
	}
	if elem.Name != "" {
		if t.model.Column(elem.Name) == nil {
			in.errorAt(loc, "column %q does not exist in table %s", elem.Name, t.model.QualifiedName())
			return key, false
		}
		key.Column = elem.Name
	} else {
		_, refsOK := in.tableColumns(t, elem.Expr, "an index expression")
		sql, sqlOK := in.expression(elem.Expr, loc)
		if !refsOK || !sqlOK {
			return key, false
		}
		key.Expression = sql
	}

	if (elem.Ordering != pg.SortByDir_SORTBY_DEFAULT || elem.NullsOrdering != pg.SortByNulls_SORTBY_NULLS_DEFAULT) && method != "btree" {
		in.errorAt(loc, "access method %q does not support ASC/DESC/NULLS FIRST/NULLS LAST options", method)
		return key, false
	}
	switch elem.Ordering {
	case pg.SortByDir_SORTBY_DEFAULT, pg.SortByDir_SORTBY_ASC:
	case pg.SortByDir_SORTBY_DESC:
		key.Descending = true
	default:
		in.errorAt(loc, "unsupported index key ordering %s", elem.Ordering)
		return key, false
	}
	switch elem.NullsOrdering {
	case pg.SortByNulls_SORTBY_NULLS_FIRST:
		key.NullsFirst = true
	case pg.SortByNulls_SORTBY_NULLS_LAST:
	default:
		key.NullsFirst = key.Descending // PostgreSQL's default
	}
	return key, true
}

// warnDuplicateIndex warns about an index identical to another index or to
// the index of a constraint: it costs writes and space for nothing.
func (in *interpreter) warnDuplicateIndex(t *tableState, idx *schema.Index, loc int32) {
	for _, other := range t.model.Indexes {
		if other.Unique == idx.Unique && other.Method == idx.Method && other.Where == idx.Where && slices.Equal(other.Keys, idx.Keys) {
			in.warnAt(loc, "index %q duplicates index %q", idx.Name, other.Name)
			return
		}
	}
	if idx.Method != "btree" || idx.Where != "" {
		return
	}
	columns := make([]string, 0, len(idx.Keys))
	for _, k := range idx.Keys {
		if k.Column == "" || k.Descending || k.NullsFirst {
			return
		}
		columns = append(columns, k.Column)
	}
	if pk := t.model.PrimaryKey; pk != nil && slices.Equal(pk.Columns, columns) {
		in.warnAt(loc, "index %q duplicates the index of primary key %q", idx.Name, pk.Name)
		return
	}
	for _, u := range t.model.Uniques {
		if slices.Equal(u.Columns, columns) {
			in.warnAt(loc, "index %q duplicates the index of unique constraint %q", idx.Name, u.Name)
			return
		}
	}
}
