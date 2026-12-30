package trouble_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/task"
	"github.com/davecarr1024/denden/internal/trouble"
)

var now = time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)

func ago(d time.Duration) *timestamppb.Timestamp { return timestamppb.New(now.Add(-d)) }

func failed(id, why string, when time.Duration) *taskv1.Task {
	return &taskv1.Task{Id: id, State: taskv1.State_STATE_FAILED,
		Outcome:  &taskv1.Outcome{Kind: &taskv1.Outcome_Failure{Failure: &taskv1.Failure{Explanation: why}}},
		Attempts: []*taskv1.Attempt{{State: taskv1.AttemptState_ATTEMPT_STATE_FAILED, Explanation: why, EndedAt: ago(when)}}}
}

func stopped(t *testing.T, id string, why changev1.Developed_Stopped) *taskv1.Task {
	value, err := anypb.New(&changev1.Developed{End: &changev1.Developed_Stopped_{Stopped: why}})
	if err != nil {
		t.Fatal(err)
	}
	return &taskv1.Task{Id: id, State: taskv1.State_STATE_SUCCEEDED,
		Outcome:  &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: value}},
		Attempts: []*taskv1.Attempt{{State: taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED, EndedAt: ago(time.Hour)}}}
}

func keys(cases []trouble.Case) []string {
	var keys []string
	for _, c := range cases {
		keys = append(keys, c.Key)
	}
	return keys
}

func expect(t *testing.T, tasks []*taskv1.Task, want ...string) {
	t.Helper()
	if got := keys(trouble.Find(tasks, now, false)); !slices.Equal(got, want) {
		t.Errorf("found %q, want %q", got, want)
	}
}

func TestARequestThatEndsWithoutAResultIsOneCaseForEachCause(t *testing.T) {
	expect(t, []*taskv1.Task{failed("ask-1", "no file 'a.go' after 12 tries", time.Hour)},
		"ended|no file … after … tries")
	// The same cause in another request is the same case, and the same trouble twice.
	expect(t, []*taskv1.Task{failed("ask-1", "no file 'a.go'", time.Hour), failed("ask-2", "no file 'b.go'", time.Hour)},
		"ended|no file …", "twice|no file …")
	expect(t, []*taskv1.Task{stopped(t, "ask-1", changev1.Developed_STOPPED_NOTHING_CHANGED)},
		"ended|the fix of a failed check changed nothing")
	// The round limit, an old failure, a cancelled request, and a step that
	// failed below a root that goes on are not such an end.
	cancelled := failed("ask-3", "stop", 48*time.Hour)
	cancelled.State = taskv1.State_STATE_CANCELLED
	step := failed("ask-4/fix", "broke", time.Hour)
	expect(t, []*taskv1.Task{stopped(t, "ask-1", changev1.Developed_STOPPED_ROUND_LIMIT),
		failed("ask-2", "long ago", 25*time.Hour), cancelled, step})
}

func TestTheSameTroubleTwiceInADayIsACase(t *testing.T) {
	broke := func(state taskv1.AttemptState, why string, when time.Duration) *taskv1.Attempt {
		return &taskv1.Attempt{State: state, Explanation: why, EndedAt: ago(when)}
	}
	handed := broke(taskv1.AttemptState_ATTEMPT_STATE_POSTPONED, "", time.Minute)
	handed.PlanRetryAt = timestamppb.New(task.IncompatibleUntil())
	one := &taskv1.Task{Id: "ask-1", State: taskv1.State_STATE_RUNNING, Attempts: []*taskv1.Attempt{
		broke(taskv1.AttemptState_ATTEMPT_STATE_EXPIRED, "", time.Hour), handed,
		// Waits, attempts that run, and what is old do not count.
		broke(taskv1.AttemptState_ATTEMPT_STATE_POSTPONED, "waits", time.Minute),
		broke(taskv1.AttemptState_ATTEMPT_STATE_POSTPONED, "waits", time.Minute),
		broke(taskv1.AttemptState_ATTEMPT_STATE_FAILED, "old", 25*time.Hour),
		broke(taskv1.AttemptState_ATTEMPT_STATE_FAILED, "old", time.Minute),
		{State: taskv1.AttemptState_ATTEMPT_STATE_ACTIVE},
	}}
	expect(t, []*taskv1.Task{one}, "twice|no reason given")
	long := strings.Repeat("é", 200)
	two := &taskv1.Task{Id: "ask-2", State: taskv1.State_STATE_RUNNING, Attempts: []*taskv1.Attempt{
		broke(taskv1.AttemptState_ATTEMPT_STATE_FAILED, long, time.Hour),
		broke(taskv1.AttemptState_ATTEMPT_STATE_FAILED, long, time.Minute),
	}}
	expect(t, []*taskv1.Task{two}, "twice|"+strings.Repeat("é", 160))
}

func TestAReadyTaskIsACaseForWhatItWaitsFor(t *testing.T) {
	ready := func(id string) *taskv1.Task {
		return &taskv1.Task{Id: id, Contract: "denden.Write", State: taskv1.State_STATE_READY}
	}
	month := ready("ask-1")
	month.MonthlyHeldMicrodollars = 1
	capped := ready("ask-2")
	capped.UnaffordableMicrodollars, capped.CapMicrodollars = 5, 4
	plan := ready("ask-3")
	plan.NotBefore = ago(-time.Hour)
	plan.Attempts = []*taskv1.Attempt{{State: taskv1.AttemptState_ATTEMPT_STATE_POSTPONED, Quota: "claude",
		PlanRetryAt: ago(-time.Hour), EndedAt: ago(time.Minute)}}
	later := ready("ask-4")
	later.NotBefore, later.WaitingFor = ago(-time.Minute), "release 7"
	// A second task that no worker takes is the same case.
	all := []*taskv1.Task{month, capped, plan, later, ready("ask-5"), ready("ask-6")}
	expect(t, all, "stuck|cap|ask-2", "stuck|month", "stuck|plan|claude", "stuck|untaken|denden.Write", "stuck|wait|release …")
	for _, c := range trouble.Find(all, now, false) {
		if c.Hold != 10*time.Minute || c.Title == "" || c.Task == "" {
			t.Errorf("case %+v", c)
		}
	}
	// Tasks for a person, and waits for GitHub's check, are not stuck.
	person, check := ready("ask-7"), ready("ask-8")
	person.Human, check.WaitingFor = true, "GitHub's check"
	expect(t, []*taskv1.Task{person, check})
	// While Denden is stopped, nothing is expected to move.
	if got := trouble.Find(all, now, true); len(got) != 0 {
		t.Errorf("stopped: %q", keys(got))
	}
}
