//go:build integration

package dbtest_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
)

// marked returns a pool on a database with a table of marks.
func marked(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := dbtest.Empty(t)
	if _, err := pool.Exec(t.Context(), "CREATE TABLE marks (n integer)"); err != nil {
		t.Fatal(err)
	}
	return pool
}

// mark adds a mark in a transaction of its own.
func mark(ctx context.Context, pool *pgxpool.Pool) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "INSERT INTO marks VALUES (1)")
		return err
	})
}

func expectMarks(t *testing.T, pool *pgxpool.Pool, want int) {
	t.Helper()
	var got int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM marks").Scan(&got); err != nil || got != want {
		t.Errorf("there are %d marks, %v; want %d", got, err, want)
	}
}

func TestAnotherPoolSharesTheDatabase(t *testing.T) {
	t.Parallel()
	pool := marked(t)
	if err := mark(t.Context(), dbtest.Another(t, pool)); err != nil {
		t.Fatal(err)
	}
	expectMarks(t, pool, 1)
}

func TestBreakingFailsOnlyMatchingStatements(t *testing.T) {
	t.Parallel()
	pool := marked(t)
	for _, text := range []string{"begin", "INTO marks", "commit"} {
		broken := dbtest.Breaking(t, pool, text)
		for range 2 {
			if err := mark(t.Context(), broken); err == nil {
				t.Errorf("a transaction with a broken %q succeeded", text)
			}
		}
		expectMarks(t, broken, 0)
	}
}

func TestPausingHoldsATransactionOpen(t *testing.T) {
	t.Parallel()
	pool := marked(t)
	pausing, pause := dbtest.Pausing(t, pool, "INTO marks")
	finished := make(chan error, 1)
	go func() { finished <- mark(t.Context(), pausing) }()

	pause.Wait()

	expectMarks(t, pool, 0)
	// Only the first match pauses.
	if err := mark(t.Context(), pausing); err != nil {
		t.Fatal(err)
	}
	expectMarks(t, pool, 1)
	pause.End()
	pause.End()
	if err := eventually.Receive(t, 10*time.Second, "the paused transaction", finished); err != nil {
		t.Fatal(err)
	}
	expectMarks(t, pool, 2)
}

func TestAPauseEndsWithItsTest(t *testing.T) {
	t.Parallel()
	pool := marked(t)
	finished := make(chan error, 1)
	t.Run("leaves a pause", func(t *testing.T) {
		pausing, pause := dbtest.Pausing(t, pool, "INTO marks")
		go func() { finished <- mark(context.Background(), pausing) }()
		pause.Wait()
	})
	if err := eventually.Receive(t, 10*time.Second, "the paused transaction", finished); err != nil {
		t.Fatal(err)
	}
}
