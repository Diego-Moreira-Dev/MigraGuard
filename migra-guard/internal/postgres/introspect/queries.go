package introspect

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/migraguard/migra-guard/internal/postgres/pgtypes"
	"github.com/migraguard/migra-guard/internal/schema"
)

// userSchemas selects the schemas that belong to the user: not PostgreSQL's
// own (pg_catalog, information_schema, pg_toast, temporary schemas), and not
// created by an extension. Every query restricts itself to them.
const userSchemas = `WITH user_schemas AS (
	SELECT n.oid FROM pg_catalog.pg_namespace n
	WHERE n.nspname <> 'information_schema' AND n.nspname NOT LIKE 'pg\_%'
	  AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_depend d
	                  WHERE d.classid = 'pg_catalog.pg_namespace'::pg_catalog.regclass AND d.objid = n.oid AND d.deptype = 'e')
)
`

// extensionMember is true for objects created by an extension. They are
// reported once, as the extension, rather than one by one.
const extensionMember = `EXISTS (SELECT 1 FROM pg_catalog.pg_depend d
	WHERE d.classid = %s::pg_catalog.regclass AND d.objid = %s AND d.deptype = 'e')`

func memberOf(catalog, oid string) string {
	return fmt.Sprintf(extensionMember, "'pg_catalog."+catalog+"'", oid)
}

func (r *reader) readSchemas(ctx context.Context) error {
	rows, err := r.tx.Query(ctx, userSchemas+`
SELECT n.oid, n.nspname FROM pg_catalog.pg_namespace n
WHERE n.oid IN (SELECT oid FROM user_schemas) ORDER BY n.nspname`)
	if err != nil {
		return err
	}
	var oid uint32
	var name string
	_, err = pgx.ForEachRow(rows, []any{&oid, &name}, func() error {
		s := &schema.Schema{Name: name}
		r.schemas[oid] = s
		r.db.Schemas = append(r.db.Schemas, s)
		return nil
	})
	return err
}

func (r *reader) readRelations(ctx context.Context) error {
	rows, err := r.tx.Query(ctx, userSchemas+`
SELECT c.oid, c.relnamespace, c.relname, c.relkind::text, c.relpersistence::text, c.relispartition, c.relrowsecurity,
       EXISTS (SELECT 1 FROM pg_catalog.pg_inherits i WHERE i.inhrelid = c.oid) AS inherits,
       EXISTS (SELECT 1 FROM pg_catalog.pg_depend d
               WHERE d.classid = 'pg_catalog.pg_class'::pg_catalog.regclass AND d.objid = c.oid
                 AND d.refclassid = 'pg_catalog.pg_class'::pg_catalog.regclass AND d.deptype IN ('a', 'i')) AS owned_by_column,
       `+memberOf("pg_class", "c.oid")+` AS extension_member
FROM pg_catalog.pg_class c
WHERE c.relnamespace IN (SELECT oid FROM user_schemas) AND c.relkind IN ('r', 'p', 'v', 'm', 'S', 'f')
ORDER BY c.relnamespace, c.relname`)
	if err != nil {
		return err
	}
	var (
		oid, nsp                                   uint32
		name, kind, persistence                    string
		partition, rowSecurity, inherits, ownedSeq bool
		extension                                  bool
	)
	_, err = pgx.ForEachRow(rows, []any{&oid, &nsp, &name, &kind, &persistence, &partition, &rowSecurity, &inherits, &ownedSeq, &extension}, func() error {
		s := r.schemas[nsp]
		qualified := s.Name + "." + name
		switch {
		case extension:
			return nil // reported with its extension
		case kind == "r" && partition:
			r.warnf("table %s is a partition; partitioned tables are not supported yet and are ignored", qualified)
		case kind == "r":
			t := &table{model: &schema.Table{Schema: s.Name, Name: name}, columns: make(map[int16]*schema.Column)}
			r.tables[oid] = t
			s.Tables = append(s.Tables, t.model)
			if persistence == "u" {
				r.warnf("table %s is UNLOGGED; unlogged tables are not supported yet, it is read as a regular table", qualified)
			}
			if inherits {
				r.warnf("table %s inherits from another table; table inheritance is not supported yet", qualified)
			}
			if rowSecurity {
				r.warnf("table %s has row level security enabled; policies are not supported yet", qualified)
			}
		case kind == "p":
			r.warnf("table %s is partitioned; partitioned tables are not supported yet and are ignored", qualified)
		case kind == "S" && ownedSeq:
			// The sequence of a serial or identity column: part of the column.
		case kind == "S":
			r.warnf("sequence %s is not owned by a column; standalone sequences are not supported yet and are ignored", qualified)
		default:
			r.warnf("%s %s is not supported yet and is ignored", map[string]string{"v": "view", "m": "materialized view", "f": "foreign table"}[kind], qualified)
		}
		return nil
	})
	return err
}

