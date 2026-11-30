// Package postgres connects to PostgreSQL servers. Its subpackages hold the
// rest of the engine-specific code: parsing the desired schema (parser),
// reading the current one (introspect) and the supported types (pgtypes).
package postgres

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Supported server versions, as server_version_num.
const (
	MinServerVersion = 140000 // PostgreSQL 14
	// MaxTestedServerVersion is the newest major version tested; newer
	// servers are used with a warning.
	MaxTestedServerVersion = 189999 // PostgreSQL 18.x
)

// connectTimeout bounds connection establishment, which otherwise waits for
// the operating system's TCP timeout on an unreachable host.
const connectTimeout = 15 * time.Second

// applicationName identifies MigraGuard sessions in pg_stat_activity.
const applicationName = "migra-guard"

// ErrInvalidURL reports a connection string the driver cannot parse.
var ErrInvalidURL = errors.New("the database URL is invalid")

// Conn is an open connection and what is known about its server.
type Conn struct {
	*pgx.Conn
	// ServerVersion is server_version_num, for example 170012.
	ServerVersion int
}

// Connect opens a connection to the database at url and checks that the
// server version is supported.
//
// Error messages never contain url: the driver's own message for an
// unparsable connection string redacts passwords on a best-effort basis
// only, so it is replaced by ErrInvalidURL.
func Connect(ctx context.Context, url string) (*Conn, error) {
	cfg, err := pgx.ParseConfig(url)
	if err != nil {
		return nil, ErrInvalidURL
	}
	cfg.RuntimeParams["application_name"] = applicationName
	if cfg.ConnectTimeout == 0 || cfg.ConnectTimeout > connectTimeout {
		cfg.ConnectTimeout = connectTimeout
	}

	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		// pgconn.ConnectError names the user and database, never the password.
		return nil, fmt.Errorf("connecting to the database: %w", err)
	}
	version, err := serverVersion(ctx, conn)
	if err != nil {
		_ = conn.Close(ctx)
		return nil, err
	}
	if version < MinServerVersion {
		_ = conn.Close(ctx)
		return nil, fmt.Errorf("PostgreSQL %s is not supported: MigraGuard requires PostgreSQL 14 or later", formatVersion(version))
	}
	return &Conn{Conn: conn, ServerVersion: version}, nil
}

// Close closes the connection.
func (c *Conn) Close(ctx context.Context) error {
	return c.Conn.Close(ctx)
}

// Tested reports whether the server's major version has been tested.
func (c *Conn) Tested() bool {
	return c.ServerVersion <= MaxTestedServerVersion
}

// VersionString formats the server version, for example "17.12".
func (c *Conn) VersionString() string {
	return formatVersion(c.ServerVersion)
}

func serverVersion(ctx context.Context, conn *pgx.Conn) (int, error) {
	var text string
	if err := conn.QueryRow(ctx, "SHOW server_version_num").Scan(&text); err != nil {
		return 0, fmt.Errorf("reading the server version: %w", err)
	}
	version, err := strconv.Atoi(text)
	if err != nil {
		return 0, fmt.Errorf("unexpected server_version_num %q", text)
	}
	return version, nil
}

// formatVersion renders server_version_num: 170012 → "17.12".
func formatVersion(num int) string {
	return fmt.Sprintf("%d.%d", num/10000, num%10000)
}

// IsConnectError reports whether err is a failure to establish a connection.
func IsConnectError(err error) bool {
	var connectErr *pgconn.ConnectError
	return errors.Is(err, ErrInvalidURL) || errors.As(err, &connectErr)
}
