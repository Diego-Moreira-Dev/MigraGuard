package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// TestDatabaseConfigNeverRevealsPasswords exercises every path through which
// a configuration is commonly printed or serialized.
func TestDatabaseConfigNeverRevealsPasswords(t *testing.T) {
	t.Parallel()
	const secret = "s3cr3t-pa55"
	cfg, err := loadString(t, "version: 1\ndatabase:\n  url: ${DB_URL}\n", map[string]string{
		"DB_URL": "postgres://app:" + secret + "@db.internal:5432/app?sslpassword=" + secret,
	})
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !strings.Contains(cfg.Database.URL, secret) {
		t.Fatal("test setup: the loaded URL should contain the password")
	}

	var textLog, jsonLog bytes.Buffer
	slog.New(slog.NewTextHandler(&textLog, nil)).Info("loaded", "database", cfg.Database, "config", cfg)
	slog.New(slog.NewJSONHandler(&jsonLog, nil)).Info("loaded", "database", cfg.Database, "config", cfg)
	jsonOut, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	yamlOut, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}

	outputs := map[string]string{
		"%v":         fmt.Sprintf("%v", cfg.Database),
		"%s":         fmt.Sprint(cfg.Database),
		"%+v Config": fmt.Sprintf("%+v", *cfg),
		"%#v Config": fmt.Sprintf("%#v", *cfg),
		"slog text":  textLog.String(),
		"slog JSON":  jsonLog.String(),
		"JSON":       string(jsonOut),
		"YAML":       string(yamlOut),
	}
	for name, out := range outputs {
		if strings.Contains(out, secret) {
			t.Errorf("%s output reveals the password:\n%s", name, out)
		}
		if !strings.Contains(out, "db.internal") {
			t.Errorf("%s output lacks the (redacted) URL:\n%s", name, out)
		}
	}
}

// TestEverySettingHasAYAMLTag guards structureCheck, which only knows fields
// with a yaml tag: yaml.v3 would decode an untagged field under its lowercased
// name while structureCheck rejected it as unknown.
func TestEverySettingHasAYAMLTag(t *testing.T) {
	t.Parallel()
	for _, typ := range []reflect.Type{
		reflect.TypeFor[Config](),
		reflect.TypeFor[DatabaseConfig](),
		reflect.TypeFor[SchemaConfig](),
		reflect.TypeFor[MigrationsConfig](),
	} {
		for i := range typ.NumField() {
			if f := typ.Field(i); f.IsExported() && f.Tag.Get("yaml") == "" {
				t.Errorf("%s.%s has no yaml tag", typ.Name(), f.Name)
			}
		}
	}
}
