package project

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/migraguard/migra-guard/internal/config"
)

// ErrSchemaNotFound reports that the configured schema path does not exist.
var ErrSchemaNotFound = errors.New("schema path not found")

// SchemaFile is a file of the desired schema.
type SchemaFile struct {
	// Path is the absolute path of the file.
	Path string
	// Name identifies the file in messages: its path relative to the
	// project directory, slash-separated, or Path for a file outside it.
	Name string
}

// SchemaFiles lists the files of the desired schema in the order they are
// interpreted.
//
// When cfg.Path is a file, it is the only one. When it is a directory, its
// files are collected recursively and ordered by their slash-separated path
// relative to that directory, compared byte by byte ("001_a.sql" before
// "002_b.sql", "a.sql" before "a/x.sql"). A file is kept when its name
// matches cfg.FilePattern and no cfg.Exclude pattern. Hidden files and
// directories (whose name starts with ".") are skipped.
//
// projectDir, the directory of the configuration file, is used to name the
// files in messages.
func SchemaFiles(projectDir string, cfg config.SchemaConfig) ([]SchemaFile, error) {
	info, err := os.Stat(cfg.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%w: %s", ErrSchemaNotFound, cfg.Path)
	}
	if err != nil {
		return nil, fmt.Errorf("reading the schema path: %w", err)
	}
	if !info.IsDir() {
		return []SchemaFile{newSchemaFile(projectDir, cfg.Path)}, nil
	}

	var relPaths []string
	err = filepath.WalkDir(cfg.Path, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == cfg.Path {
			return nil
		}
		if strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() || !selected(d.Name(), cfg) {
			return nil
		}
		if !d.Type().IsRegular() && !isFileSymlink(p, d) {
			return nil
		}
		rel, err := filepath.Rel(cfg.Path, p)
		if err != nil {
			return err
		}
		relPaths = append(relPaths, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("listing the schema files: %w", err)
	}
	slices.Sort(relPaths)

	files := make([]SchemaFile, len(relPaths))
	for i, rel := range relPaths {
		files[i] = newSchemaFile(projectDir, filepath.Join(cfg.Path, filepath.FromSlash(rel)))
	}
	return files, nil
}

// selected reports whether a file name matches the pattern and no exclusion.
// The patterns were validated when the configuration was loaded.
func selected(name string, cfg config.SchemaConfig) bool {
	if ok, _ := path.Match(cfg.FilePattern, name); !ok {
		return false
	}
	for _, pattern := range cfg.Exclude {
		if ok, _ := path.Match(pattern, name); ok {
			return false
		}
	}
	return true
}

func isFileSymlink(p string, d fs.DirEntry) bool {
	if d.Type()&fs.ModeSymlink == 0 {
		return false
	}
	info, err := os.Stat(p)
	return err == nil && info.Mode().IsRegular()
}

func newSchemaFile(projectDir, p string) SchemaFile {
	name := p
	if rel, err := filepath.Rel(projectDir, p); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		name = filepath.ToSlash(rel)
	}
	return SchemaFile{Path: p, Name: name}
}
