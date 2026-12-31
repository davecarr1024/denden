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

// find looks at the tasks, as if their requests ended an hour ago.
func find(tasks []*taskv1.Task, stopped bool) []trouble.Case {
	ended := map[string]time.Time{}
	for _, root := range trouble.EndedWithout(tasks) {
		ended[root] = now.Add(-time.Hour)
	}
	return trouble.Find(tasks, ended, now, stopped)
}

func expect(t *testing.T, tasks []*taskv1.Task, want ...string) {
	t.Helper()
	if got := keys(find(tasks, false)); !slices.Equal(got, want) {
		t.Errorf("found %q, want %q", got, want)
	}
}

func TestEachRequestThatEndsWithoutAResultIsACase(t *testing.T) {
	expect(t, []*taskv1.Task{failed("wish-1", "no file 'a.go' after 12 tries", time.Hour)}, "ended|wish-1")
	// A second one for the same cause is told too, and its attempts add no case.
	two := []*taskv1.Task{failed("wish-1", "no file 'a.go'", time.Hour), failed("wish-2", "no file 'b.go'", time.Hour)}
	expect(t, two, "ended|wish-1", "ended|wish-2")
	if got := find(two, false)[0].Title; got != "Request wish-1 ended without a result: no file …. Den can't tell whether somebody asked again" {
		t.Error(got)
	}
	expect(t, []*taskv1.Task{stopped(t, "wish-1", changev1.Developed_STOPPED_NOTHING_CHANGED)}, "ended|wish-1")
	// The round limit, a cancelled request, and a step below a root that goes on
	// are not such an end.
	cancelled := failed("ask-3", "stop", 48*time.Hour)
	cancelled.State = taskv1.State_STATE_CANCELLED
	expect(t, []*taskv1.Task{stopped(t, "ask-1", changev1.Developed_STOPPED_ROUND_LIMIT), cancelled,
		stopped(t, "ask-4/repair", changev1.Developed_STOPPED_NOTHING_CHANGED), failed("ask-5/fix", "broke", time.Hour)})
	// One that ended long ago is no news.
	old := []*taskv1.Task{failed("ask-2", "long ago", 25*time.Hour)}
	if got := trouble.Find(old, map[string]time.Time{"ask-2": now.Add(-25 * time.Hour)}, now, false); len(got) != 0 {
		t.Error(keys(got))
	}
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
	expect(t, []*taskv1.Task{one}, "cause|ask-1|no reason given")
	long := strings.Repeat("é", 200)
	two := &taskv1.Task{Id: "ask-2", State: taskv1.State_STATE_RUNNING, Attempts: []*taskv1.Attempt{
		broke(taskv1.AttemptState_ATTEMPT_STATE_FAILED, long, time.Hour),
		broke(taskv1.AttemptState_ATTEMPT_STATE_FAILED, long, time.Minute),
	}}
	expect(t, []*taskv1.Task{two}, "cause|ask-2|"+strings.Repeat("é", 160))
}

func TestAReadyTaskWaitsForSomething(t *testing.T) {
	ready := func(id string) *taskv1.Task {
		return &taskv1.Task{Id: id, Contract: "denden.Write", State: taskv1.State_STATE_READY}
	}
	month := ready("ask-1")
	month.MonthlyHeldMicrodollars = 1
	capped := ready("ask-2/review")
	capped.UnaffordableMicrodollars = 5
	plan := ready("ask-3")
	plan.NotBefore = ago(-time.Hour)
	plan.Attempts = []*taskv1.Attempt{{State: taskv1.AttemptState_ATTEMPT_STATE_POSTPONED, Quota: "claude",
		PlanRetryAt: ago(-time.Hour), EndedAt: ago(time.Minute)}}
	later := ready("ask-4")
	later.NotBefore, later.WaitingFor = ago(-time.Minute), "release 7"
	all := []*taskv1.Task{month, capped, plan, later, ready("ask-6"), ready("ask-5")}
	expect(t, all, "stuck|cap|ask-2", "stuck|month", "stuck|plan|claude",
		"stuck|untaken|denden.Write", "stuck|untaken|denden.Write", "stuck|wait|release …")
	for _, c := range find(all, false) {
		if !c.Waits || c.Title == "" || c.Task == "" {
			t.Errorf("case %+v", c)
		}
	}
	// Tasks for a person, and waits for GitHub's running check, are not stuck. Other
	// waits for GitHub are.
	person, check, branch := ready("ask-7"), ready("ask-8"), ready("ask-9")
	person.Human, check.WaitingFor = true, "GitHub's check"
	check.NotBefore = ago(time.Minute)
	overdue := ready("ask-10")
	overdue.NotBefore, overdue.WaitingFor = ago(time.Hour), "GitHub's check"
	branch.NotBefore, branch.WaitingFor = ago(-time.Minute), "GitHub to show the pushed branch"
	expect(t, []*taskv1.Task{person, check, branch}, "stuck|wait|GitHub to show the pushed branch")
	expect(t, []*taskv1.Task{overdue}, "stuck|untaken|denden.Write")
	// While Denden is stopped, nothing is expected to move.
	if got := find(all, true); len(got) != 0 {
		t.Errorf("stopped: %q", keys(got))
	}
}

