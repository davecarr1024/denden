//go:build integration

package postgres_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/davecarr1024/denden/internal/postgres"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
)

const limit = 10 * time.Second

// Applying any of these twice, or out of order, fails or shows in the steps.
var (
	first  = postgres.Migration{Version: 1, Name: "0001_first", SQL: "CREATE TABLE steps (id serial, name text); INSERT INTO steps (name) VALUES ('first')"}
	second = postgres.Migration{Version: 2, Name: "0002_second", SQL: "INSERT INTO steps (name) VALUES ('second')"}
	broken = postgres.Migration{Version: 2, Name: "0002_broken", SQL: "INSERT INTO nowhere VALUES (1)"}
)

func migrate(t *testing.T, pool *pgxpool.Pool, migrations ...postgres.Migration) []postgres.Migration {
	t.Helper()
	applied, err := postgres.Migrate(t.Context(), pool, migrations)
	if err != nil {
		t.Fatal(err)
	}
	return applied
}

func execute(t *testing.T, pool *pgxpool.Pool, sql string) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), sql); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func expectVersion(t *testing.T, pool *pgxpool.Pool, want int) {
	t.Helper()
	if got, err := postgres.SchemaVersion(t.Context(), pool); err != nil || got != want {
		t.Errorf("schema version = %d, %v; want %d", got, err, want)
	}
}

func expectSteps(t *testing.T, pool *pgxpool.Pool, want ...string) {
	t.Helper()
	var got []string
	err := pool.QueryRow(t.Context(), "SELECT array_agg(name ORDER BY id) FROM steps").Scan(&got)
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("steps = %v, %v; want %v", got, err, want)
	}
}

func expectNoSteps(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	var absent bool
	err := pool.QueryRow(t.Context(), "SELECT to_regclass('steps') IS NULL").Scan(&absent)
	if err != nil || !absent {
		t.Errorf("steps table is absent = %t, %v; want it rolled back", absent, err)
	}
}

func TestMigrateAppliesEverythingInOrderOnce(t *testing.T) {
	t.Parallel()
	pool := dbtest.Empty(t)

	if applied := migrate(t, pool, first, second); !slices.Equal(applied, []postgres.Migration{first, second}) {
		t.Errorf("first run applied %v, want both", applied)
	}
	if applied := migrate(t, pool, first, second); len(applied) != 0 {
		t.Errorf("second run applied %v, want nothing", applied)
	}
	expectSteps(t, pool, "first", "second")
	expectVersion(t, pool, 2)
}

func TestMigrateAppliesOnlyWhatIsNew(t *testing.T) {
	t.Parallel()
	pool := dbtest.Empty(t)
	migrate(t, pool, first)

	applied := migrate(t, pool, first, second)

	if !slices.Equal(applied, []postgres.Migration{second}) {
		t.Errorf("applied %v, want only the second", applied)
	}
	expectSteps(t, pool, "first", "second")
}

func TestOlderProgramLeavesANewerSchemaAlone(t *testing.T) {
	t.Parallel()
	pool := dbtest.Empty(t)
	migrate(t, pool, first, second)
	execute(t, pool, "CREATE RULE frozen AS ON DELETE TO schema_version DO INSTEAD SELECT 1/0")

	if applied := migrate(t, pool, first); len(applied) != 0 {
		t.Errorf("applied %v, want nothing", applied)
	}
	expectVersion(t, pool, 2)
}

func TestFailedMigrationRollsBackAllOfThem(t *testing.T) {
	t.Parallel()
	pool := dbtest.Empty(t)

	applied, err := postgres.Migrate(t.Context(), pool, []postgres.Migration{first, broken})

	expectError(t, err, "apply migration 0002_broken")
	if applied != nil {
		t.Errorf("reported %v as applied, want nothing", applied)
	}
	expectNoSteps(t, pool)
	expectVersion(t, pool, 0)
}

func TestMigrationIsUndoneWhenItsVersionCannotBeRecorded(t *testing.T) {
	t.Parallel()
	pool := dbtest.Empty(t)
	execute(t, pool, "CREATE TABLE schema_version (version integer CHECK (version < 1))")
	execute(t, pool, "INSERT INTO schema_version VALUES (0)")

	_, err := postgres.Migrate(t.Context(), pool, []postgres.Migration{first})

	expectError(t, err, "record schema version")
	expectNoSteps(t, pool)
}

func TestLostVersionStopsMigrationAndReadiness(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	execute(t, pool, "DELETE FROM schema_version")

	_, err := postgres.Migrate(t.Context(), pool, postgres.Migrations())

	expectError(t, err, "read schema version")
	expectError(t, postgres.Ready(t.Context(), pool), "read schema version")
}

