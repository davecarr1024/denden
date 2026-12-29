package show_test

import (
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/show"
	"github.com/davecarr1024/denden/internal/task"
)

func TestStateDistinguishesTheTwoPlanWaits(t *testing.T) {
	t.Parallel()
	at := func(minutes int) *timestamppb.Timestamp {
		return timestamppb.New(time.Date(2026, 12, 27, 12, minutes, 0, 0, time.UTC))
	}
	job := &taskv1.Task{State: taskv1.State_STATE_READY, NotBefore: at(30), Attempts: []*taskv1.Attempt{
		{Quota: "two", EndedAt: at(0), PlanRetryAt: at(30)},
		{Quota: "one", EndedAt: at(0), PlanRetryAt: at(5)},
	}}
	if got := show.State(job); got != "one retry from 2026-12-27T12:05:00Z · two retry from 2026-12-27T12:30:00Z" {
		t.Errorf("state = %q", got)
	}
	job.Attempts[1].PlanRetryAt = timestamppb.New(task.IncompatibleUntil())
	if got := show.State(job); got != "one unsupported for this task · two retry from 2026-12-27T12:30:00Z" {
		t.Errorf("state = %q", got)
	}
	job.NotBefore = at(90)
	job.Attempts = append(job.Attempts, &taskv1.Attempt{Quota: "one", EndedAt: at(60), PlanRetryAt: at(90)})
	job.UnaffordableMicrodollars = 1
	if got := show.State(job); got != "one retry from 2026-12-27T13:30:00Z · waiting for budget" {
		t.Errorf("state after another attempt = %q", got)
	}
}