func TestWorkBehindABusyWorkerIsNotUntaken(t *testing.T) {
	attempt := func(state taskv1.AttemptState) []*taskv1.Attempt {
		return []*taskv1.Attempt{{Implementation: "claude", State: state}}
	}
	// The one that writes is at work on a fix, so a write waits its turn.
	written := &taskv1.Task{Id: "ask-1", Contract: "denden.Write", State: taskv1.State_STATE_SUCCEEDED,
		Attempts: attempt(taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED)}
	fixing := &taskv1.Task{Id: "ask-2", Contract: "denden.Fix", State: taskv1.State_STATE_RUNNING,
		Attempts: attempt(taskv1.AttemptState_ATTEMPT_STATE_ACTIVE)}
	waiting := &taskv1.Task{Id: "ask-3", Contract: "denden.Write", State: taskv1.State_STATE_READY}
	other := &taskv1.Task{Id: "ask-4", Contract: "denden.Land", State: taskv1.State_STATE_READY}
	expect(t, []*taskv1.Task{written, fixing, waiting, other}, "stuck|untaken|denden.Land")
}

func TestADiskWithLittleRoomIsForTheOwnersPhone(t *testing.T) {
	for _, c := range []struct {
		size, free uint64
		title      string // "" if there is room.
		waits      bool
	}{
		{1000, 1000, "", false},
		{1000, 200, "", false},
		{1000, 199, "Only 19% of the disk of Den's machine is left", true},
		{1000, 100, "Only 10% of the disk of Den's machine is left", true},
		{1000, 99, "Only 9% of the disk of Den's machine is left", false},
		{1000, 0, "Only 0% of the disk of Den's machine is left", false},
	} {
		var want []trouble.Case
		if c.title != "" {
			want = []trouble.Case{{Key: "disk|low", Title: c.title, Waits: c.waits, Phone: true}}
		}
		if got := trouble.Disk(c.size, c.free); !slices.Equal(got, want) {
			t.Errorf("%d of %d: %+v, want %+v", c.free, c.size, got, want)
		}
	}
}

func TestOnlyWhatTheOwnerCanActOnIsForTheirPhone(t *testing.T) {
	ready := func(id string) *taskv1.Task {
		return &taskv1.Task{Id: id, Contract: id, State: taskv1.State_STATE_READY}
	}
	month, mine, theirs, login, limit := ready("ask-1"), ready("wish-2"), ready("ask-3"), ready("ask-4"), ready("ask-5")
	month.MonthlyHeldMicrodollars = 1
	mine.UnaffordableMicrodollars, theirs.UnaffordableMicrodollars = 1, 1
	login.NotBefore, login.WaitingFor = ago(-time.Minute), "a worker whose Claude login works"
	limit.NotBefore, limit.WaitingFor = ago(-time.Minute), "the Claude usage limit to reset"
	plan := ready("ask-6")
	plan.NotBefore = ago(-time.Hour)
	plan.Attempts = []*taskv1.Attempt{{State: taskv1.AttemptState_ATTEMPT_STATE_POSTPONED, Quota: "claude",
		PlanRetryAt: ago(-time.Hour), EndedAt: ago(time.Minute)}}
	// As the scheduler leaves a routed task whose sign-in was refused.
	login.Attempts = []*taskv1.Attempt{{State: taskv1.AttemptState_ATTEMPT_STATE_POSTPONED, Quota: "claude",
		PlanRetryAt: ago(-time.Minute), EndedAt: ago(time.Minute)}}
	tasks := []*taskv1.Task{month, mine, theirs, login, limit, plan, ready("ask-7"),
		failed("wish-8", "broke", time.Hour), failed("ask-9", "broke", time.Hour), failed("ask-9-step-1", "gave up", time.Hour)}
	var told []string
	for _, c := range find(tasks, false) {
		if c.Phone {
			told = append(told, c.Key)
		}
	}
	want := []string{"ended|wish-8", "stuck|cap|wish-2", "stuck|month", "stuck|untaken|ask-7",
		"stuck|wait|a worker whose Claude login works"}
	if !slices.Equal(told, want) {
		t.Errorf("for the phone %q, want %q", told, want)
	}
}
