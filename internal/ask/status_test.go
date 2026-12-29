package ask

import (
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/task"
)

func TestStatusShowsOnlyCountsAtTheTimeOfTheRead(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	at, later := timestamppb.New(now), timestamppb.New(now.Add(time.Second))
	const ready, running = taskv1.State_STATE_READY, taskv1.State_STATE_RUNNING
	list := &taskv1.ListResponse{ReadAt: at, Tasks: []*taskv1.Task{
		{State: ready, Id: "private-task", Contract: "private-contract"},
		{State: ready, NotBefore: at, WaitingFor: "the Claude usage limit to reset"},
		{State: running, Attempts: []*taskv1.Attempt{{Deadline: at}, {Deadline: later, Worker: "private-worker"}}},
		{State: running, Attempts: []*taskv1.Attempt{{Deadline: at}}},
		{State: taskv1.State_STATE_BLOCKED},
		{State: taskv1.State_STATE_HANDED_OFF, HandedOffTo: "private-child"},
		{State: ready, Human: true},
		{State: ready, MonthlyHeldMicrodollars: 123},
		{State: ready, UnaffordableMicrodollars: 7},
		{State: taskv1.State_STATE_BLOCKED, Stalled: true},
		{State: ready, NotBefore: timestamppb.New(now.Add(time.Hour)), WaitingFor: "the Claude usage limit to reset"},
		{State: ready, NotBefore: timestamppb.New(now.Add(time.Millisecond)), WaitingFor: "the ChatGPT plan to refresh, because Denden stops at 80%"},
		{State: ready, NotBefore: later, WaitingFor: "the Codex usage limit to reset"},
		{State: ready, NotBefore: later, WaitingFor: "private delay"},
		{State: taskv1.State(999)},
	}}
	const want = `Unfinished tasks: 15
Read at 2026-01-02T03:04:05Z
Claude quota: 1
Codex quota: 2
blocked: 1
budget: 2
contract unavailable: 1
handed off: 1
lease expired: 1
other: 1
postponed: 1
ready: 2
running: 1
waiting for person: 1
Earliest plan retry shown: 2026-01-02T03:04:05.001Z`
	if got := strings.TrimSpace(statusText(list)); got != want {
		t.Errorf("status = %q, want %q", got, want)
	}
}

func TestStatusDoesNotCountTheTaskThatShowsThereAreMore(t *testing.T) {
	t.Parallel()
	list := &taskv1.ListResponse{ReadAt: timestamppb.New(time.Unix(0, 0))}
	for range 200 {
		list.Tasks = append(list.Tasks, &taskv1.Task{State: taskv1.State_STATE_READY})
	}
	const full = "Unfinished tasks: 200\nRead at 1970-01-01T00:00:00Z\nready: 200"
	if got := strings.TrimSpace(statusText(list)); got != full {
		t.Errorf("status = %q, want %q", got, full)
	}
	list.Tasks = append(list.Tasks, &taskv1.Task{State: taskv1.State_STATE_BLOCKED})
	const partial = "Unfinished tasks: 200 (partial)\nRead at 1970-01-01T00:00:00Z\nready: 200"
	if got := strings.TrimSpace(statusText(list)); got != partial {
		t.Errorf("status = %q, want %q", got, partial)
	}
}

func TestStatusCountsTheEarlierPlanRetry(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	later := timestamppb.New(now.Add(time.Hour))
	earlier := timestamppb.New(now.Add(time.Minute))
	item := &taskv1.Task{State: taskv1.State_STATE_READY, NotBefore: later, WaitingFor: "private explanation",
		Attempts: []*taskv1.Attempt{
			{Quota: "private plan", EndedAt: timestamppb.New(now), PlanRetryAt: later},
			{Quota: "another plan", EndedAt: timestamppb.New(now), PlanRetryAt: earlier, Explanation: "private reason"},
		}}
	if label, retry := statusLabel(item, now); label != "plan wait" || !retry.Equal(earlier.AsTime()) {
		t.Fatalf("before retry: %q, %s", label, retry)
	}
	if label, retry := statusLabel(item, earlier.AsTime()); label != "ready" || !retry.IsZero() {
		t.Fatalf("at retry: %q, %s", label, retry)
	}
	item.Attempts = item.Attempts[:1]
	item.Attempts[0].PlanRetryAt = timestamppb.New(task.IncompatibleUntil())
	if label, retry := statusLabel(item, now); label != "needs another plan" || !retry.IsZero() {
		t.Fatalf("unsupported: %q, %s", label, retry)
	}
}