func TestConcurrentMigratorsApplyEachMigrationOnce(t *testing.T) {
	t.Parallel()
	const migrators = 10
	pool := dbtest.Empty(t)
	// The strictest setup: unless a transaction asks for another isolation
	// level, it cannot see what was committed while it waited.
	execute(t, pool, `DO $$ BEGIN EXECUTE format(
		'ALTER DATABASE %I SET default_transaction_isolation = "repeatable read"', current_database()); END $$`)
	type result struct {
		applied []postgres.Migration
		err     error
	}
	results := make(chan result, migrators)
	begin := make(chan struct{})
	for range migrators {
		// Separate pools, because each stands for a separate process.
		own, err := postgres.Open(t.Context(), dbtest.URL(pool))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(own.Close)
		go func() {
			<-begin
			applied, err := postgres.Migrate(t.Context(), own, []postgres.Migration{first, second})
			results <- result{applied, err}
		}()
	}
	close(begin)

	var applied []postgres.Migration
	for range migrators {
		r := eventually.Receive(t, limit, "every migrator to finish", results)
		if r.err != nil {
			t.Errorf("migrator failed: %v", r.err)
		}
		applied = append(applied, r.applied...)
	}

	if !slices.Equal(applied, []postgres.Migration{first, second}) {
		t.Errorf("all migrators together applied %v, want each migration once", applied)
	}
	expectSteps(t, pool, "first", "second")
}

func TestMigrateWaitsForAnotherMigratorUntilCancelled(t *testing.T) {
	t.Parallel()
	pool := dbtest.Empty(t)
	other := dbtest.Begin(t, pool)
	if _, err := other.Exec(t.Context(), "SELECT pg_advisory_xact_lock($1)", postgres.MigrationLock); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, err := postgres.Migrate(ctx, pool, []postgres.Migration{first})
		result <- err
	}()
	eventually.Within(t, limit, "the migrator to wait its turn", func() error {
		var waiting bool
		err := pool.QueryRow(t.Context(), `
			SELECT count(*) > 0 FROM pg_locks JOIN pg_database ON pg_database.oid = database
			WHERE locktype = 'advisory' AND NOT granted AND datname = current_database()`).Scan(&waiting)
		if err == nil && !waiting {
			err = errors.New("nobody is waiting")
		}
		return err
	})
	cancel()

	err := eventually.Receive(t, limit, "the cancelled migrator to give up", result)
	expectError(t, err, "wait for other migrations")
	if !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want it to report the cancellation", err)
	}
	expectNoSteps(t, pool)
}

func TestReadiness(t *testing.T) {
	t.Parallel()
	t.Run("unmigrated", func(t *testing.T) {
		t.Parallel()
		expectError(t, postgres.Ready(t.Context(), dbtest.Empty(t)), "run denden migrate")
	})
	t.Run("current", func(t *testing.T) {
		t.Parallel()
		if err := postgres.Ready(t.Context(), dbtest.New(t)); err != nil {
			t.Errorf("Ready = %v, want ready", err)
		}
	})
	t.Run("newer", func(t *testing.T) {
		t.Parallel()
		pool := dbtest.New(t)
		execute(t, pool, "UPDATE schema_version SET version = version + 1")
		if err := postgres.Ready(t.Context(), pool); err != nil {
			t.Errorf("Ready = %v, want an older program to keep serving", err)
		}
	})
}

func TestOpenQuestionsLeaveEarlierTasksAlone(t *testing.T) {
	t.Parallel()
	pool := dbtest.Empty(t)
	all := postgres.Migrations()
	migrate(t, pool, all[:8]...)
	execute(t, pool, `INSERT INTO trees(root) VALUES ('job');
		INSERT INTO tasks (id, root, state, contract, contract_version, human, stalled, record)
		VALUES ('job/a', 'job', 2, 'ask', 1, true, false, 'a'),
		       ('job/b', 'job', 2, 'ask', 1, true, false, 'b')`)

	migrate(t, pool, all...)
	// Older servers can still add questions. Only a human question that
	// waits for an answer reserves its key, and only within its contract.
	execute(t, pool, `INSERT INTO tasks (id, root, state, contract, contract_version, human, stalled, record)
		VALUES ('job/c', 'job', 2, 'ask', 1, true, false, 'c');
		INSERT INTO tasks (id, root, state, contract, contract_version, human, stalled, record, open_key)
		VALUES ('job/d', 'job', 2, 'ask', 2, true, false, 'd', 'one'),
		       ('job/e', 'job', 2, 'other', 2, true, false, 'e', 'one'),
		       ('job/f', 'job', 2, 'ask', 2, false, false, 'f', 'one')`)
	var unkeyed int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM tasks WHERE open_key IS NULL").Scan(&unkeyed); err != nil || unkeyed != 3 {
		t.Errorf("tasks without keys = %d, %v, want 3", unkeyed, err)
	}
}
