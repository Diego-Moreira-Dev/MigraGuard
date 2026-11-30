package postgres

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

const secret = "s3cr3t-Pa55w0rd"

func TestConnectNeverRevealsThePassword(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tests := []struct {
		name string
		url  string
	}{
		// pgx cannot parse these; its own message would quote them.
		{"invalid sslmode", "postgres://app:" + secret + "@localhost/app?sslmode=bogus"},
		{"keyword/value with spaces around =", "host=localhost password = " + secret + " sslmode=bogus"},
		// A refused connection: nothing listens on port 1.
		{"connection refused", "postgres://app:" + secret + "@127.0.0.1:1/app?sslmode=disable&connect_timeout=5"},
	}
	for _, tt := range tests {
		conn, err := Connect(ctx, tt.url)
		if err == nil {
			_ = conn.Close(ctx)
			t.Fatalf("%s: Connect succeeded", tt.name)
		}
		if strings.Contains(err.Error(), secret) {
			t.Errorf("%s: the error reveals the password: %v", tt.name, err)
		}
		if !IsConnectError(err) {
			t.Errorf("%s: IsConnectError(%v) = false", tt.name, err)
		}
	}
}

func TestInvalidURLError(t *testing.T) {
	t.Parallel()
	_, err := Connect(context.Background(), "postgres://app:"+secret+"@localhost/app?sslmode=bogus")
	if !errors.Is(err, ErrInvalidURL) {
		t.Errorf("error = %v, want ErrInvalidURL", err)
	}
}

func TestFormatVersion(t *testing.T) {
	t.Parallel()
	for num, want := range map[int]string{140025: "14.25", 170012: "17.12", 180007: "18.7"} {
		if got := formatVersion(num); got != want {
			t.Errorf("formatVersion(%d) = %q, want %q", num, got, want)
		}
	}
}
