//go:build integration

package scheduler_test

import (
	"errors"
	"testing"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/postgres"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

func (s server) stop(stopped bool) {
	s.t.Helper()
	if err := s.SetStopped(s.t.Context(), stopped); err != nil {
		s.t.Fatal(err)
	}
}

func TestWhileStoppedWhatRunsEndsAndNothingStarts(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("running", tt.Look("a"))
	left.submit("waiting", tt.Look("b"))
	running := left.claim("running", offer(look))

	left.stop(true)

	right.claim("", offer(look))
	left.submit("later", tt.Look("c"))
	right.claim("", offer(look))
	right.finish(running, note("done"))
	if err := right.tryCancel("later"); err != nil {
		t.Fatal(err)
	}
	if stopped, err := right.Stopped(t.Context()); err != nil || !stopped {
		t.Errorf("stopped is %v, %v", stopped, err)
	}

	right.stop(false)

	left.claim("waiting", offer(look))
}

// An upgrade migrates and starts another server on the same data.
func TestAStopOutlastsAnUpgrade(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	left.submit("waiting", tt.Look("a"))
	left.stop(true)

	if _, err := postgres.Migrate(t.Context(), left.pool, postgres.Migrations()); err != nil {
		t.Fatal(err)
	}

	serve(t, dbtest.Another(t, left.pool), lease).claim("", offer(look))
}

// A claim that found its task before a stop must not start it after.
func TestAStopAndAClaimAtTheSameMomentDoNotBothWin(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("waiting", tt.Look("a"))
	stopping, err := left.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stopping.Rollback(t.Context()) }()
	if _, err := stopping.Exec(t.Context(), "UPDATE stop SET stopped = true"); err != nil {
		t.Fatal(err)
	}
	claimed := make(chan *taskv1.ClaimResponse, 1)
	go func() {
		got, err := right.tryClaim("ann", offer(look))
		if err != nil {
			t.Error(err)
		}
		claimed <- got
	}()
	eventually.Within(t, limit, "the claim to wait for the stop", func() error {
		var waiting int
		err := left.pool.QueryRow(t.Context(),
			"SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'").Scan(&waiting)
		if err == nil && waiting == 0 {
			err = errors.New("nothing waits")
		}
		return err
	})

	if err := stopping.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}

	if got := eventually.Receive(t, limit, "the claim to end", claimed); got.GetTask() != nil {
		t.Errorf("claimed %s after the stop", got.Task.Id)
	}
}

func TestStopFailsWithoutItsRecord(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	left.submit("waiting", tt.Look("a"))
	if _, err := left.pool.Exec(t.Context(), "DELETE FROM stop"); err != nil {
		t.Fatal(err)
	}

	if _, err := left.tryClaim("ann", offer(look)); err == nil {
		t.Error("handed out work without knowing whether it may")
	}
	if _, err := left.Stopped(t.Context()); err == nil {
		t.Error("said whether work is stopped without knowing")
	}
	if err := left.SetStopped(t.Context(), true); err == nil {
		t.Error("claimed to stop without its record")
	}
	if _, err := left.pool.Exec(t.Context(), "DROP TABLE stop"); err != nil {
		t.Fatal(err)
	}
	if err := left.SetStopped(t.Context(), true); err == nil {
		t.Error("claimed to stop without storing it")
	}
}
