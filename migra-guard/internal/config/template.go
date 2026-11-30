package config

// Template returns the content of the configuration file created by
// "migra-guard init". It documents every setting and loads without errors;
// both properties are enforced by tests.
func Template() []byte {
	return []byte(fileTemplate)
}

const fileTemplate = `# MigraGuard configuration file.
#
# Omitted settings take their default values. Relative paths are resolved
# against the directory that contains this file.

# Configuration format version.
version: 1

database:
  # Database engine. Only "postgres" is supported at the moment.
  driver: postgres
  # Connection URL of the target database. Keep credentials out of this file:
  # ${NAME} is replaced with the value of the environment variable NAME.
  url: ${MIGRAGUARD_DATABASE_URL}

schema:
  # Desired schema: a .sql file, or a directory whose .sql files
  # (subdirectories included) are read in path order.
  path: ./schema
  # When path is a directory, only files whose name matches this pattern are read.
  file_pattern: "*.sql"
  # Name patterns of files to skip, for example ["*.example.sql"].
  exclude: []

migrations:
  # Directory holding the versioned migration files.
  directory: ./migrations
  # Schema-qualified table that records the applied migrations.
  table: migra_guard.migrations
`