func (r *reader) readColumns(ctx context.Context) error {
	rows, err := r.tx.Query(ctx, userSchemas+`
SELECT a.attrelid, a.attnum, a.attname,
       et.typname, (t.typtype = 'b' AND et.typtype = 'b' AND et.typnamespace = 'pg_catalog'::pg_catalog.regnamespace) AS builtin,
       (t.typcategory = 'A' AND t.typelem <> 0) AS is_array,
       a.atttypmod, pg_catalog.format_type(a.atttypid, a.atttypmod),
       a.attnotnull, a.attidentity::text, a.attgenerated::text,
       pg_catalog.pg_get_expr(ad.adbin, ad.adrelid, true),
       (SELECT s.relname FROM pg_catalog.pg_depend d JOIN pg_catalog.pg_class s ON s.oid = d.objid
        WHERE d.classid = 'pg_catalog.pg_class'::pg_catalog.regclass AND d.refclassid = 'pg_catalog.pg_class'::pg_catalog.regclass
          AND d.refobjid = a.attrelid AND d.refobjsubid = a.attnum AND d.deptype IN ('a', 'i') AND s.relkind = 'S'),
       a.attcollation <> t.typcollation AS custom_collation
FROM pg_catalog.pg_attribute a
JOIN pg_catalog.pg_class c ON c.oid = a.attrelid
JOIN pg_catalog.pg_type t ON t.oid = a.atttypid
JOIN pg_catalog.pg_type et ON et.oid = CASE WHEN t.typcategory = 'A' AND t.typelem <> 0 THEN t.typelem ELSE t.oid END
LEFT JOIN pg_catalog.pg_attrdef ad ON ad.adrelid = a.attrelid AND ad.adnum = a.attnum
WHERE c.relkind = 'r' AND c.relnamespace IN (SELECT oid FROM user_schemas) AND a.attnum > 0 AND NOT a.attisdropped
ORDER BY a.attrelid, a.attnum`)
	if err != nil {
		return err
	}
	var (
		rel                     uint32
		num                     int16
		name, typname, display  string
		builtin, array, notNull bool
		typmod                  int32
		identity, generated     string
		expr, sequence          *string
		customCollation         bool
	)
	_, err = pgx.ForEachRow(rows, []any{&rel, &num, &name, &typname, &builtin, &array, &typmod, &display, &notNull, &identity, &generated, &expr, &sequence, &customCollation}, func() error {
		t := r.tables[rel]
		if t == nil {
			return nil // a table that is not represented, already reported
		}
		col := &schema.Column{Name: name, NotNull: notNull}
		where := t.model.QualifiedName() + "." + name
		typ, ok := pgtypes.FromCatalog(typname, typmod, array)
		if !builtin || !ok {
			typ = schema.DataType{Name: display}
			r.warnf("column %s has type %s, which is not supported yet", where, display)
		}
		col.Type = typ
		switch generated {
		case "s":
			col.Generated = deref(expr)
		case "v":
			col.Generated = deref(expr)
			r.warnf("column %s is a virtual generated column; only stored generated columns are supported yet", where)
		default:
			col.Default = deref(expr)
		}
		switch identity {
		case "a":
			col.Identity = schema.IdentityAlways
		case "d":
			col.Identity = schema.IdentityByDefault
		}
		col.Sequence = deref(sequence)
		if customCollation {
			r.warnf("column %s has a non-default collation; collations are not supported yet", where)
		}
		t.columns[num] = col
		t.model.Columns = append(t.model.Columns, col)
		return nil
	})
	return err
}

