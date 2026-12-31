//go:build integration

package scheduler_test

import (
	"errors"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/postgres"
	"github.com/davecarr1024/denden/internal/scheduler"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

// The request that these helpers act on is the one named job.
func (s server) holdingOfJob() scheduler.Holding {
	s.t.Helper()
	last, err := s.Holding(s.t.Context(), "job")
	if err != nil {
		s.t.Fatal(err)
	}
	return last
}

func (s server) holdJob() {
	s.t.Helper()
	if err := s.Hold(s.t.Context(), "job", s.holdingOfJob().Number, "ann"); err != nil {
		s.t.Fatal(err)
	}
}

func (s server) goOnJob() {
	s.t.Helper()
	if err := s.GoOn(s.t.Context(), "job", s.holdingOfJob().Number, "bob"); err != nil {
		s.t.Fatal(err)
	}
}

func TestAHeldRequestStartsNothingAndKeepsNobodyWaiting(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("job", tt.Look("a"))
	running := left.claim("job", offer(look))

	left.holdJob()

	left.submitChild(running, "child", tt.Look("b"))
	left.submit("other", tt.Look("c"))
	right.claim("other", offer(look))
	right.claim("", offer(look))
	if _, err := right.tryRenew(running); err != nil {
		t.Fatal(err)
	}
	if held, err := right.Held(t.Context(), "job"); err != nil || !held {
		t.Errorf("held is %v, %v", held, err)
	}

	right.goOnJob()

	left.claim("job/child", offer(look))
}

func TestWhatRunsOfAHeldRequestKeepsItsResult(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("job", tt.Look("a"))
	running := left.claim("job", offer(look))

	left.holdJob()
	right.finish(running, note("done"))

	right.expectState("job", tt.Succeeded)
	right.expectNote("job", "done")
}

func TestAHeldTaskGetsNoNewTryUntilItGoesOn(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("job", tt.Look("a"))
	running := left.claim("job", offer(look))
	left.holdJob()
	right.finish(running, postpone(time.Millisecond))

	right.claim("", offer(look))
	right.goOnJob()

	left.claim("job", offer(look))
}

// An upgrade migrates and starts another server on the same data.
func TestAHoldOutlastsAnUpgrade(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	left.submit("job", tt.Look("a"))
	left.holdJob()

	if _, err := postgres.Migrate(t.Context(), left.pool, postgres.Migrations()); err != nil {
		t.Fatal(err)
	}

	serve(t, dbtest.Another(t, left.pool), lease).claim("", offer(look))
}

// A claim that found its task before a hold must not start it after.
func TestAHoldAndAClaimAtTheSameMomentDoNotBothWin(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("job", tt.Look("a"))
	// What Hold does, stopped before it commits.
	holding, err := left.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holding.Rollback(t.Context()) }()
	for _, statement := range []string{
		"SELECT FROM trees WHERE root = 'job' FOR UPDATE",
		"INSERT INTO request_holds (root, by_whom, at) VALUES ('job', 'ann', clock_timestamp())",
	} {
		if _, err := holding.Exec(t.Context(), statement); err != nil {
			t.Fatal(err)
		}
	}
	claimed := make(chan *taskv1.ClaimResponse, 1)
	go func() {
		got, err := right.tryClaim("ann", offer(look))
		if err != nil {
			t.Error(err)
		}
		claimed <- got
	}()
	eventually.Within(t, limit, "the claim to wait for the hold", func() error {
		var waiting int
		err := left.pool.QueryRow(t.Context(),
			"SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'").Scan(&waiting)
		if err == nil && waiting == 0 {
			err = errors.New("nothing waits")
		}
		return err
	})

	if err := holding.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}

	if got := eventually.Receive(t, limit, "the claim to end", claimed); got.GetTask() != nil {
		t.Errorf("claimed %s after the hold", got.Task.Id)
	}
}

