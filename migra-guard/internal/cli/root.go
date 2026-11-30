package cli

import (
	"github.com/spf13/cobra"

	"github.com/migraguard/migra-guard/internal/config"
	"github.com/migraguard/migra-guard/internal/logging"
	"github.com/migraguard/migra-guard/internal/version"
)

func newRootCommand(a *app) *cobra.Command {
	root := &cobra.Command{
		Use:   "migra-guard",
		Short: "Understand your database changes before they happen",
		Long: `MigraGuard is a standalone database schema migration, diffing, planning
and risk analysis tool.

You declare the desired database schema in SQL files. MigraGuard compares it
with a live database, plans the required changes, classifies their
operational risk and generates migrations for human review. PostgreSQL is the
first supported database.

MigraGuard is in early development: this build validates the desired schema
and reads the current schema of a database; comparing them comes next.`,
		Version:           version.Get().Version,
		SilenceErrors:     true, // Execute reports errors
		SilenceUsage:      true, // a failed command must not print its usage
		PersistentPreRunE: a.setup,
	}
	root.SetVersionTemplate("migra-guard {{.Version}}\n")

	flags := root.PersistentFlags()
	flags.StringVarP(&a.configPath, "config", "c", "",
		`configuration file (default "`+config.DefaultFileName+`", or $`+configEnvVar+`)`)
	flags.BoolVar(&a.jsonOutput, "json", false, "write results to stdout as JSON")
	flags.StringVar(&a.colorMode, "color", string(colorAuto), "colorize output: auto, always or never")
	flags.BoolVarP(&a.verbose, "verbose", "v", false, "write debug logs to stderr")
	flags.BoolVarP(&a.quiet, "quiet", "q", false, "write only results and errors")
	flags.StringVar(&a.logFormat, "log-format", string(logging.FormatText), "format of the logs on stderr: text or json")

	root.AddCommand(
		newInitCommand(a),
		newConfigCommand(a),
		newValidateCommand(a),
		newInspectCommand(a),
		newVersionCommand(a),
	)
	return root
}