func (r *reader) readConstraints(ctx context.Context) error {
	rows, err := r.tx.Query(ctx, userSchemas+`
SELECT co.conrelid, co.conname, co.contype::text,
       ARRAY(SELECT a.attname FROM unnest(co.conkey) WITH ORDINALITY k(num, ord)
             JOIN pg_catalog.pg_attribute a ON a.attrelid = co.conrelid AND a.attnum = k.num ORDER BY k.ord)::text[],
       rn.nspname, rc.relname,
       ARRAY(SELECT a.attname FROM unnest(co.confkey) WITH ORDINALITY k(num, ord)
             JOIN pg_catalog.pg_attribute a ON a.attrelid = co.confrelid AND a.attnum = k.num ORDER BY k.ord)::text[],
       co.confupdtype::text, co.confdeltype::text, co.confmatchtype::text,
       co.condeferrable, co.condeferred, co.convalidated, co.connoinherit,
       CASE WHEN co.contype = 'c' THEN pg_catalog.pg_get_expr(co.conbin, co.conrelid, true) END,
       `+r.since(150000, "COALESCE(cardinality(co.confdelsetcols), 0) > 0", "false")+`,
       COALESCE(`+r.since(150000, "i.indnullsnotdistinct", "false")+`, false),
       COALESCE(i.indnatts > i.indnkeyatts, false)
FROM pg_catalog.pg_constraint co
JOIN pg_catalog.pg_class c ON c.oid = co.conrelid
LEFT JOIN pg_catalog.pg_class rc ON rc.oid = co.confrelid
LEFT JOIN pg_catalog.pg_namespace rn ON rn.oid = rc.relnamespace
LEFT JOIN pg_catalog.pg_index i ON i.indexrelid = co.conindid AND co.contype IN ('p', 'u')
WHERE c.relkind = 'r' AND c.relnamespace IN (SELECT oid FROM user_schemas) AND co.contype IN ('p', 'u', 'c', 'f', 'x', 't')
ORDER BY co.conrelid, co.conname`)
	if err != nil {
		return err
	}
	var (
		rel                                      uint32
		name, kind                               string
		columns, refColumns                      []string
		refSchema, refTable                      *string
		updAction, delAction, match              string
		deferrable, deferred, validated, noInh   bool
		check                                    *string
		deleteSetColumns, nullsNotDistinct, incl bool
	)
	_, err = pgx.ForEachRow(rows, []any{&rel, &name, &kind, &columns, &refSchema, &refTable, &refColumns, &updAction, &delAction, &match,
		&deferrable, &deferred, &validated, &noInh, &check, &deleteSetColumns, &nullsNotDistinct, &incl}, func() error {
		t := r.tables[rel]
		if t == nil {
			return nil
		}
		where := fmt.Sprintf("constraint %s of table %s", name, t.model.QualifiedName())
		if !validated {
			r.warnf("%s is NOT VALID: existing rows were not checked", where)
		}
		switch kind {
		case "p":
			t.model.PrimaryKey = &schema.PrimaryKey{Name: name, Columns: columns, Deferrable: deferrable, InitiallyDeferred: deferred}
			r.warnKeyOptions(where, nullsNotDistinct, incl)
		case "u":
			t.model.Uniques = append(t.model.Uniques, &schema.Unique{Name: name, Columns: columns, Deferrable: deferrable, InitiallyDeferred: deferred})
			r.warnKeyOptions(where, nullsNotDistinct, incl)
		case "c":
			t.model.Checks = append(t.model.Checks, &schema.Check{Name: name, Expression: deref(check)})
			if noInh {
				r.warnf("%s is NO INHERIT, which is not supported yet", where)
			}
		case "f":
			fk, err := foreignKey(name, columns, deref(refSchema), deref(refTable), refColumns, updAction, delAction, match, deferrable, deferred)
			if err != nil {
				return fmt.Errorf("%s: %w", where, err)
			}
			t.model.ForeignKeys = append(t.model.ForeignKeys, fk)
			if deleteSetColumns {
				r.warnf("%s uses ON DELETE SET NULL/SET DEFAULT with a column list, which is not supported yet", where)
			}
		case "x":
			r.warnf("%s is an exclusion constraint; EXCLUDE is not supported yet and it is ignored", where)
		case "t":
			r.warnf("%s is a constraint trigger; triggers are not supported yet and it is ignored", where)
		}
		return nil
	})
	return err
}

