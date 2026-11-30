package pgtypes

import "testing"

func TestFromCatalog(t *testing.T) {
	t.Parallel()
	tests := []struct {
		typname string
		typmod  int32
		array   bool
		want    string
	}{
		{"int4", -1, false, "integer"},
		{"int8", -1, true, "bigint[]"},
		{"varchar", -1, false, "character varying"},
		{"varchar", 54, false, "character varying(50)"},
		{"bpchar", 5, false, "character(1)"},
		{"numeric", -1, false, "numeric"},
		{"numeric", (10<<16 | 2) + 4, false, "numeric(10,2)"},
		{"numeric", (10 << 16) + 4, false, "numeric(10,0)"},
		// PostgreSQL 15+ encodes a negative scale in 11 bits: numeric(5,-2).
		{"numeric", (5<<16 | (-2 & 0x7ff)) + 4, false, "numeric(5,-2)"},
		{"timestamp", -1, false, "timestamp without time zone"},
		{"timestamptz", 3, false, "timestamp(3) with time zone"},
		{"timestamptz", 0, true, "timestamp(0) with time zone[]"},
		{"jsonb", -1, false, "jsonb"},
	}
	for _, tt := range tests {
		typ, ok := FromCatalog(tt.typname, tt.typmod, tt.array)
		if !ok || typ.String() != tt.want {
			t.Errorf("FromCatalog(%q, %d, %v) = %s, %v; want %s", tt.typname, tt.typmod, tt.array, typ, ok, tt.want)
		}
	}
	for _, name := range []string{"float8", "money", "int4range", "mood"} {
		if _, ok := FromCatalog(name, -1, false); ok {
			t.Errorf("FromCatalog(%q) is supported, want unsupported", name)
		}
	}
}
