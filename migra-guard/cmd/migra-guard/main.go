// Command migra-guard is the MigraGuard command-line interface.
//
// MigraGuard is a standalone database schema migration, diffing, planning and
// risk analysis tool. Run "migra-guard --help" for usage.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/migraguard/migra-guard/internal/cli"
)

func main() {
	os.Exit(run())
}

// run executes the CLI and returns its exit code. It is separate from main so
// that deferred calls complete before the process exits.
func run() int {
	// Cancel the context on SIGINT and SIGTERM so that work in progress can
	// stop cleanly instead of being killed mid-operation.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return cli.Execute(ctx, os.Args[1:], cli.Env{
		Stdout:    os.Stdout,
		Stderr:    os.Stderr,
		LookupEnv: os.LookupEnv,
	})
}
