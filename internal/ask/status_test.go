package ask

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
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

// endings is a server with ended requests, and the unfinished tasks it is given.
type endings struct {
	taskv1connect.TaskServiceClient
	now        time.Time
	unfinished []*taskv1.Task
	roots      []*taskv1.Task
	history    map[string][]*taskv1.Transition
	// read counts the histories read.
	read int
	// The calls that fail.
	noUnfinished, noEnded, noHistory bool
}

func (e *endings) List(_ context.Context, q *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	ended := q.Msg.Progress == taskv1.Progress_PROGRESS_ENDED
	if ended && e.noEnded || !ended && e.noUnfinished {
		return nil, errors.New("no list")
	}
	list := &taskv1.ListResponse{ReadAt: timestamppb.New(e.now), Tasks: e.unfinished}
	if ended {
		list.Tasks = e.roots[:min(len(e.roots), int(q.Msg.Limit))]
	}
	return connect.NewResponse(list), nil
}

func (e *endings) History(_ context.Context, q *connect.Request[taskv1.HistoryRequest]) (*connect.Response[taskv1.HistoryResponse], error) {
	if e.noHistory {
		return nil, errors.New("no history")
	}
	e.read++
	return connect.NewResponse(&taskv1.HistoryResponse{Transitions: e.history[q.Msg.Root]}), nil
}

// add appends a request that ended this long ago, and changed last as long ago
// as the second duration says.
func (e *endings) add(id string, state taskv1.State, ended, changed time.Duration) *taskv1.Task {
	root := &taskv1.Task{Id: id, State: state}
	e.roots = append(e.roots, root)
	if e.history == nil {
		e.history = map[string][]*taskv1.Transition{}
	}
	e.history[id] = []*taskv1.Transition{
		{Task: id, To: state, At: timestamppb.New(e.now.Add(-ended)), Why: "private why"},
		{Task: id + "/child", To: taskv1.State_STATE_CANCELLED, At: timestamppb.New(e.now.Add(-changed))},
	}
	return root
}

func TestStatusListsWhatEndedInTheLastDay(t *testing.T) {
	t.Parallel()
	const failed, cancelled = taskv1.State_STATE_FAILED, taskv1.State_STATE_CANCELLED
	server := &endings{now: time.Unix(1_000_000, 0)}
	reason := func(r taskv1.Reason) *taskv1.Outcome {
		return &taskv1.Outcome{Kind: &taskv1.Outcome_Failure{Failure: &taskv1.Failure{Reason: r, Explanation: "private explanation", Cause: "private-cause"}}}
	}
	server.add("ask-1", failed, 2*time.Hour, time.Minute).Outcome = reason(taskv1.Reason_REASON_ATTEMPTS_EXHAUSTED)
	server.add("private-name", cancelled, time.Hour, time.Hour)
	server.add("ask-2", taskv1.State_STATE_SUCCEEDED, 25*time.Hour, 2*time.Hour)
	server.add("ask-3", failed, 24*time.Hour, 3*time.Hour).Outcome = reason(taskv1.Reason(999))
	server.add("ask-4", cancelled, 25*time.Hour, 25*time.Hour)
	server.add("ask-5", cancelled, 26*time.Hour, 26*time.Hour)
	got, err := Desk{Tasks: server}.status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	const want = "\nRequests ended in the last 24 hours, newest first:\n" +
		"other, cancelled 1h0m0s ago\n" +
		"ask-1, failed 2h0m0s ago: attempts exhausted\n" +
		"ask-3, failed 24h0m0s ago: other\n"
	if !strings.HasSuffix(got, want) || strings.Contains(got, "private") {
		t.Errorf("status = %q, want it to end with %q", got, want)
	}
	if server.read != 5 {
		t.Errorf("read %d histories", server.read)
	}
}

func TestStatusListsNoRequestAsBothUnfinishedAndEnded(t *testing.T) {
	t.Parallel()
	const cancelled = taskv1.State_STATE_CANCELLED
	server := &endings{now: time.Unix(1_000_000, 0)}
	// The end of ask-1 has a time before the reading, but could not be read yet.
	server.unfinished = []*taskv1.Task{{Id: "ask-1", State: taskv1.State_STATE_READY, SubmittedAt: timestamppb.New(server.now)}}
	server.add("ask-1", cancelled, time.Second, time.Second)
	server.add("ask-2", cancelled, -time.Second, -time.Second)
	server.add("ask-3", cancelled, 0, 0)
	got, err := Desk{Tasks: server}.status(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	const want = "\nRequests ended in the last 24 hours, newest first:\nask-3, cancelled 0s ago\n"
	if strings.Count(got, "ask-1, ") != 1 || strings.Contains(got, "ask-2") || !strings.HasSuffix(got, want) {
		t.Errorf("status = %q", got)
	}
}

func TestStatusSaysWhatItDoesNotShowOfTheEnded(t *testing.T) {
	t.Parallel()
	server := &endings{now: time.Unix(1_000_000, 0)}
	add := func(count int, ago time.Duration) {
		for range count {
			server.add(fmt.Sprintf("ask-%d", len(server.roots)), taskv1.State_STATE_SUCCEEDED, ago, ago)
		}
	}
	says := func(end string) {
		t.Helper()
		got, err := Desk{Tasks: server}.endedText(t.Context(), &taskv1.ListResponse{ReadAt: timestamppb.New(server.now)})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(got, end) {
			t.Errorf("ended = %q, want it to end with %q", got, end)
		}
	}
	add(22, time.Hour)
	says("\nask-19, succeeded 1h0m0s ago\nEnded requests not shown: 2\n")
	add(78, time.Hour)
	add(1, 25*time.Hour)
	says("\nask-19, succeeded 1h0m0s ago\nEnded requests not shown: 80\n")
	server.roots = server.roots[:100]
	add(1, time.Hour)
	says("\nThe reading of ended requests does not reach back 24 hours.\nEnded requests not shown: at least 80\n")
}

func TestStatusFailsWithoutItsReadings(t *testing.T) {
	t.Parallel()
	for _, server := range []*endings{{noUnfinished: true}, {noEnded: true}, {noHistory: true}} {
		server.add("ask-1", taskv1.State_STATE_FAILED, 0, 0)
		if _, err := (Desk{Tasks: server}).status(t.Context()); err == nil {
			t.Errorf("no error from %+v", server)
		}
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