func foreignKey(name string, columns []string, refSchema, refTable string, refColumns []string, upd, del, match string, deferrable, deferred bool) (*schema.ForeignKey, error) {
	onUpdate, updOK := pgtypes.ReferentialAction(upd)
	onDelete, delOK := pgtypes.ReferentialAction(del)
	matchType, matchOK := pgtypes.MatchType(match)
	if !updOK || !delOK || !matchOK {
		return nil, fmt.Errorf("unexpected foreign key codes (update %q, delete %q, match %q)", upd, del, match)
	}
	return &schema.ForeignKey{
		Name: name, Columns: columns, RefSchema: refSchema, RefTable: refTable, RefColumns: refColumns,
		OnUpdate: onUpdate, OnDelete: onDelete, Match: matchType,
		Deferrable: deferrable, InitiallyDeferred: deferred,
	}, nil
}

func (r *reader) warnKeyOptions(where string, nullsNotDistinct, include bool) {
	if nullsNotDistinct {
		r.warnf("%s is NULLS NOT DISTINCT, which is not supported yet", where)
	}
	if include {
		r.warnf("%s has INCLUDE columns, which are not supported yet", where)
	}
}

// Bits of pg_index.indoption.
const (
	indexOptionDesc       = 1
	indexOptionNullsFirst = 2
)

func (r *reader) readIndexes(ctx context.Context) error {
	rows, err := r.tx.Query(ctx, userSchemas+`
SELECT i.indrelid, ic.relname, i.indisunique, am.amname, i.indkey::int2[], i.indoption::int2[],
       i.indnkeyatts, i.indnatts, i.indisvalid,
       pg_catalog.pg_get_expr(i.indpred, i.indrelid, true),
       ARRAY(SELECT pg_catalog.pg_get_indexdef(i.indexrelid, k, true) FROM generate_series(1, i.indnkeyatts) AS k)::text[],
       EXISTS (SELECT 1 FROM unnest(i.indclass::oid[]) AS oc(oid) JOIN pg_catalog.pg_opclass o ON o.oid = oc.oid WHERE NOT o.opcdefault),
       `+r.since(150000, "i.indnullsnotdistinct", "false")+`
FROM pg_catalog.pg_index i
JOIN pg_catalog.pg_class ic ON ic.oid = i.indexrelid
JOIN pg_catalog.pg_class c ON c.oid = i.indrelid
JOIN pg_catalog.pg_am am ON am.oid = ic.relam
WHERE c.relkind = 'r' AND c.relnamespace IN (SELECT oid FROM user_schemas)
  AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_constraint co
                  WHERE co.conindid = i.indexrelid AND co.conrelid = i.indrelid AND co.contype IN ('p', 'u', 'x'))
ORDER BY i.indrelid, ic.relname`)
	if err != nil {
		return err
	}
	var (
		rel                                            uint32
		name, method                                   string
		unique, valid, customOpclass, nullsNotDistinct bool
		keys, options                                  []int16
		keyCount, columnCount                          int16
		predicate                                      *string
		keyDefs                                        []string
	)
	_, err = pgx.ForEachRow(rows, []any{&rel, &name, &unique, &method, &keys, &options, &keyCount, &columnCount, &valid, &predicate, &keyDefs, &customOpclass, &nullsNotDistinct}, func() error {
		t := r.tables[rel]
		if t == nil {
			return nil
		}
		idx := &schema.Index{Name: name, Unique: unique, Method: method, Where: deref(predicate), Keys: make([]schema.IndexKey, 0, keyCount)}
		for k := range int(keyCount) {
			key := schema.IndexKey{
				Descending: options[k]&indexOptionDesc != 0,
				NullsFirst: options[k]&indexOptionNullsFirst != 0,
			}
			if col := t.columns[keys[k]]; keys[k] != 0 && col != nil {
				key.Column = col.Name
			} else {
				key.Expression = keyDefs[k]
			}
			idx.Keys = append(idx.Keys, key)
		}
		t.model.Indexes = append(t.model.Indexes, idx)

		where := fmt.Sprintf("index %s of table %s", name, t.model.QualifiedName())
		var unsupported []string
		if columnCount > keyCount {
			unsupported = append(unsupported, "INCLUDE columns")
		}
		if customOpclass {
			unsupported = append(unsupported, "a non-default operator class")
		}
		if nullsNotDistinct {
			unsupported = append(unsupported, "NULLS NOT DISTINCT")
		}
		if len(unsupported) > 0 {
			r.warnf("%s uses %s, which is not supported yet", where, strings.Join(unsupported, " and "))
		}
		if !valid {
			r.warnf("%s is invalid, probably left by a failed CREATE INDEX CONCURRENTLY; it does not enforce or speed up anything", where)
		}
		return nil
	})
	return err
}

