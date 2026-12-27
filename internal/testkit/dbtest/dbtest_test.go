//go:build integration

package dbtest_test

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/davecarr1024/denden/internal/postgres"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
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
	first, second := dbtest.Empty(t), dbtest.Empty(t)
	if _, err := first.Exec(t.Context(), "CREATE TABLE marks AS SELECT 1"); err != nil {
		t.Fatal(err)
	}
	var absent bool
	if err := second.QueryRow(t.Context(), "SELECT to_regclass('marks') IS NULL").Scan(&absent); err != nil || !absent {
		t.Errorf("the first database's table is absent from the second = %t, %v; want true", absent, err)
	}
}

func TestTextIsNotSortedByteByByteByDefault(t *testing.T) {
	t.Parallel()
	var differs bool
	err := dbtest.Empty(t).QueryRow(t.Context(), "SELECT 'a_b' < 'a-b' AND 'a_b' > 'a-b' COLLATE \"C\"").Scan(&differs)
	if err != nil || !differs {
		t.Errorf("default order differs from byte order = %t, %v; want true", differs, err)
	}
}

func TestWaitUntilBlockedSeesAWaitingStatement(t *testing.T) {
	t.Parallel()
	pool := dbtest.Empty(t)
	if _, err := pool.Exec(t.Context(), "CREATE TABLE marks AS SELECT 1 AS n"); err != nil {
		t.Fatal(err)
	}
	holder := dbtest.Begin(t, pool)
	if _, err := holder.Exec(t.Context(), "UPDATE marks SET n = 2"); err != nil {
		t.Fatal(err)
	}
	finished := make(chan error, 1)
	go func() {
		_, err := pool.Exec(t.Context(), "UPDATE marks SET n = 3")
		finished <- err
	}()

	dbtest.WaitUntilBlocked(t, pool)

	select {
	case err := <-finished:
		t.Errorf("the statement finished with %v while its row was locked", err)
	default:
	}
	if err := holder.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := eventually.Receive(t, 10*time.Second, "the statement to finish", finished); err != nil {
		t.Error(err)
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
