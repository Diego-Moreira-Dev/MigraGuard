package project

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/migraguard/migra-guard/internal/config"
)

// makeTree creates the given files (slash-separated paths) under dir.
func makeTree(t *testing.T, dir string, files ...string) {
	t.Helper()
	for _, f := range files {
		p := filepath.Join(dir, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("-- "+f+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func names(files []SchemaFile) []string {
	out := make([]string, len(files))
	for i, f := range files {
		out[i] = f.Name
	}
	return out
}

func TestSchemaFilesFromDirectory(t *testing.T) {
	t.Parallel()
	project := t.TempDir()
	schemaDir := filepath.Join(project, "schema")
	makeTree(t, schemaDir,
		"002_user.sql",
		"001_general.sql",
		"010_access.sql",
		"a.sql",
		"a/x.sql",
		"sub/003_more.sql",
		"seed.example.sql",
		"notes.md",
		".hidden.sql",
		".git/ignored.sql",
		".gitkeep",
	)
	cfg := config.SchemaConfig{Path: schemaDir, FilePattern: "*.sql", Exclude: []string{"*.example.sql"}}

	files, err := SchemaFiles(project, cfg)
	if err != nil {
		t.Fatalf("SchemaFiles: %v", err)
	}
	want := []string{
		"schema/001_general.sql",
		"schema/002_user.sql",
		"schema/010_access.sql",
		"schema/a.sql",
		"schema/a/x.sql",
		"schema/sub/003_more.sql",
	}
	if got := names(files); !slices.Equal(got, want) {
		t.Errorf("files = %v\nwant    %v", got, want)
	}
	if want := filepath.Join(schemaDir, "001_general.sql"); files[0].Path != want {
		t.Errorf("Path = %q, want %q", files[0].Path, want)
	}
}

func TestSchemaFilesSingleFile(t *testing.T) {
	t.Parallel()
	project := t.TempDir()
	makeTree(t, project, "db/schema.ddl")
	// A file given explicitly is used even if it does not match the pattern.
	files, err := SchemaFiles(project, config.SchemaConfig{Path: filepath.Join(project, "db", "schema.ddl"), FilePattern: "*.sql"})
	if err != nil {
		t.Fatalf("SchemaFiles: %v", err)
	}
	if got := names(files); !slices.Equal(got, []string{"db/schema.ddl"}) {
		t.Errorf("files = %v", got)
	}
}

func TestSchemaFilesOutsideTheProject(t *testing.T) {
	t.Parallel()
	other := t.TempDir()
	makeTree(t, other, "x.sql")
	files, err := SchemaFiles(t.TempDir(), config.SchemaConfig{Path: other, FilePattern: "*.sql"})
	if err != nil {
		t.Fatalf("SchemaFiles: %v", err)
	}
	if want := filepath.Join(other, "x.sql"); len(files) != 1 || files[0].Name != want {
		t.Errorf("files = %v, want the absolute path %q as name", files, want)
	}
}

func TestSchemaFilesErrors(t *testing.T) {
	t.Parallel()
	_, err := SchemaFiles(t.TempDir(), config.SchemaConfig{Path: filepath.Join(t.TempDir(), "missing"), FilePattern: "*.sql"})
	if !errors.Is(err, ErrSchemaNotFound) {
		t.Errorf("error = %v, want ErrSchemaNotFound", err)
	}

	empty := t.TempDir()
	files, err := SchemaFiles(empty, config.SchemaConfig{Path: empty, FilePattern: "*.sql"})
	if err != nil || len(files) != 0 {
		t.Errorf("empty directory: files %v, error %v", files, err)
	}
}

func TestSchemaFilesFollowsFileSymlinks(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("creating symbolic links needs privileges on Windows")
	}
	project := t.TempDir()
	makeTree(t, project, "shared/common.sql", "schema/001.sql")
	if err := os.Symlink(filepath.Join(project, "shared", "common.sql"), filepath.Join(project, "schema", "000_common.sql")); err != nil {
		t.Fatal(err)
	}
	files, err := SchemaFiles(project, config.SchemaConfig{Path: filepath.Join(project, "schema"), FilePattern: "*.sql"})
	if err != nil {
		t.Fatal(err)
	}
	if got := names(files); !slices.Equal(got, []string{"schema/000_common.sql", "schema/001.sql"}) {
		t.Errorf("files = %v", got)
	}
}
