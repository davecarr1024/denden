package postgres_test

import (
	"errors"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/davecarr1024/denden/internal/postgres"
)

func files(names ...string) fstest.MapFS {
	tree := fstest.MapFS{}
	for _, name := range names {
		tree["migrations/"+name] = &fstest.MapFile{Data: []byte("SQL of " + name)}
	}
	return tree
}

// unreachable returns a pool whose server refuses every connection.
func unreachable(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool, err := postgres.Open(t.Context(), "postgres://127.0.0.1:1/denden")
	if err != nil {
		t.Fatalf("Open must not need the database: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func expectError(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("error = %v, want %q", err, want)
	}
}

func TestParseMigrationsReadsFilesInOrder(t *testing.T) {
	t.Parallel()
	got, err := postgres.ParseMigrations(files("0002_b.sql", "0001_a.sql"))
	if err != nil {
		t.Fatal(err)
	}
	want := []postgres.Migration{
		{Version: 1, Name: "0001_a.sql", SQL: "SQL of 0001_a.sql"},
		{Version: 2, Name: "0002_b.sql", SQL: "SQL of 0002_b.sql"},
	}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestParseMigrationsRejects(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name  string
		files fs.FS
		want  string
	}{
		{"missing directory", fstest.MapFS{}, "list migrations"},
		{"gap", files("0001_a.sql", "0003_c.sql"), "migration 0003_c.sql: expected a name that starts with 0002_"},
		{"duplicate", files("0001_a.sql", "0001_b.sql"), "migration 0001_b.sql: expected a name that starts with 0002_"},
		{"name without a version", files("notes.sql"), "migration notes.sql: expected a name that starts with 0001_"},
		{"short version", files("1_notes.sql"), "migration 1_notes.sql: expected a name that starts with 0001_"},
		{"directory in place of a file", files("0001_a.sql/child"), "read migration 0001_a.sql"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := postgres.ParseMigrations(test.files)
			expectError(t, err, test.want)
		})
	}
}

func TestEmbeddedMigrationsAreValid(t *testing.T) {
	t.Parallel()
	migrations := postgres.Migrations()
	if len(migrations) == 0 || migrations[0].Name != "0001_notes.sql" {
		t.Errorf("migrations = %+v, want them to begin with 0001_notes.sql", migrations)
	}
}

func TestMustPanicsWithTheError(t *testing.T) {
	t.Parallel()
	broken := errors.New("broken build")
	defer func() {
		if got, _ := recover().(error); !errors.Is(got, broken) {
			t.Errorf("panicked with %v, want %v", got, broken)
		}
	}()
	postgres.MustString("value", broken)
}

func TestOpenRejectsAMalformedURL(t *testing.T) {
	t.Parallel()
	_, err := postgres.Open(t.Context(), "postgres://user:hunter2@db:port/%zz")
	expectError(t, err, "database URL is not valid")
	if strings.Contains(err.Error(), "hunter2") {
		t.Errorf("the error reveals the password: %v", err)
	}
}

func TestUnreachableDatabase(t *testing.T) {
	t.Parallel()
	pool := unreachable(t)
	expectError(t, postgres.Ready(t.Context(), pool), "look for schema version")
	_, err := postgres.Migrate(t.Context(), pool, postgres.Migrations())
	expectError(t, err, "migrate:")
}
