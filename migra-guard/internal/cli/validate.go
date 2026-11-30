package cli

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/migraguard/migra-guard/internal/config"
	"github.com/migraguard/migra-guard/internal/postgres/parser"
	"github.com/migraguard/migra-guard/internal/project"
	"github.com/migraguard/migra-guard/internal/schema"
)

func newValidateCommand(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "validate",
		Short: "Validate the configuration and the desired schema",
		Long: `Validate the configuration file and the desired schema, without connecting
to any database.

The SQL files of the desired schema are read in order and interpreted the way
PostgreSQL would execute them on an empty database: syntax, types, references
between tables, constraints and indexes are checked, and every problem is
reported with its file, line and column. Nothing is executed.

Exit status: 0 when valid (warnings do not fail the command), 3 when the
configuration file is invalid, 4 when the desired schema is invalid.`,
		Example: `  migra-guard validate
  migra-guard validate --config database/migra-guard.yaml
  migra-guard validate --json`,
		Args: cobra.NoArgs,
		RunE: run(func(*cobra.Command, []string) error {
			cfg, err := a.loadConfig()
			if err != nil {
				return err
			}
			desired, err := a.loadDesiredSchema(cfg)
			if err != nil {
				return err
			}
			warnings := append(configIssueViews(cfg.File, cfg.Warnings()), schemaIssueViews(desired.warnings)...)
			if a.out.json {
				return a.out.writeJSON(validateReport{
					Config:   cfg.File,
					Files:    desired.fileNames(),
					Warnings: warnings,
					Schema:   desired.db,
				})
			}
			a.printValidation(cfg, desired, warnings)
			return nil
		}),
	}
}

// desiredSchema is the desired schema read from the project's SQL files.
type desiredSchema struct {
	files    []project.SchemaFile
	db       *schema.Database
	warnings []schema.Issue
}

func (d *desiredSchema) fileNames() []string {
	names := make([]string, len(d.files))
	for i, f := range d.files {
		names[i] = f.Name
	}
	return names
}

// loadDesiredSchema reads and interprets the desired schema. Problems with
// the schema carry ExitValidation.
func (a *app) loadDesiredSchema(cfg *config.Config) (*desiredSchema, error) {
	files, err := project.SchemaFiles(filepath.Dir(cfg.File), cfg.Schema)
	switch {
	case errors.Is(err, project.ErrSchemaNotFound):
		return nil, withHint(ExitValidation, err, "create it, or point schema.path in "+cfg.File+" at the desired schema")
	case err != nil:
		return nil, err
	case len(files) == 0:
		return nil, withHint(ExitValidation,
			fmt.Errorf("no schema files matching %q found in %s", cfg.Schema.FilePattern, cfg.Schema.Path),
			"write the desired schema as .sql files in that directory")
	}

	sources := make([]parser.Source, len(files))
	for i, f := range files {
		data, err := os.ReadFile(f.Path)
		if err != nil {
			return nil, fmt.Errorf("reading schema file: %w", err)
		}
		sources[i] = parser.Source{Name: f.Name, SQL: string(data)}
	}
	a.logger.Debug("schema files read", "count", len(files), "path", cfg.Schema.Path)

	db, warnings, err := parser.Parse(sources)
	if err != nil {
		var invalid *schema.ValidationError
		if errors.As(err, &invalid) {
			return nil, withCode(ExitValidation, err)
		}
		return nil, err
	}
	return &desiredSchema{files: files, db: db, warnings: warnings}, nil
}

// validateReport is the JSON document printed by the validate command.
type validateReport struct {
	Config   string           `json:"config"`
	Files    []string         `json:"files"`
	Warnings []issueView      `json:"warnings"`
	Schema   *schema.Database `json:"schema"`
}

func (a *app) printValidation(cfg *config.Config, desired *desiredSchema, warnings []issueView) {
	a.out.infof("Schema: %s (%s)\n", cfg.Schema.Path, plural(len(desired.files), "file", "files"))
	a.printSchemaSummary(desired.db, warnings, "The desired schema is valid:")
}

// printSchemaSummary lists the tables of a model, then the warnings, then a
// line of counts introduced by conclusion.
func (a *app) printSchemaSummary(db *schema.Database, warnings []issueView, conclusion string) {
	o := a.out
	var table bytes.Buffer
	tw := tabwriter.NewWriter(&table, 0, 0, 2, ' ', 0)
	var schemas, tables, indexes int
	for _, s := range db.Schemas {
		// "public" exists in every database: count it only when used.
		if s.Name != "public" || len(s.Tables) > 0 {
			schemas++
		}
		for _, t := range s.Tables {
			tables++
			indexes += len(t.Indexes)
			fmt.Fprintf(tw, "  %s\t%s\t%s\n", t.QualifiedName(), plural(len(t.Columns), "column", "columns"), tableFeatures(t))
		}
	}
	_ = tw.Flush() // writing to a bytes.Buffer cannot fail
	if table.Len() > 0 {
		o.infof("\n")
		for line := range strings.Lines(table.String()) {
			o.infof("%s\n", strings.TrimRight(line, " \n"))
		}
	}

	if len(warnings) > 0 {
		o.printf("\nWarnings:\n")
		for _, w := range warnings {
			o.printf("  %s %s\n", paint(o.color, ansiYellow, "!"), formatIssueView(w))
		}
	}
	o.infof("\n%s %s, %s, %s.\n", paint(o.color, ansiGreen, conclusion),
		plural(schemas, "schema", "schemas"), plural(tables, "table", "tables"), plural(indexes, "index", "indexes"))
}

// tableFeatures summarizes a table's constraints and indexes.
func tableFeatures(t *schema.Table) string {
	var parts []string
	if t.PrimaryKey != nil {
		parts = append(parts, "primary key")
	}
	for _, f := range []struct {
		n              int
		single, plural string
	}{
		{len(t.Uniques), "unique constraint", "unique constraints"},
		{len(t.Checks), "check", "checks"},
		{len(t.ForeignKeys), "foreign key", "foreign keys"},
		{len(t.Indexes), "index", "indexes"},
	} {
		if f.n > 0 {
			parts = append(parts, plural(f.n, f.single, f.plural))
		}
	}
	return strings.Join(parts, ", ")
}

func plural(n int, single, plural string) string {
	if n == 1 {
		return "1 " + single
	}
	return fmt.Sprintf("%d %s", n, plural)
}

// formatIssueView renders an issue as "file:line:column: field: message".
func formatIssueView(issue issueView) string {
	var b strings.Builder
	if issue.File != "" {
		b.WriteString(issue.File)
		if issue.Line > 0 {
			fmt.Fprintf(&b, ":%d", issue.Line)
			if issue.Column > 0 {
				fmt.Fprintf(&b, ":%d", issue.Column)
			}
		}
		b.WriteString(": ")
	}
	if issue.Field != "" {
		b.WriteString(issue.Field + ": ")
	}
	b.WriteString(issue.Message)
	return b.String()
}
