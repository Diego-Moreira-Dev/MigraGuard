//go:build integration

package postgres

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/migraguard/migra-guard/internal/postgres/pgtest"
)

func TestConnectReportsTheServerVersion(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	conn, err := Connect(ctx, pgtest.NewDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if conn.ServerVersion < MinServerVersion || !strings.Contains(conn.VersionString(), ".") {
		t.Errorf("server version %d (%s)", conn.ServerVersion, conn.VersionString())
	}
	var name string
	if err := conn.QueryRow(ctx, "SELECT current_setting('application_name')").Scan(&name); err != nil || name != applicationName {
		t.Errorf("application_name = %q (%v), want %q", name, err, applicationName)
	}
}

func TestWrongPasswordIsNotRevealed(t *testing.T) {
	t.Parallel()
	u, err := url.Parse(pgtest.AdminURL(t))
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword(u.User.Username(), secret)
	_, err = Connect(context.Background(), u.String())
	if err == nil {
		t.Skip("the server does not check passwords (trust authentication)")
	}
	if strings.Contains(err.Error(), secret) {
		t.Errorf("the error reveals the password: %v", err)
	}
	t.Logf("error shown to users: %v", err)
}
