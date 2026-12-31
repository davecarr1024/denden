//go:build integration

package scheduler_test

import (
	"fmt"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/scheduler"
	"github.com/davecarr1024/denden/internal/show"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

// within returns two servers on one empty database that allow this much each month.
func within(t *testing.T, budget int64) (left, right server) {
	t.Helper()
	pool := dbtest.New(t)
	left = serve(t, pool, lease).allowing(budget)
	return left, serve(t, dbtest.Another(t, pool), lease).allowing(budget)
}

// allowing returns a server on the same database with another monthly budget.
func (s server) allowing(budget int64) server {
	s.Service = scheduler.NewService(s.pool, s.logs.Logger(), scheduler.Options{
		Lease: lease, Human: func(string) bool { return false }, MonthlyBudget: budget,
	})
	return s
}

func (s server) expectWaiting(id string, want string) {
	s.t.Helper()
	got := s.get(id)
	if got.State != tt.Ready || show.State(got) != want {
		s.t.Errorf("%s is %s and %q, want ready and %q", id, got.State, show.State(got), want)
	}
}

const held = "held by the monthly budget"

func TestTheMonthlyBudgetHoldsWhileClaimsOnManyTreesRace(t *testing.T) {
	t.Parallel()
	left, right := within(t, 35)
	for i := range racers {
		left.submit(fmt.Sprintf("job-%d", i), tt.Study("rail").Cap(100))
	}

	claims := race(left, right, func(s server, _ int) (*taskv1.Lease, error) {
		response, err := s.tryClaim("ann", costing(study, 10))
		return response.GetLease(), err
	})

	started := 0
	for _, claimed := range claims {
		if claimed != nil {
			started++
		}
	}
	if started != 3 {
		t.Fatalf("%d attempts at 10 each started under a month of 35, want 3", started)
	}
}

func TestEndedAttemptsStillCountAgainstTheMonth(t *testing.T) {
	t.Parallel()
	left, right := within(t, 25)
	left.submit("first", tt.Study("rail").Cap(100))
	left.submit("second", tt.Study("sea").Cap(100))
	first := left.claim("first", costing(study, 20))
	right.finish(first, note("done"))

	right.claim("", costing(study, 10))
	left.expectWaiting("second", held)

	if err := left.tryReportUsage(first, 15); err != nil {
		t.Fatal(err)
	}
	left.expectWaiting("second", "ready")
	right.claim("second", costing(study, 10))
}

func TestATaskIsNotShownAsHeldOnceTheBudgetAllowsIt(t *testing.T) {
	t.Parallel()
	left, _ := within(t, 0)
	left.submit("job", tt.Study("rail").Cap(100))
	left.claim("", costing(study, 10))
	left.expectWaiting("job", held)

	left.allowing(10).expectWaiting("job", "ready")
	left.allowing(9).expectWaiting("job", held)
}

func TestAQuotaAttemptNeedsNoMonthlyBudget(t *testing.T) {
	t.Parallel()
	left, _ := within(t, 0)
	left.submit("job", tt.Study("rail").Cap(100))
	plan := costing(study, 10)
	plan.Quota = "claude-plan"

	left.claim("job", plan)

	if quota := left.get("job").Attempts[0].Quota; quota != "claude-plan" {
		t.Errorf("the attempt draws on %q", quota)
	}
}

func TestASpendingCheckThatFailsStartsNothing(t *testing.T) {
	t.Parallel()
	left, _ := within(t, 100)
	left.submit("job", tt.Study("rail").Cap(100))
	for _, broken := range []string{"pg_advisory_xact_lock", "changed_at"} {
		failing := serve(t, dbtest.Breaking(t, left.pool, broken), lease)

		if _, err := failing.tryClaim("ann", costing(study, 10)); err == nil {
			t.Errorf("claimed although %s failed", broken)
		}
	}
	if attempts := left.get("job").Attempts; len(attempts) != 0 {
		t.Errorf("%d attempts started", len(attempts))
	}
}

func TestOneRequestForWorkAddsUpTheMonthOnceForHeldTasks(t *testing.T) {
	t.Parallel()
	left, _ := within(t, 5)
	ids := []string{"a", "b", "c"}
	for _, id := range ids {
		left.submit(id, tt.Study("rail").Cap(100))
	}
	pool, sums := dbtest.Counting(t, left.pool, "changed_at >=")

	serve(t, pool, lease).allowing(5).claim("", costing(study, 10))

	if got := sums(); got != 1 {
		t.Errorf("the month was added up %d times, want once", got)
	}
	for _, id := range ids {
		left.expectWaiting(id, held)
	}
}

func TestATaskEndsOnceItsHoldByTheMonthIsOver(t *testing.T) {
	t.Parallel()
	left, _ := within(t, 100)
	// As allowing does, and with study as a contract that always costs.
	left.Service = scheduler.NewService(left.pool, left.logs.Logger(), scheduler.Options{
		Lease: lease, Human: func(string) bool { return false }, MonthlyBudget: 100, Paid: []string{study},
	})
	left.submit("other", tt.Study("sea").Cap(100))
	other := left.claim("other", costing(study, 20))
	left.submit("job", tt.Study("rail").Cap(100))
	first := left.claim("job", costing(study, 60))
	if err := left.tryReportUsage(first, 60); err != nil {
		t.Fatal(err)
	}
	left.finish(first, postpone(time.Nanosecond))
	left.claim("", costing(study, 30)) // The cap has 40 left, and the month 20.
	left.expectWaiting("job", held)
	left.claim("", costing(study, 50))
	// As if the attempt, the refusal and the pause were 15 minutes ago. An
	// attempt that started after a refusal would have the task forget its time.
	rewrite(t, left.pool, "job", func(job *taskv1.Task) {
		job.NotBefore = nil
		job.UnaffordableSince = timestamppb.New(job.UnaffordableSince.AsTime().Add(-15 * time.Minute))
		job.Attempts[0].StartedAt = timestamppb.New(job.Attempts[0].StartedAt.AsTime().Add(-15 * time.Minute))
	})
	left.claim("", costing(study, 50))
	left.expectState("job", tt.Ready) // The month still holds it.

	if err := left.tryReportUsage(other, 0); err != nil {
		t.Fatal(err)
	}
	left.finish(other, note("done"))

	// While the month cannot be read, the task waits.
	broken := left
	broken.Service = scheduler.NewService(dbtest.Breaking(t, left.pool, "changed_at >="), left.logs.Logger(), scheduler.Options{
		Lease: lease, Human: func(string) bool { return false }, MonthlyBudget: 100, Paid: []string{study},
	})
	if _, err := broken.tryClaim("ann", costing(study, 50)); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("claim = %v, want unavailable", err)
	}
	left.expectState("job", tt.Ready)

	// The hold is over, so the worker that the month refused has its time again.
	left.claim("", costing(study, 50))
	left.expectState("job", tt.Ready)
	rewrite(t, left.pool, "job", func(job *taskv1.Task) {
		job.UnaffordableSince = timestamppb.New(job.UnaffordableSince.AsTime().Add(-15 * time.Minute))
	})

	left.claim("", costing(study, 50))
	left.expectState("job", tt.Failed)
}

// A server from before the column changes rows without naming it.
func TestEveryChangeToATaskIsDated(t *testing.T) {
	t.Parallel()
	left, _ := within(t, 100)
	left.submit("job", tt.Study("rail"))

	var later bool
	_, err := left.pool.Exec(t.Context(), "UPDATE tasks SET changed_at = 'epoch'")
	if err == nil {
		err = left.pool.QueryRow(t.Context(), "SELECT changed_at > 'epoch' FROM tasks").Scan(&later)
	}

	if err != nil || !later {
		t.Errorf("the change was dated %t, %v", later, err)
	}
}
