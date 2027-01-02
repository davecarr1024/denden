//go:build integration

package scheduler_test

import (
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/scheduler"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

// refusedAfterAHandBack returns a server whose task one plan handed back, with
// 300 of its cap left, which the other plan has just been refused 400 of.
func refusedAfterAHandBack(t *testing.T) server {
	s := serve(t, dbtest.New(t), lease)
	s.Service = scheduler.NewService(s.pool, s.logs.Logger(), scheduler.Options{
		Lease: lease, MonthlyBudget: 1_000_000, Paid: []string{study}, Human: func(string) bool { return false },
		Routes: map[string][]string{study: {"claude-plan", "codex-plan"}},
	})
	s.submit("job", tt.Study("rail").Cap(1000))
	dear := writer("codex-plan")
	dear.MaxMicrodollars = 700
	first := s.registered("job", dear)
	back := postpone(time.Hour)
	back.GetPostpone().Incompatible = true
	s.finish(first, back)
	if err := s.tryReportUsage(first, 700); err != nil {
		t.Fatal(err)
	}
	s.registered("", writer("claude-plan"))
	return s
}

// quarterHourAgo moves what happened to a task 15 minutes into the past.
func quarterHourAgo(job *taskv1.Task) {
	for _, at := range []*timestamppb.Timestamp{job.UnaffordableSince, job.Attempts[0].StartedAt, job.Attempts[0].EndedAt} {
		at.Seconds -= int64((15 * time.Minute).Seconds())
	}
}

func TestAPauseThatAnOlderServerKeptIsLiftedBeforeTheWaitBegins(t *testing.T) {
	t.Parallel()
	s := refusedAfterAHandBack(t)
	// An older server refuses the price and keeps the hour, which hides the task
	// from a worker without a plan.
	rewrite(t, s.pool, "job", func(job *taskv1.Task) {
		quarterHourAgo(job)
		job.NotBefore = timestamppb.New(time.Now().Add(45 * time.Minute))
	})
	if _, err := s.pool.Exec(t.Context(),
		`UPDATE tasks SET plan_wait = '{"codex-plan": "9999-12-31T00:00:00Z"}' WHERE id = 'job'`); err != nil {
		t.Fatal(err)
	}
	s.registered("", writer("claude-plan"))
	s.expectState("job", tt.Ready)
	s.claim("job", costing(study, 300))
}

func TestAWorkerWithoutAPlanCanStillTakeAHandedBackTask(t *testing.T) {
	t.Parallel()
	s := refusedAfterAHandBack(t)
	s.claim("job", costing(study, 300))
}

func TestAHandedBackTaskIsGivenUpWithoutWaitingOutItsPause(t *testing.T) {
	t.Parallel()
	s := refusedAfterAHandBack(t)
	s.expectState("job", tt.Ready)
	// As if the attempt and the refusal were 15 minutes ago, which is well within
	// the hour of the hand-back.
	rewrite(t, s.pool, "job", quarterHourAgo)
	s.registered("", writer("claude-plan"))
	s.expectState("job", tt.Failed)
	if got := s.get("job").Outcome.GetFailure().GetReason(); got != taskv1.Reason_REASON_BUDGET_EXHAUSTED {
		t.Errorf("it failed as %s", got)
	}
}