func TestARepeatedOrLateActOnAHoldDoesNothing(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("job", tt.Look("a"))
	if never := right.holdingOfJob(); never.Number != 0 || never.Holds() {
		t.Fatalf("before any hold: %+v", never)
	}
	left.holdJob()
	first := right.holdingOfJob()
	if !first.Holds() || first.By != "ann" || first.At.IsZero() {
		t.Fatalf("after a hold: %+v", first)
	}

	// Held already, whatever the sender saw.
	if err := right.Hold(t.Context(), "job", 0, "eve"); err != nil {
		t.Fatal(err)
	}
	if again := right.holdingOfJob(); again.Number != first.Number || again.By != "ann" || !again.At.Equal(first.At) {
		t.Errorf("a second hold made %+v of %+v", again, first)
	}

	right.goOnJob()
	lifted := left.holdingOfJob()
	if lifted.Holds() || lifted.LiftedBy != "bob" || lifted.LiftedAt == nil {
		t.Errorf("after going on: %+v", lifted)
	}
	if err := left.GoOn(t.Context(), "job", first.Number, "eve"); !errors.Is(err, scheduler.ErrHoldMoved) {
		t.Errorf("going on again = %v", err)
	}
	if err := left.Hold(t.Context(), "job", 0, "eve"); !errors.Is(err, scheduler.ErrHoldMoved) {
		t.Errorf("a hold sent again = %v", err)
	}
	if held, err := left.Held(t.Context(), "job"); err != nil || held {
		t.Errorf("held is %v, %v", held, err)
	}

	left.holdJob()
	if err := right.GoOn(t.Context(), "job", first.Number, "eve"); !errors.Is(err, scheduler.ErrHoldMoved) {
		t.Errorf("going on from an earlier hold = %v", err)
	}
	if !right.holdingOfJob().Holds() {
		t.Error("an old go on lifted a later hold")
	}
}

func TestOnlyAnUnfinishedRootIsHeld(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	left.submit("job", tt.Look("a"))
	running := left.claim("job", offer(look))
	left.submitChild(running, "child", tt.Look("b"))
	left.submit("over", tt.Look("c"))
	if err := left.tryCancel("over"); err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{"none", "job/child", "over"} {
		if err := left.Hold(t.Context(), id, 0, "ann"); !errors.Is(err, scheduler.ErrNotUnfinished) {
			t.Errorf("hold %s = %v", id, err)
		}
	}
}

func TestAHeldTaskDoesNotFailForItsPrice(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("job", tt.Study("rail").Cap(100))
	left.claim("", costing(study, 300))
	rewrite(t, left.pool, "job", func(job *taskv1.Task) {
		job.UnaffordableSince = timestamppb.New(job.UnaffordableSince.AsTime().Add(-15 * time.Minute))
	})
	left.holdJob()

	right.claim("", costing(study, 300))
	right.expectState("job", tt.Ready)

	// The wait begins anew.
	right.goOnJob()
	right.claim("", costing(study, 300))
	right.expectState("job", tt.Ready)

	// When the lift cannot be read, that is reported and the task is left.
	broken := serve(t, dbtest.Breaking(t, left.pool, "SELECT max(lifted_at)"), lease)
	if _, err := broken.tryClaim("worker", costing(study, 300)); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Errorf("claim = %v, want unavailable", err)
	}
	right.expectState("job", tt.Ready)
}

func TestWhatCannotBeReadOrStoredAboutAHoldIsReported(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	left.submit("job", tt.Look("a"))
	breaking := func(text string) server { return serve(t, dbtest.Breaking(t, left.pool, text), lease) }

	for _, text := range []string{"INSERT INTO trees", "SELECT state FROM tasks", "FROM request_holds WHERE root", "INSERT INTO request_holds"} {
		if err := breaking(text).Hold(t.Context(), "job", 0, "ann"); err == nil {
			t.Errorf("held although %q failed", text)
		}
	}
	unread := breaking("FROM request_holds WHERE root")
	if _, err := unread.Holding(t.Context(), "job"); err == nil {
		t.Error("told of a hold without knowing")
	}
	if _, err := unread.tryClaim("ann", offer(look)); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Errorf("claim = %v, want unavailable", err)
	}
	if err := breaking("UPDATE request_holds").GoOn(t.Context(), "job", 1, "ann"); err == nil || errors.Is(err, scheduler.ErrHoldMoved) {
		t.Errorf("go on = %v, want a failure to store", err)
	}
	if held, err := left.Held(t.Context(), "job"); err != nil || held {
		t.Errorf("held is %v, %v after only failures", held, err)
	}
}
