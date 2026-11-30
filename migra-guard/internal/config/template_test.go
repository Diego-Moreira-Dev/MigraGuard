package config

import (
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

func TestTemplateLoads(t *testing.T) {
	t.Parallel()
	file := writeConfig(t, string(Template()))
	dir := filepath.Dir(file)

	t.Run("database URL set", func(t *testing.T) {
		t.Parallel()
		const url = "postgres://app:pw@localhost:5432/app"
		cfg, err := Load(file, env(map[string]string{DatabaseURLEnv: url}))
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.Database.URL != url {
			t.Errorf("URL = %q, want %q", cfg.Database.URL, url)
		}
		if w := cfg.Warnings(); len(w) != 0 {
			t.Errorf("unexpected warnings: %v (a password from the environment is fine)", w)
		}
		if cfg.Version != CurrentVersion ||
			cfg.Database.Driver != DriverPostgres ||
			cfg.Schema.Path != filepath.Join(dir, DefaultSchemaPath) ||
			cfg.Schema.FilePattern != DefaultSchemaFilePattern ||
			len(cfg.Schema.Exclude) != 0 ||
			cfg.Migrations.Directory != filepath.Join(dir, DefaultMigrationsDirectory) ||
			cfg.Migrations.Table != DefaultMigrationsTable {
			t.Errorf("template values differ from the defaults: %+v", cfg)
		}
	})

	t.Run("database URL unset", func(t *testing.T) {
		t.Parallel()
		cfg, err := Load(file, env(nil))
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		if cfg.Database.URL != "" || !slices.Equal(cfg.Database.UnresolvedEnv(), []string{DatabaseURLEnv}) {
			t.Errorf("URL = %q, UnresolvedEnv() = %q; want empty and [%s]", cfg.Database.URL, cfg.Database.UnresolvedEnv(), DatabaseURLEnv)
		}
	})
}

// TestTemplateDocumentsEverySetting keeps the template complete as settings
// are added: "migra-guard init" is how users discover them.
func TestTemplateDocumentsEverySetting(t *testing.T) {
	t.Parallel()
	root, err := decodeDocument(Template())
	if err != nil {
		t.Fatalf("decoding the template: %v", err)
	}
	check := newStructureCheck()
	check.mapping(root, reflect.TypeFor[Config](), "")
	if len(check.unknown) > 0 || len(check.shape) > 0 {
		t.Fatalf("template has structural issues: %v %v", check.unknown, check.shape)
	}
	for _, path := range settingPaths(reflect.TypeFor[Config](), "") {
		if _, ok := check.lines[path]; !ok {
			t.Errorf("the template does not set %q", path)
		}
	}
}

// settingPaths returns the dotted paths of the leaf settings of struct type t.
func settingPaths(t reflect.Type, prefix string) []string {
	var paths []string
	fields := yamlFields(t)
	for _, name := range fields.names {
		path := joinPath(prefix, name)
		if ft := fields.types[name]; ft.Kind() == reflect.Struct {
			paths = append(paths, settingPaths(ft, path)...)
		} else {
			paths = append(paths, path)
		}
	}
	return paths
}
