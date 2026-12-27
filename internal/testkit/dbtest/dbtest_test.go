//go:build integration

package dbtest_test

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/davecarr1024/denden/internal/postgres"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
)

func TestNewHasTheCurrentSchema(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	if err := postgres.Ready(t.Context(), pool); err != nil {
		t.Errorf("database is not ready: %v", err)
	}
}

func TestEmptyHasNoSchema(t *testing.T) {
	t.Parallel()
	version, err := postgres.SchemaVersion(t.Context(), dbtest.Empty(t))
	if err != nil || version != 0 {
		t.Errorf("schema version = %d, %v; want 0", version, err)
	}
}

func TestDatabasesAreSeparate(t *testing.T) {
	t.Parallel()
	first, second := dbtest.New(t), dbtest.New(t)
	if _, err := first.Exec(t.Context(), "INSERT INTO notes VALUES ('k', 'v')"); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := second.QueryRow(t.Context(), "SELECT count(*) FROM notes").Scan(&count); err != nil || count != 0 {
		t.Errorf("second database has %d notes, %v; want 0", count, err)
	}
}

func TestDatabaseIsDroppedWhenItsTestEnds(t *testing.T) {
	t.Parallel()
	var url string
	t.Run("uses a database", func(t *testing.T) {
		url = dbtest.URL(dbtest.Empty(t))
		// Leave a connection open, as a failing test might.
		if _, err := pgx.Connect(t.Context(), url); err != nil {
			t.Fatalf("the URL does not reach the database: %v", err)
		}
	})

	_, err := pgx.Connect(t.Context(), url)

	const noSuchDatabase = "3D000"
	var refused *pgconn.PgError
	if !errors.As(err, &refused) || refused.Code != noSuchDatabase {
		t.Errorf("connect after the test = %v, want no such database", err)
	}
}

func TestServerSettingsReachTheNewDatabaseUnchanged(t *testing.T) {
	t.Setenv(dbtest.ServerURL, os.Getenv(dbtest.ServerURL)+"&application_name=two%20words")
	var database, application string
	err := dbtest.Empty(t).QueryRow(t.Context(), "SELECT current_database(), current_setting('application_name')").Scan(&database, &application)
	if err != nil || !strings.HasPrefix(database, "test_") || application != "two words" {
		t.Errorf("database %q, application %q, %v; want a new database and the same settings", database, application, err)
	}
}

func TestBadServerSettingsAreExplained(t *testing.T) {
	for _, test := range []struct{ name, url, want string }{
		{"missing", "", "make test"},
		{"malformed", "postgres://user:hunter2@db:port/", dbtest.ServerURL + " is not a valid URL"},
		{"another format", "host=db password = hunter2 port=x", dbtest.ServerURL + " is not a valid URL"},
		{"malformed query", "postgres://db/x?password=first&hunter2", dbtest.ServerURL + " is not a valid URL"},
		{"database in the query", "postgres://db/x?dbname=postgres", "must name its database in the path"},
		{"other name for it", "postgres://db/x?database=postgres", "must name its database in the path"},
		{"unreachable", "postgres://127.0.0.1:1/postgres", "connect to the test server"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv(dbtest.ServerURL, test.url)
			if got := failureOf(t, func(t testing.TB) { dbtest.Empty(t) }); !strings.Contains(got, test.want) {
				t.Errorf("failure %q does not mention %q", got, test.want)
			} else if strings.Contains(got, "hunter2") {
				t.Errorf("failure %q reveals the password", got)
			}
		})
	}
}

// fakeTest stands in for a test, so that its failure can be inspected.
type fakeTest struct {
	testing.TB
	failure string
}

func (*fakeTest) Helper() {}
func (f *fakeTest) Fatalf(format string, args ...any) {
	f.failure = fmt.Sprintf(format, args...)
	runtime.Goexit()
}

// failureOf runs body as a test of its own and returns how it failed.
func failureOf(t *testing.T, body func(testing.TB)) string {
	t.Helper()
	fake := &fakeTest{TB: t}
	done := make(chan struct{})
	go func() {
		defer close(done)
		body(fake)
	}()
	<-done
	return fake.failure
}
