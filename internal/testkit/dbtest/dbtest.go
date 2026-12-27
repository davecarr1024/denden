// Package dbtest gives each test its own PostgreSQL database, so that tests
// can run at the same time without seeing each other's data.
package dbtest

import (
	"context"
	"crypto/rand"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/davecarr1024/denden/internal/postgres"
)

// ServerURL names the environment variable that locates the PostgreSQL server.
const ServerURL = "DENDEN_TEST_DATABASE_URL"

// New returns a pool on a fresh database with the current schema.
func New(t testing.TB) *pgxpool.Pool {
	t.Helper()
	pool := Empty(t)
	if _, err := postgres.Migrate(context.Background(), pool, postgres.Migrations()); err != nil {
		t.Fatalf("prepare test database: %v", err)
	}
	return pool
}

// Empty returns a pool on a fresh database with no schema. The pool is closed
// and the database dropped when the test ends.
func Empty(t testing.TB) *pgxpool.Pool {
	t.Helper()
	// Cleanup runs after t.Context ends, so everything here uses its own.
	ctx := context.Background()
	pool, err := postgres.Open(ctx, create(ctx, t))
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// URL returns the connection string of a pool from New or Empty, for code that
// opens its own connections.
func URL(pool *pgxpool.Pool) string { return pool.Config().ConnString() }

// create makes a uniquely named database and returns its URL.
func create(ctx context.Context, t testing.TB) string {
	t.Helper()
	server := os.Getenv(ServerURL)
	if server == "" {
		t.Fatalf("%s is not set: run database tests with `make test`, which starts PostgreSQL", ServerURL)
	}
	location, err := url.Parse(server)
	if err == nil {
		_, err = pgx.ParseConfig(server)
	}
	if err != nil || !strings.HasPrefix(location.Scheme, "postgres") {
		// Neither the value nor the cause is shown, because of the password.
		t.Fatalf("%s is not a valid URL", ServerURL)
	}
	if query := location.Query(); query.Has("dbname") || query.Has("database") {
		// They would override the path, and every test would share a database.
		t.Fatalf("%s must name its database in the path", ServerURL)
	}
	name := "test_" + strings.ToLower(rand.Text())
	quoted := pgx.Identifier{name}.Sanitize()

	administer(ctx, t, server, "CREATE DATABASE "+quoted)
	// FORCE disconnects anything a failed test left behind.
	t.Cleanup(func() { administer(ctx, t, server, "DROP DATABASE "+quoted+" WITH (FORCE)") })

	location.Path = "/" + name
	return location.String()
}

// administer runs one statement on the server's own database.
func administer(ctx context.Context, t testing.TB, server, statement string) {
	t.Helper()
	conn, err := pgx.Connect(ctx, server)
	if err != nil {
		t.Fatalf("connect to the test server: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.Exec(ctx, statement); err != nil {
		t.Fatalf("%s: %v", statement, err)
	}
}
