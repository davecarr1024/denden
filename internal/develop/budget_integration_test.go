//go:build integration

package develop_test

import (
	"math"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/judge"
	"github.com/davecarr1024/denden/internal/scheduler"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
)

// tooDear is more than the whole cap of the request that ask submits.
const tooDear = 2_000_000

// durable returns an office whose scheduler is the real one, which gives up
// tasks, and the database that holds them.
func durable(t *testing.T) (*worktest.Office, *pgxpool.Pool) {
	t.Helper()
	o, pool := worktest.Simulated(t, time.Minute), dbtest.New(t)
	o.Tasks.TaskServiceClient = scheduler.NewService(pool, o.Logs.Logger(), scheduler.Options{
		Lease: time.Minute, MonthlyBudget: math.MaxInt64, Paid: []string{develop.FixChange.Name, judge.JudgeChange.Name},
		Human: func(contract string) bool { return contract == decision.Approve.Name },
	})
	return o, pool
}

// waitOut waits for a task to wait for a cheaper worker, and then makes it look
// as if it had done so long enough to be given up.
func waitOut(t *testing.T, o *worktest.Office, pool *pgxpool.Pool, id string) {
	t.Helper()
	o.Until(id, "waiting for a cheaper worker", func(found *taskv1.Task) bool {
		return found.UnaffordableMicrodollars == tooDear && found.NotBefore != nil
	})
	var record []byte
	if err := pool.QueryRow(t.Context(), "SELECT record FROM tasks WHERE id = $1", id).Scan(&record); err != nil {
		t.Fatal(err)
	}
	stored := &taskv1.Task{}
	if err := proto.Unmarshal(record, stored); err != nil {
		t.Fatal(err)
	}
	stored.NotBefore = timestamppb.New(stored.NotBefore.AsTime().Add(-16 * time.Minute))
	record, err := proto.Marshal(stored)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), "UPDATE tasks SET record = $2 WHERE id = $1", id, record); err != nil {
		t.Fatal(err)
	}
}

func TestAHeadThatPassedIsOpenedWhenItsRepairCannotBePaid(t *testing.T) {
	t.Parallel()
	o, pool := durable(t)
	s := &team{good: "d1", review: func(string) ([]*reviewv1.Finding, error) {
		return []*reviewv1.Finding{finding(reviewv1.Rank_RANK_BLOCKING, "wrong")}, nil
	}}
	implementations := s.implementations()
	// The fixer of the team follows its writer, after what the package implements.
	fixer := len(develop.Implementations()) + 1
	implementations[fixer] = implementations[fixer].Costing(tooDear)
	o.Worker("w", implementations...).Start()
	h := ask(t, o, &changev1.DevelopChangeRequest{Request: request()})

	waitOut(t, o, pool, "change/next/round/fix")

	got, err := worktest.Await(o, h)
	if err != nil {
		t.Fatal(err)
	}
	if got.GetPullRequest().GetHead().GetRepository().GetCommit() != full("d1") || got.RepairFailed == "" || s.fixes.Load() != 0 {
		t.Errorf("it ended with %v after %d fixes, want a pull request for the head that passed", got, s.fixes.Load())
	}
	if reason := o.Task("change/next/round/fix").Outcome.GetFailure().GetReason(); reason != taskv1.Reason_REASON_BUDGET_EXHAUSTED {
		t.Errorf("the repair failed as %s", reason)
	}
}

func TestAChangeGoesOnWithoutAJudgeThatCannotBePaid(t *testing.T) {
	t.Parallel()
	o, pool := durable(t)
	s := &team{good: "d1", writers: []string{"change/write"}}
	o.Worker("w", s.implementations()...).Start()
	o.Worker("other", opinionated("other/judge", nil).Costing(tooDear)).Start()
	h := ask(t, o, &changev1.DevelopChangeRequest{Request: request(), MaxRounds: 1})

	waitOut(t, o, pool, "change/next/judge")

	if _, err := worktest.Await(o, h); err != nil {
		t.Fatal(err)
	}
	opened := &changev1.OpenChangeRequest{}
	if err := o.Task("change/next/open").Input.UnmarshalTo(opened); err != nil {
		t.Fatal(err)
	}
	if judged := o.Task("change/next/judge"); opened.Judgment != "" || judged.State != tt.Failed || s.opens.Load() != 1 {
		t.Errorf("the judge is %v, the pull request names %q, and %d were opened", judged, opened.Judgment, s.opens.Load())
	}
}