// readOtherObjects reports the objects the model does not represent yet.
func (r *reader) readOtherObjects(ctx context.Context) error {
	queries := []struct {
		sql    string
		report func(kind, name string, count int)
	}{
		{
			`SELECT 'extension', e.extname, 1 FROM pg_catalog.pg_extension e WHERE e.extname <> 'plpgsql' ORDER BY e.extname`,
			func(_, name string, _ int) {
				r.warnf("extension %s is installed; extensions are not supported yet, and the objects they create are ignored", name)
			},
		},
		{
			userSchemas + `SELECT CASE t.typtype WHEN 'e' THEN 'enum type' WHEN 'd' THEN 'domain' WHEN 'r' THEN 'range type' ELSE 'composite type' END,
       n.nspname || '.' || t.typname, 1
FROM pg_catalog.pg_type t JOIN pg_catalog.pg_namespace n ON n.oid = t.typnamespace
WHERE t.typnamespace IN (SELECT oid FROM user_schemas) AND t.typtype IN ('e', 'd', 'r', 'c')
  AND (t.typtype <> 'c' OR (SELECT c.relkind FROM pg_catalog.pg_class c WHERE c.oid = t.typrelid) = 'c')
  AND NOT ` + memberOf("pg_type", "t.oid") + `
ORDER BY 2`,
			func(kind, name string, _ int) { r.warnf("%s %s is not supported yet and is ignored", kind, name) },
		},
		{
			userSchemas + `SELECT 'function', n.nspname, count(*)::int
FROM pg_catalog.pg_proc p JOIN pg_catalog.pg_namespace n ON n.oid = p.pronamespace
WHERE p.pronamespace IN (SELECT oid FROM user_schemas) AND NOT ` + memberOf("pg_proc", "p.oid") + `
GROUP BY n.nspname ORDER BY n.nspname`,
			func(_, schemaName string, count int) {
				r.warnf("schema %s has %d functions or procedures; they are not supported yet and are ignored", schemaName, count)
			},
		},
		{
			userSchemas + `SELECT 'trigger', n.nspname || '.' || c.relname, count(*)::int
FROM pg_catalog.pg_trigger tg JOIN pg_catalog.pg_class c ON c.oid = tg.tgrelid JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE NOT tg.tgisinternal AND c.relnamespace IN (SELECT oid FROM user_schemas)
  AND NOT EXISTS (SELECT 1 FROM pg_catalog.pg_constraint co WHERE co.oid = tg.tgconstraint)
GROUP BY 2 ORDER BY 2`,
			func(_, tableName string, count int) {
				r.warnf("table %s has %d triggers; triggers are not supported yet and are ignored", tableName, count)
			},
		},
	}
	for _, q := range queries {
		rows, err := r.tx.Query(ctx, q.sql)
		if err != nil {
			return err
		}
		var kind, name string
		var count int
		if _, err := pgx.ForEachRow(rows, []any{&kind, &name, &count}, func() error {
			q.report(kind, name, count)
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
