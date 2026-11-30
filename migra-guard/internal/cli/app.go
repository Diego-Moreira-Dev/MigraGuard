// Package cli implements the migra-guard command-line interface: commands,
// flags, output rendering and exit codes. It translates between the user and
// the domain packages and holds no domain logic of its own.
package cli

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"

	"github.com/spf13/cobra"

	"github.com/migraguard/migra-guard/internal/config"
	"github.com/migraguard/migra-guard/internal/logging"
)

// Env is the process environment of one CLI invocation. Execute takes it
// explicitly, rather than using os.Stdout and os.LookupEnv, so that tests can
// run the complete command tree in-process.
type Env struct {
	Stdout io.Writer
	Stderr io.Writer
	// LookupEnv reads environment variables: os.LookupEnv in production. A
	// nil LookupEnv behaves as an empty environment.
	LookupEnv func(key string) (string, bool)
}

// configEnvVar selects the configuration file when --config is not given.
const configEnvVar = "MIGRAGUARD_CONFIG"

// app is the state shared by the commands of one invocation.
type app struct {
	env Env

	// Global flag values, bound by newRootCommand.
	configPath string
	jsonOutput bool
	colorMode  string
	verbose    bool
	quiet      bool
	logFormat  string

	// Set by setup once the global flags are validated.
	out    *output
	logger *slog.Logger
}

func newApp(env Env) *app {
	if env.LookupEnv == nil {
		env.LookupEnv = func(string) (string, bool) { return "", false }
	}
	return &app{
		env:    env,
		out:    newOutput(env, false, colorNever, false),
		logger: slog.New(slog.DiscardHandler),
	}
}

// setup validates the global flags and prepares output and logging. Cobra
// runs it before every command (PersistentPreRunE).
func (a *app) setup(*cobra.Command, []string) error {
	if a.verbose && a.quiet {
		return withCode(ExitUsage, errors.New("--verbose and --quiet cannot be used together"))
	}
	mode, err := parseColorMode(a.colorMode)
	if err != nil {
		return withCode(ExitUsage, err)
	}
	format, err := logging.ParseFormat(a.logFormat)
	if err != nil {
		return withCode(ExitUsage, fmt.Errorf("--log-format: %w", err))
	}
	a.out = newOutput(a.env, a.jsonOutput, mode, a.quiet)
	a.logger = logging.New(a.env.Stderr, logging.Options{Level: a.logLevel(), Format: format})
	return nil
}

func (a *app) logLevel() slog.Level {
	switch {
	case a.verbose:
		return slog.LevelDebug
	case a.quiet:
		return slog.LevelError
	default:
		return slog.LevelWarn
	}
}

// configFile returns the configuration file to use: --config, then
// $MIGRAGUARD_CONFIG, then the default file name.
func (a *app) configFile() string {
	if a.configPath != "" {
		return a.configPath
	}
	if path, ok := a.env.LookupEnv(configEnvVar); ok && path != "" {
		return path
	}
	return config.DefaultFileName
}

// loadConfig loads and validates the configuration file. Its errors carry
// ExitConfig.
func (a *app) loadConfig() (*config.Config, error) {
	file := a.configFile()
	cfg, err := config.Load(file, a.env.LookupEnv)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, withHint(ExitConfig,
			fmt.Errorf("configuration file %s not found", file),
			"run 'migra-guard init' to create one, or select a file with --config")
	}
	if err != nil {
		return nil, withCode(ExitConfig, err)
	}
	a.logger.Debug("configuration loaded", "file", cfg.File, "database", cfg.Database)
	return cfg, nil
}
