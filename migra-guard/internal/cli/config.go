package cli

import (
	"bytes"
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/migraguard/migra-guard/internal/config"
)

func newConfigCommand(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "config",
		Short: "Validate the configuration file and print the resolved settings",
		Long: `Load the configuration file, report every problem it contains and print
the settings MigraGuard will use: defaults applied, environment variables
expanded and relative paths resolved. Passwords in the database URL are
always masked.

The command does not connect to the database. It exits with status 3 when the
configuration file is missing or invalid, so it can serve as a CI check.`,
		Example: `  migra-guard config
  migra-guard config --config database/migra-guard.yaml
  migra-guard config --json`,
		Args: cobra.NoArgs,
		RunE: run(func(*cobra.Command, []string) error {
			cfg, err := a.loadConfig()
			if err != nil {
				return err
			}
			if a.out.json {
				return a.out.writeJSON(newConfigReport(cfg))
			}
			a.printConfig(cfg)
			return nil
		}),
	}
}

// configReport is the JSON document printed by the config command. The
// database URL is masked by config.DatabaseConfig's JSON encoding.
type configReport struct {
	File       string                  `json:"file"`
	Version    int                     `json:"version"`
	Database   config.DatabaseConfig   `json:"database"`
	Schema     config.SchemaConfig     `json:"schema"`
	Migrations config.MigrationsConfig `json:"migrations"`
	Warnings   []config.Issue          `json:"warnings"`
}

func newConfigReport(cfg *config.Config) configReport {
	return configReport{
		File:       cfg.File,
		Version:    cfg.Version,
		Database:   cfg.Database,
		Schema:     cfg.Schema,
		Migrations: cfg.Migrations,
		Warnings:   nonNil(cfg.Warnings()),
	}
}

func (a *app) printConfig(cfg *config.Config) {
	o := a.out
	o.printf("Configuration file: %s\n\n", cfg.File)

	var table bytes.Buffer
	tw := tabwriter.NewWriter(&table, 0, 0, 2, ' ', 0)
	fmt.Fprintf(tw, "version:\t%d\n", cfg.Version)
	fmt.Fprintf(tw, "database:\t\n")
	fmt.Fprintf(tw, "  driver:\t%s\n", cfg.Database.Driver)
	fmt.Fprintf(tw, "  url:\t%s\n", describeURL(cfg.Database))
	fmt.Fprintf(tw, "schema:\t\n")
	fmt.Fprintf(tw, "  path:\t%s\n", cfg.Schema.Path)
	fmt.Fprintf(tw, "  file_pattern:\t%s\n", cfg.Schema.FilePattern)
	fmt.Fprintf(tw, "  exclude:\t%s\n", describeList(cfg.Schema.Exclude))
	fmt.Fprintf(tw, "migrations:\t\n")
	fmt.Fprintf(tw, "  directory:\t%s\n", cfg.Migrations.Directory)
	fmt.Fprintf(tw, "  table:\t%s\n", cfg.Migrations.Table)
	_ = tw.Flush() // writing to a bytes.Buffer cannot fail
	// Section headers have an empty second column, which tabwriter pads with
	// trailing spaces.
	for line := range strings.Lines(table.String()) {
		o.printf("%s\n", strings.TrimRight(line, " \n"))
	}

	warnings := cfg.Warnings()
	if len(warnings) > 0 {
		o.printf("\nWarnings:\n")
		for _, w := range warnings {
			o.printf("  %s %s\n", paint(o.color, ansiYellow, "!"), w)
		}
	}
	o.infof("\n%s\n", paint(o.color, ansiGreen, "The configuration is valid."))
}

// describeURL renders the database URL for people, credentials masked.
func describeURL(db config.DatabaseConfig) string {
	switch missing := db.UnresolvedEnv(); {
	case len(missing) == 1:
		return fmt.Sprintf("(not set: environment variable %s is not set)", missing[0])
	case len(missing) > 1:
		return fmt.Sprintf("(not set: environment variables %s are not set)", strings.Join(missing, ", "))
	case db.URL == "":
		return "(not set)"
	default:
		return db.RedactedURL()
	}
}

func describeList(items []string) string {
	if len(items) == 0 {
		return "(none)"
	}
	return strings.Join(items, ", ")
}
