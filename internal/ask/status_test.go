package ask

import (
	"fmt"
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
	// Children of a request that was not read, so that only counts are answered.
	for _, item := range list.Tasks {
		item.Id = "private-root/" + item.Id
	}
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
		list.Tasks = append(list.Tasks, &taskv1.Task{Id: "root/child", State: taskv1.State_STATE_READY})
	}
	const full = "Unfinished tasks: 200\nRead at 1970-01-01T00:00:00Z\nready: 200"
	if got := strings.TrimSpace(statusText(list)); got != full {
		t.Errorf("status = %q, want %q", got, full)
	}
	extra := &taskv1.Task{Id: "root/extra", State: taskv1.State_STATE_BLOCKED}
	list.Tasks = append(list.Tasks, extra)
	const partial = "Unfinished tasks: 200 (partial)\nRead at 1970-01-01T00:00:00Z\nready: 200"
	if got := strings.TrimSpace(statusText(list)); got != partial {
		t.Errorf("status = %q, want %q", got, partial)
	}
	extra.Id = "ask-201"
	const omitted = partial + "\nRequests not shown: at least 1"
	if got := strings.TrimSpace(statusText(list)); got != omitted {
		t.Errorf("status = %q, want %q", got, omitted)
	}
}

func TestStatusListsRequestsNewestFirstByWhatTheyWaitFor(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	ago := func(d time.Duration) *timestamppb.Timestamp { return timestamppb.New(now.Add(-d)) }
	const ready, running = taskv1.State_STATE_READY, taskv1.State_STATE_RUNNING
	const blocked, handedOff = taskv1.State_STATE_BLOCKED, taskv1.State_STATE_HANDED_OFF
	live := []*taskv1.Attempt{{Deadline: timestamppb.New(now.Add(time.Minute))}}
	wish := "wish-abcdefghijklmnopqrstuvwx27"
	list := &taskv1.ListResponse{ReadAt: timestamppb.New(now), Tasks: []*taskv1.Task{
		{Id: "ask-1", State: handedOff, SubmittedAt: ago(3 * time.Hour)},
		{Id: "ask-1/blocked", State: blocked},
		{Id: "ask-1/person", State: ready, Human: true},
		{Id: "ask-1/later", State: ready, NotBefore: timestamppb.New(now.Add(time.Hour)), WaitingFor: "private delay"},
		{Id: wish, State: handedOff, SubmittedAt: ago(time.Hour)},
		{Id: wish + "/person", State: ready, Human: true},
		{Id: wish + "/deep/running", State: running, Attempts: live},
		{Id: "ask-2-step-3", State: handedOff, SubmittedAt: ago(2 * time.Hour)},
		{Id: "ask-2-step-3/blocked", State: blocked},
		{Id: "ask-2-step-3/check", State: ready, NotBefore: timestamppb.New(now.Add(time.Hour)), WaitingFor: "GitHub's check"},
		{Id: wish + "-step-1", State: blocked, SubmittedAt: ago(4 * time.Hour)},
		{Id: "ask-private", State: ready, SubmittedAt: ago(90*time.Second + time.Millisecond)},
	}}
	want := "Unfinished requests, newest first:\n" +
		"other, submitted 1m30s ago: ready\n" +
		wish + ", submitted 1h0m0s ago: running\n" +
		"ask-2-step-3, submitted 2h0m0s ago: postponed\n" +
		"ask-1, submitted 3h0m0s ago: waiting for person\n" +
		wish + "-step-1, submitted 4h0m0s ago: blocked\n"
	got := statusText(list)
	if !strings.HasSuffix(got, "\n"+want) {
		t.Errorf("status = %q, want it to end with %q", got, want)
	}
	if strings.Contains(got, "private") {
		t.Errorf("private details in %q", got)
	}
}

func TestStatusListsOnlyTheNewestRequests(t *testing.T) {
	t.Parallel()
	list := &taskv1.ListResponse{ReadAt: timestamppb.New(time.Unix(1000, 0))}
	add := func(count int) {
		for range count {
			n := len(list.Tasks)
			list.Tasks = append(list.Tasks, &taskv1.Task{
				Id: fmt.Sprintf("ask-%d", n), State: taskv1.State_STATE_READY, SubmittedAt: timestamppb.New(time.Unix(int64(n), 0)),
			})
		}
	}
	add(20)
	if got := statusText(list); strings.Contains(got, "not shown") {
		t.Errorf("status = %q", got)
	}
	add(2)
	got := statusText(list)
	if !strings.Contains(got, "newest first:\nask-21, ") || strings.Contains(got, "ask-1, ") ||
		!strings.HasSuffix(got, "\nask-2, submitted 16m38s ago: ready\nRequests not shown: 2\n") {
		t.Errorf("status = %q", got)
	}
	add(179)
	got = statusText(list)
	if !strings.Contains(got, "(partial)") || !strings.HasSuffix(got, "\nRequests not shown: at least 181\n") {
		t.Errorf("partial status = %q", got)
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
