package pace_test

import (
	"reflect"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/pace"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/story"
)

const day = 24 * 60

// opened is a request of a write task, asked so many minutes ago, with parts.
func opened(id string, minutes int, parts ...story.Part) pace.Request {
	for i := range parts {
		parts[i].Task = id
	}
	return pace.Request{
		ID:    id,
		Tasks: []*taskv1.Task{{Id: id, Contract: develop.WriteChange.Name, State: taskv1.State_STATE_READY}},
		Story: append([]story.Part{{Kind: story.Request, Task: id, Submitted: at(-minutes)}}, parts...),
	}
}

// wait and try are parts from so many minutes ago to so many, or going on if to
// is negative.
func wait(kind story.WaitKind, from, to int) story.Part {
	p := story.Part{Kind: story.Wait, Wait: kind, Began: at(-from)}
	if to >= 0 {
		p.Ended = at(-to)
	}
	return p
}

func try(from, to int) story.Part {
	p := wait("", from, to)
	p.Kind = story.Try
	return p
}

func loss(cause pace.Cause, minutes, requests int) pace.Loss {
	return pace.Loss{Cause: cause, For: time.Duration(minutes) * time.Minute, Requests: requests}
}

func TestADayCountsEachMomentOfARequestOnce(t *testing.T) {
	t.Parallel()
	got := pace.Lost([]pace.Request{
		// The person was waited for first. A try takes its time away, and the
		// wait that goes on is counted up to now.
		opened("a", 2*day, wait(story.ForPerson, 100, 40), wait(story.ForBudget, 80, 20), try(70, 60), wait(story.ForWorker, 15, -1)),
		// Only what lies within the day counts.
		opened("b", 2*day, wait(story.ForPerson, day+600, day-30)),
	}, now)
	want := []pace.Loss{loss(pace.You, 50+30, 2), loss(pace.Budget, 20, 1), loss(pace.Writer, 15, 1)}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestADayCountsTheTimeInWhichNothingWasAsked(t *testing.T) {
	t.Parallel()
	ended := func(from, to int) pace.Request {
		r := opened("x", from)
		r.Story[0].Ended = at(-to)
		return r
	}
	// Requests that overlap cover their time once.
	got := pace.Lost([]pace.Request{ended(100, 40), ended(day+60, day-200), ended(80, 30), ended(90, 50)}, now)
	want := []pace.Loss{loss(pace.Unasked, day-200-70, 0)}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	// Without a time of submission a request counts as asked all day.
	unknown := opened("y", 0)
	unknown.Story[0].Submitted = nil
	if got := pace.Lost([]pace.Request{unknown}, now); len(got) != 0 {
		t.Errorf("got %+v, want nothing", got)
	}
}

func TestADayNamesNoCauseUnderTenMinutes(t *testing.T) {
	t.Parallel()
	over := opened("over", day, wait(story.ForPerson, 30, -1))
	over.Tasks[0].State = taskv1.State_STATE_SUCCEEDED
	got := pace.Lost([]pace.Request{
		opened("a", day, wait(story.ForPerson, 9, -1), wait(story.ForTasks, 500, 400)),
		// A short wait for a worker is no cause, and the end of this wait of a
		// task that is over is not known.
		over,
		opened("c", day, wait(story.ForBudget, 10, -1)),
	}, now)
	if want := []pace.Loss{loss(pace.Budget, 10, 1)}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestEachRuleHoldsFromItsEdge(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		most      pace.Loss
		unused    int32
		questions int
		open      int
		want      pace.Advice
	}{
		"a writer":               {loss(pace.Writer, 120, 1), 10, 0, 1, pace.OneMoreWriter},
		"a writer, too short":    {loss(pace.Writer, 119, 1), 90, 0, 1, ""},
		"a writer, no plan left": {loss(pace.Writer, 120, 1), 9, 0, 1, ""},
		"you":                    {loss(pace.You, 10, 1), 0, 1, 1, pace.Answer},
		"you, no question":       {loss(pace.You, 600, 1), 0, 0, 1, ""},
		"nothing asked":          {loss(pace.Unasked, 10, 0), 0, 0, 0, pace.AskForMore},
		"asked by now":           {loss(pace.Unasked, 600, 0), 0, 0, 1, ""},
		"another cause":          {loss(pace.Check, 600, 1), 90, 1, 0, ""},
	} {
		facts := pace.Facts{Unused: func() int32 { return test.unused }, Questions: test.questions, Open: test.open}
		if got := pace.Advise(test.most, facts); got != test.want {
			t.Errorf("%s: %q, want %q", name, got, test.want)
		}
	}
}

func TestThePlanOfWritersIsThatOfTheLatestTryToWrite(t *testing.T) {
	t.Parallel()
	with := func(plan string, minutes int) story.Part {
		p := try(minutes, 0)
		p.Plan = plan
		return p
	}
	other := opened("b", day, with("other", 1))
	other.Tasks[0].Contract = publish.CheckChange.Name
	got := pace.WriterPlan([]pace.Request{opened("a", day, with("old", 90), with("new", 30), with("older", 60), with("", 2)), other})
	if got != "new" {
		t.Errorf("plan = %q, want new", got)
	}
}

func TestATryThatOnlyLooksIsNoWork(t *testing.T) {
	t.Parallel()
	ago := func(d time.Duration) *timestamppb.Timestamp { return timestamppb.New(now.Add(-d)) }
	looking := func() *taskv1.Task {
		return &taskv1.Task{Id: "check", Contract: publish.CheckChange.Name, State: taskv1.State_STATE_RUNNING, Attempts: []*taskv1.Attempt{
			{State: taskv1.AttemptState_ATTEMPT_STATE_POSTPONED, Implementation: "github", StartedAt: ago(time.Hour), EndedAt: ago(time.Hour)},
			{State: taskv1.AttemptState_ATTEMPT_STATE_ACTIVE, Implementation: "github", StartedAt: ago(time.Second), Deadline: ago(-time.Hour)},
		}}
	}
	task := looking()
	got := pace.WithoutLooks([]*taskv1.Task{task}, now)
	if pace.Runs(got, now) || got[0].State != taskv1.State_STATE_READY || len(got[0].Attempts) != 1 || len(task.Attempts) != 2 {
		t.Errorf("got %v from %v", got, task)
	}
	// The request goes on waiting for the check.
	history := []*taskv1.Transition{{Task: "check", To: taskv1.State_STATE_READY, At: ago(time.Hour)}}
	found := pace.Of([]pace.Request{{ID: "check", Tasks: got, Story: story.Tell(got, history)}}, now)
	if found.Working != 0 || len(found.Waits) != 1 || found.Waits[0].Cause != pace.Check {
		t.Errorf("found %+v, want a wait for the check", found)
	}

	for name, change := range map[string]func(*taskv1.Task){
		"it has run too long": func(t *taskv1.Task) { t.Attempts[1].StartedAt = ago(time.Minute) },
		"a model worked":      func(t *taskv1.Task) { t.Attempts[0].Models = []string{"m"} },
		"it waited for quota": func(t *taskv1.Task) { t.Attempts[0].QuotaLimited = true },
		"another does it":     func(t *taskv1.Task) { t.Attempts[1].Implementation = "other" },
		"another contract":    func(t *taskv1.Task) { t.Contract = develop.WriteChange.Name },
		"the first try":       func(t *taskv1.Task) { t.Attempts = t.Attempts[1:] },
	} {
		task := looking()
		change(task)
		if !pace.Runs(pace.WithoutLooks([]*taskv1.Task{task}, now), now) {
			t.Errorf("%s: the task counts as not at work", name)
		}
	}
}
