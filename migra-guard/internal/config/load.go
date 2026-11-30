package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"go.yaml.in/yaml/v3"
)

// maxFileSize bounds how much of a configuration file is read. Real files are
// well under a kilobyte; the limit keeps a mistaken --config (a large dump, a
// device file) from exhausting memory.
const maxFileSize = 1 << 20

// LookupEnvFunc returns the value of an environment variable and whether it is
// set. os.LookupEnv satisfies it; tests pass a fake environment.
type LookupEnvFunc func(key string) (string, bool)

// Load reads the configuration file at path and returns the resulting
// configuration: defaults applied, environment variable references expanded,
// relative paths resolved against the file's directory and every setting
// validated.
//
// Problems in the file's content are reported as a *ValidationError that lists
// every issue found. If the file does not exist, the error wraps fs.ErrNotExist.
func Load(path string, lookupEnv LookupEnvFunc) (*Config, error) {
	file, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolving configuration path %q: %w", path, err)
	}
	data, err := readFile(file)
	if err != nil {
		return nil, err
	}
	return parse(file, data, lookupEnv)
}

func readFile(file string) ([]byte, error) {
	f, err := os.Open(file) //nolint:gosec // G304: reading the file the user selected is the purpose of Load.
	if err != nil {
		return nil, fmt.Errorf("reading configuration: %w", err)
	}
	defer f.Close() // read-only: a close error cannot lose data
	data, err := io.ReadAll(io.LimitReader(f, maxFileSize+1))
	if err != nil {
		return nil, fmt.Errorf("reading configuration %s: %w", file, err)
	}
	if len(data) > maxFileSize {
		return nil, fmt.Errorf("reading configuration %s: file is larger than %d bytes", file, maxFileSize)
	}
	return data, nil
}

// parse builds a Config from the content of a configuration file. file is the
// absolute path of the file, used to resolve relative paths.
func parse(file string, data []byte, lookupEnv LookupEnvFunc) (*Config, error) {
	invalid := func(issues []Issue) error {
		sortIssues(issues)
		return &ValidationError{File: file, Issues: issues}
	}

	root, err := decodeDocument(data)
	if err != nil {
		return nil, invalid([]Issue{{Message: err.Error()}})
	}

	structure := newStructureCheck()
	structure.mapping(root, reflect.TypeFor[Config](), "")
	if len(structure.shape) > 0 {
		// Values of the wrong kind make decoding meaningless.
		return nil, invalid(append(structure.unknown, structure.shape...))
	}

	cfg := &Config{File: file}
	if err := root.Decode(cfg); err != nil {
		return nil, invalid(append(structure.unknown, decodeIssues(err)...))
	}

	v := &validator{lines: structure.lines}
	cfg.applyDefaults()
	cfg.expandEnv(lookupEnv, v)
	cfg.resolvePaths()
	cfg.validate(v)

	// Unknown settings are reported together with invalid values so that one
	// run shows every problem in the file.
	if issues := append(structure.unknown, v.errs...); len(issues) > 0 {
		return nil, invalid(issues)
	}
	cfg.warnings = v.warns
	return cfg, nil
}

// decodeDocument parses data as a single YAML document whose root is a mapping.
func decodeDocument(data []byte) (*yaml.Node, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errors.New("the file is empty")
		}
		return nil, yamlSyntaxError(err)
	}
	var next yaml.Node
	switch err := dec.Decode(&next); {
	case errors.Is(err, io.EOF):
	case err != nil:
		return nil, yamlSyntaxError(err)
	default:
		return nil, errors.New("the file contains several YAML documents; only one is supported")
	}
	if len(doc.Content) == 0 {
		return nil, errors.New("the file is empty")
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("line %d: the top level must be a mapping of settings, such as \"version: %d\"", root.Line, CurrentVersion)
	}
	return root, nil
}

func yamlSyntaxError(err error) error {
	return fmt.Errorf("invalid YAML: %s", strings.TrimPrefix(err.Error(), "yaml: "))
}

// decodeIssues converts a YAML decoding error into issues. checkStructure has
// ruled out values of the wrong kind, so these are failed scalar conversions
// (such as "version: one") and duplicate keys.
func decodeIssues(err error) []Issue {
	var typeErr *yaml.TypeError
	if !errors.As(err, &typeErr) {
		return []Issue{{Message: err.Error()}}
	}
	issues := make([]Issue, 0, len(typeErr.Errors))
	for _, msg := range typeErr.Errors {
		issues = append(issues, Issue{Message: msg})
	}
	return issues
}

// applyDefaults fills in the settings omitted from the file.
func (c *Config) applyDefaults() {
	if c.Database.Driver == "" {
		c.Database.Driver = DriverPostgres
	}
	if c.Schema.Path == "" {
		c.Schema.Path = DefaultSchemaPath
	}
	if c.Schema.FilePattern == "" {
		c.Schema.FilePattern = DefaultSchemaFilePattern
	}
	if c.Schema.Exclude == nil {
		c.Schema.Exclude = []string{}
	}
	if c.Migrations.Directory == "" {
		c.Migrations.Directory = DefaultMigrationsDirectory
	}
	if c.Migrations.Table == "" {
		c.Migrations.Table = DefaultMigrationsTable
	}
}

// expandEnv expands environment variable references in database.url, the
// only setting that supports them: it is the value that legitimately differs
// between environments and that carries credentials. A reference in any other
// setting is an error, rather than literal text that would surface later as a
// puzzling path or table name.
func (c *Config) expandEnv(lookupEnv LookupEnvFunc, v *validator) {
	raw := c.Database.URL
	c.Database.fromEnv = strings.Contains(raw, "${")
	expanded, missing, err := expandEnvRefs(raw, lookupEnv)
	switch {
	case err != nil:
		v.errorf("database.url", "%v", err)
		c.Database.URL = ""
	case len(missing) > 0:
		// Never keep a partially expanded URL, such as one without its password.
		c.Database.URL = ""
		c.Database.unresolved = missing
	default:
		c.Database.URL = expanded
		if !c.Database.fromEnv && hasPassword(expanded) {
			v.warnf("database.url", "contains a plain-text password; keep credentials out of the configuration file with url: ${%s}", DatabaseURLEnv)
		}
	}

	for _, s := range c.literalSettings() {
		if strings.Contains(s.value, "${") {
			v.errorf(s.field, "environment variable references (${...}) are only supported in database.url")
		}
	}
}

// setting is a string setting identified by its dotted path.
type setting struct {
	field string
	value string
}

// literalSettings lists the string settings that are used literally.
func (c *Config) literalSettings() []setting {
	settings := []setting{
		{"database.driver", c.Database.Driver},
		{"schema.path", c.Schema.Path},
		{"schema.file_pattern", c.Schema.FilePattern},
	}
	for i, pattern := range c.Schema.Exclude {
		settings = append(settings, setting{fmt.Sprintf("schema.exclude[%d]", i), pattern})
	}
	return append(settings,
		setting{"migrations.directory", c.Migrations.Directory},
		setting{"migrations.table", c.Migrations.Table},
	)
}

// resolvePaths makes relative paths absolute, relative to the directory of the
// configuration file, so that commands behave the same from any working
// directory.
func (c *Config) resolvePaths() {
	base := filepath.Dir(c.File)
	c.Schema.Path = resolvePath(base, c.Schema.Path)
	c.Migrations.Directory = resolvePath(base, c.Migrations.Directory)
}

func resolvePath(base, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(base, path)
}
