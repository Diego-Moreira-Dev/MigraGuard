package cli

import (
	"fmt"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/migraguard/migra-guard/internal/version"
)

func newVersionCommand(a *app) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print version and build information",
		Example: `  migra-guard version
  migra-guard version --json`,
		Args: cobra.NoArgs,
		RunE: run(func(*cobra.Command, []string) error {
			info := version.Get()
			if a.out.json {
				return a.out.writeJSON(info)
			}
			a.printVersion(info)
			return nil
		}),
	}
}

func (a *app) printVersion(info version.Info) {
	o := a.out
	o.printf("%s %s\n", paint(o.color, ansiBold, "migra-guard"), info.Version)
	tw := tabwriter.NewWriter(o.stdout, 0, 0, 1, ' ', 0)
	if info.Commit != "" {
		commit := info.Commit
		if info.Modified {
			commit += " (modified)"
		}
		fmt.Fprintf(tw, "  commit:\t%s\n", commit)
	}
	if info.Date != "" {
		fmt.Fprintf(tw, "  date:\t%s\n", info.Date)
	}
	fmt.Fprintf(tw, "  go:\t%s\n", info.GoVersion)
	fmt.Fprintf(tw, "  platform:\t%s\n", info.Platform)
	_ = tw.Flush() // tw writes to stdout, like printf, whose errors are not reported either
}
