// Package project creates the on-disk layout of a MigraGuard project: the
// configuration file plus the directories that hold the desired schema and
// the migration files.
package project

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/migraguard/migra-guard/internal/config"
)

// Action is what Init did with a path.
type Action string

const (
	// Created means the path did not exist and was created.
	Created Action = "created"
	// Overwritten means an existing configuration file was replaced.
	Overwritten Action = "overwritten"
	// Kept means the path already existed and was left untouched.
	Kept Action = "kept"
)

// Entry reports what Init did with one path.
type Entry struct {
	// Path is relative to the project directory and slash-separated.
	// Directory paths end with a slash.
	Path   string `json:"path"`
	Action Action `json:"action"`
}

// Result describes a successful Init.
type Result struct {
	// Dir is the absolute path of the project directory, which contains the
	// configuration file.
	Dir string `json:"directory"`
	// ConfigFile is the absolute path of the configuration file.
	ConfigFile string  `json:"config_file"`
	Entries    []Entry `json:"entries"`
}

// Options controls Init.
type Options struct {
	// Force allows replacing an existing configuration file.
	Force bool
}

// ErrConfigExists reports that the configuration file already exists and
// Options.Force is not set.
var ErrConfigExists = errors.New("configuration file already exists")

// keepFileName is created in new directories: version control systems do not
// track empty directories.
const keepFileName = ".gitkeep"

// File permissions of created paths. Project files are meant to be committed
// and shared, and hold no secrets (credentials come from the environment).
const (
	dirMode  fs.FileMode = 0o755
	fileMode fs.FileMode = 0o644
)

// Init creates a project whose configuration file is configPath: it writes the
// file from config.Template and creates the schema and migrations directories
// next to it.
//
// Init leaves existing directories and their content untouched and replaces an
// existing configuration file only when opts.Force is set. Every
// precondition is checked before anything is written, so a refused Init
// changes nothing.
func Init(configPath string, opts Options) (*Result, error) {
	file, err := filepath.Abs(configPath)
	if err != nil {
		return nil, fmt.Errorf("resolving %s: %w", configPath, err)
	}
	dir := filepath.Dir(file)
	subdirs := []string{config.DefaultSchemaPath, config.DefaultMigrationsDirectory}

	configExists, err := checkConfigTarget(file, opts.Force)
	if err != nil {
		return nil, err
	}
	for _, sub := range subdirs {
		if err := checkDirTarget(filepath.Join(dir, sub)); err != nil {
			return nil, err
		}
	}

	if err := os.MkdirAll(dir, dirMode); err != nil {
		return nil, fmt.Errorf("creating project directory: %w", err)
	}
	res := &Result{Dir: dir, ConfigFile: file}
	configEntry := Entry{Path: filepath.Base(file), Action: Created}
	if configExists {
		configEntry.Action = Overwritten
		err = replaceFile(file, config.Template())
	} else {
		err = createFile(file, config.Template())
	}
	if err != nil {
		return nil, err
	}
	res.Entries = append(res.Entries, configEntry)

	for _, sub := range subdirs {
		action, err := ensureDir(filepath.Join(dir, sub))
		if err != nil {
			return nil, err
		}
		res.Entries = append(res.Entries, Entry{Path: sub + "/", Action: action})
	}
	return res, nil
}

// checkConfigTarget reports whether the configuration file exists, and fails
// if it must not be written.
func checkConfigTarget(file string, force bool) (exists bool, err error) {
	info, err := os.Stat(file)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	case err != nil:
		return false, fmt.Errorf("checking %s: %w", file, err)
	case info.IsDir():
		return false, fmt.Errorf("%s is a directory", file)
	case !force:
		return true, fmt.Errorf("%w: %s", ErrConfigExists, file)
	}
	return true, nil
}

// checkDirTarget fails if path exists and is not a directory.
func checkDirTarget(path string) error {
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return fmt.Errorf("checking %s: %w", path, err)
	case !info.IsDir():
		return fmt.Errorf("%s exists and is not a directory", path)
	}
	return nil
}

// ensureDir creates path with a keep file unless it already exists.
func ensureDir(path string) (Action, error) {
	err := os.Mkdir(path, dirMode)
	if errors.Is(err, fs.ErrExist) {
		return Kept, nil
	}
	if err != nil {
		return "", fmt.Errorf("creating %s: %w", path, err)
	}
	if err := createFile(filepath.Join(path, keepFileName), nil); err != nil {
		return "", err
	}
	return Created, nil
}

// createFile writes data to a new file and fails if path already exists, so
// that a concurrently created file is never overwritten.
func createFile(path string, data []byte) (err error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fileMode) //nolint:gosec // G304: the path is the project location the user chose.
	if err != nil {
		return fmt.Errorf("creating %s: %w", path, err)
	}
	defer func() {
		if closeErr := f.Close(); err == nil && closeErr != nil {
			err = fmt.Errorf("writing %s: %w", path, closeErr)
		}
		if err != nil {
			_ = os.Remove(path) // best effort: do not leave a partial file behind
		}
	}()
	if _, err := f.Write(data); err != nil {
		return fmt.Errorf("writing %s: %w", path, err)
	}
	return nil
}

// replaceFile replaces path with data atomically: the file has either its old
// or its new content, never a partial one. Its permissions are preserved.
func replaceFile(path string, data []byte) (err error) {
	mode := fileMode
	if info, statErr := os.Stat(path); statErr == nil {
		mode = info.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return fmt.Errorf("replacing %s: %w", path, err)
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name()) // best effort cleanup of the temporary file
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		return fmt.Errorf("replacing %s: %w", path, err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("replacing %s: %w", path, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("replacing %s: %w", path, err)
	}
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		return fmt.Errorf("replacing %s: %w", path, err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("replacing %s: %w", path, err)
	}
	return nil
}
