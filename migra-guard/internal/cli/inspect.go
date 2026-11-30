package cli

import (
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/migraguard/migra-guard/internal/config"
	"github.com/migraguard/migra-guard/internal/postgres"
	"github.com/migraguard/migra-guard/internal/postgres/introspect"
	"github.com/migraguard/migra-guard/internal/schema"
)

func newInspectCommand(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "inspect",
		Short: "Read the current schema of the database",
		Long: `Connect to the database of the configuration (database.url) and read its
current schema from the system catalogs.

The catalogs are read in a single read-only transaction: inspect cannot
modify the database. Objects MigraGuard does not support yet (views, enums,
functions, triggers, ...) are reported as warnings. With --json, the complete
model is printed in the same format as "validate --json", so the two can be
compared.

Exit status: 0 on success, 3 when the configuration is invalid or has no
database URL, 1 when the database cannot be reached or read.`,
		Example: `  MIGRAGUARD_DATABASE_URL='postgres://app@localhost:5432/app' migra-guard inspect
  migra-guard inspect --json`,
		Args: cobra.NoArgs,
		RunE: run(func(cmd *cobra.Command, _ []string) error {
			cfg, err := a.loadConfig()
			if err != nil {
				return err
			}
			url, err := databaseURL(cfg)
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			start := time.Now()
			conn, err := postgres.Connect(ctx, url)
			if err != nil {
				return withHint(ExitError, err, "check database.url and that the server accepts connections")
			}
			defer func() { _ = conn.Close(ctx) }() // read-only session: closing cannot lose anything
			a.logger.Debug("connected", "database", cfg.Database, "server_version", conn.VersionString())

			db, schemaWarnings, err := introspect.Inspect(ctx, conn)
			if err != nil {
				return err
			}
			a.logger.Debug("schema read", "duration", time.Since(start).Round(time.Millisecond))

			warnings := schemaIssueViews(schemaWarnings)
			if !conn.Tested() {
				warnings = append([]issueView{{Message: fmt.Sprintf("PostgreSQL %s is newer than the versions MigraGuard was tested with (14 to 18)", conn.VersionString())}}, warnings...)
			}
			if a.out.json {
				return a.out.writeJSON(inspectReport{
					Database:      cfg.Database.RedactedURL(),
					ServerVersion: conn.VersionString(),
					Warnings:      nonNil(warnings),
					Schema:        db,
				})
			}
			a.out.infof("Database: %s (PostgreSQL %s)\n", cfg.Database.RedactedURL(), conn.VersionString())
			a.printSchemaSummary(db, warnings, "Read")
			return nil
		}),
	}
}

// inspectReport is the JSON document printed by the inspect command.
type inspectReport struct {
	// Database is the URL with credentials masked.
	Database      string           `json:"database"`
	ServerVersion string           `json:"server_version"`
	Warnings      []issueView      `json:"warnings"`
	Schema        *schema.Database `json:"schema"`
}

// databaseURL returns the database URL of the configuration, or a
// configuration error explaining why there is none.
func databaseURL(cfg *config.Config) (string, error) {
	if missing := cfg.Database.UnresolvedEnv(); len(missing) > 0 {
		return "", withHint(ExitConfig,
			fmt.Errorf("database.url is not set: environment variable %s is not set", missing[0]),
			fmt.Sprintf("export %s='postgres://user@host:5432/database'", missing[0]))
	}
	if cfg.Database.URL == "" {
		return "", withHint(ExitConfig, errors.New("database.url is not set in "+cfg.File),
			fmt.Sprintf("add url: ${%s} under database", config.DatabaseURLEnv))
	}
	return cfg.Database.URL, nil
}

func nonNil[T any](items []T) []T {
	if items == nil {
		return []T{}
	}
	return items
}
