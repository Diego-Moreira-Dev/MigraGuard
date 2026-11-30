package cli

import (
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/migraguard/migra-guard/internal/config"
	"github.com/migraguard/migra-guard/internal/project"
)

func newInitCommand(a *app) *cobra.Command {
	var force bool
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Create a new MigraGuard project",
		Long: `Create the files of a new MigraGuard project:

  migra-guard.yaml   the configuration file (or the file given with --config)
  schema/            the desired schema, as .sql files
  migrations/        the versioned migration files

The directories are created next to the configuration file. Existing
directories and their content are left untouched. An existing configuration
file is replaced only with --force.`,
		Example: `  # Create a project in the current directory
  migra-guard init

  # Create a project in ./database
  migra-guard init --config database/migra-guard.yaml`,
		Args: cobra.NoArgs,
		RunE: run(func(*cobra.Command, []string) error {
			res, err := project.Init(a.configFile(), project.Options{Force: force})
			if errors.Is(err, project.ErrConfigExists) {
				return withHint(ExitError, err, "use --force to replace it with a new default configuration file")
			}
			if err != nil {
				return err
			}
			a.logger.Debug("project initialized", "directory", res.Dir)
			if a.out.json {
				return a.out.writeJSON(res)
			}
			a.printInit(res)
			return nil
		}),
	}
	cmd.Flags().BoolVar(&force, "force", false, "replace an existing configuration file")
	return cmd
}

func (a *app) printInit(res *project.Result) {
	o := a.out
	o.infof("Initialized MigraGuard project in %s\n\n", res.Dir)
	for _, entry := range res.Entries {
		o.infof("  %s  %s\n", o.styleAction(entry.Action), entry.Path)
	}

	checkCommand := "migra-guard config"
	if file := a.configFile(); file != config.DefaultFileName {
		checkCommand = fmt.Sprintf("migra-guard --config %s config", file)
	}
	o.infof(`
Next steps:
  1. Store the URL of your database in the %[1]s
     environment variable, for example:
       export %[1]s='postgres://user:password@localhost:5432/app'
  2. Describe the desired schema in .sql files in the schema directory.
  3. Check the configuration: %[2]s
`, config.DatabaseURLEnv, checkCommand)
}

// styleAction renders an init action as a fixed-width, colored label.
func (o *output) styleAction(action project.Action) string {
	label := fmt.Sprintf("%-11s", action)
	switch action {
	case project.Created:
		return paint(o.color, ansiGreen, label)
	case project.Overwritten:
		return paint(o.color, ansiYellow, label)
	default:
		return label
	}
}
