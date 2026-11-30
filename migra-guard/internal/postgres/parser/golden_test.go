package parser

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/migraguard/migra-guard/internal/schema"
)

var update = flag.Bool("update", false, "rewrite the golden files in testdata/golden")

// goldenResult is what a golden file records for one SQL source.
type goldenResult struct {
	Schema   *schema.Database `json:"schema"`
	Warnings []schema.Issue   `json:"warnings"`
}

// TestGolden interprets each testdata/golden/*.sql file and compares the
// model and warnings with the matching .json file. Run
// "go test ./internal/postgres/parser -run TestGolden -update" to rewrite the
// expectations, then review the diff: the golden files are the reference.
func TestGolden(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob(filepath.Join("testdata", "golden", "*.sql"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no golden inputs (%v)", err)
	}
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".sql")
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			sql, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			db, warnings, err := Parse([]Source{{Name: filepath.Base(file), SQL: string(sql)}})
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if warnings == nil {
				warnings = []schema.Issue{}
			}
			got, err := json.MarshalIndent(goldenResult{Schema: db, Warnings: warnings}, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			got = append(got, '\n')

			goldenFile := strings.TrimSuffix(file, ".sql") + ".json"
			if *update {
				if err := os.WriteFile(goldenFile, got, 0o600); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(goldenFile)
			if err != nil {
				t.Fatalf("reading the golden file (run with -update to create it): %v", err)
			}
			if !bytes.Equal(got, want) {
				t.Errorf("model differs from %s (run with -update and review the diff):\n%s", goldenFile, got)
			}
		})
	}
}

// TestParseIsDeterministic interprets the same sources repeatedly and expects
// byte-identical results: map iteration order must never leak into the model.
func TestParseIsDeterministic(t *testing.T) {
	t.Parallel()
	// Each golden file is self-contained: they are parsed separately.
	for _, src := range goldenSources(t) {
		var first []byte
		for range 20 {
			db, warnings, err := Parse([]Source{src})
			if err != nil {
				t.Fatalf("%s: %v", src.Name, err)
			}
			out, err := json.Marshal(goldenResult{Schema: db, Warnings: warnings})
			if err != nil {
				t.Fatal(err)
			}
			if first == nil {
				first = out
			} else if !bytes.Equal(first, out) {
				t.Fatalf("%s: two parses produced different models", src.Name)
			}
		}
	}
}

// goldenSources reads the golden SQL files, one Source each.
func goldenSources(t *testing.T) []Source {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("testdata", "golden", "*.sql"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no golden inputs (%v)", err)
	}
	sources := make([]Source, 0, len(files))
	for _, file := range files {
		sql, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		sources = append(sources, Source{Name: filepath.Base(file), SQL: string(sql)})
	}
	return sources
}
