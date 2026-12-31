package trouble_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/review"
	"github.com/davecarr1024/denden/internal/trouble"
)

func packed(t *testing.T, m proto.Message) *anypb.Any {
	t.Helper()
	value, err := anypb.New(m)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

// worked is a task that an implementation finished so long ago.
func worked(id, contract, implementation string, when time.Duration) *taskv1.Task {
	return &taskv1.Task{Id: id, Contract: contract, State: taskv1.State_STATE_SUCCEEDED, SubmittedAt: ago(when),
		Attempts: []*taskv1.Attempt{{State: taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED, Implementation: implementation, EndedAt: ago(when)}}}
}

// tried is a request that came to its end after attempts that broke so long ago.
func tried(id, implementation, why string, when ...time.Duration) *taskv1.Task {
	t := &taskv1.Task{Id: id, Contract: "c", State: taskv1.State_STATE_SUCCEEDED}
	for _, w := range when {
		t.Attempts = append(t.Attempts, &taskv1.Attempt{State: taskv1.AttemptState_ATTEMPT_STATE_FAILED,
			Implementation: implementation, Explanation: why, EndedAt: ago(w)})
	}
	return t
}

// gone is a lost request of a contract, submitted before it failed. It ended an
// hour ago, as find has it, and so did its attempt.
func gone(id, contract string, input *anypb.Any) *taskv1.Task {
	t := failed(id, "broke", time.Hour)
	t.Contract, t.Input, t.SubmittedAt = contract, input, ago(2*time.Hour)
	return t
}

func TestALostRequestIsOverOnlyWithASign(t *testing.T) {
	reviewOf := func(repository, base, head string) *anypb.Any {
		return packed(t, &reviewv1.ReviewChangeRequest{Change: &reviewv1.Change{Repository: repository, Base: base, Head: head}})
	}
	later := func(id, contract string, input *anypb.Any, when time.Duration) *taskv1.Task {
		task := worked(id, contract, "i", when)
		task.Input = input
		return task
	}
	change := func(text string, when time.Duration) *taskv1.Task {
		return later("ask-9", develop.DevelopChange.Name,
			packed(t, &changev1.DevelopChangeRequest{Request: &changev1.ChangeRequest{Text: text}}), when)
	}
	proposal := func(wish string) *taskv1.Task {
		return later("wish-9", propose.Propose.Name, packed(t, &proposalv1.ProposeRequest{Wish: wish}), time.Minute)
	}
	const read, minute = "read", time.Minute
	reviewed := review.ReviewChange.Name
	for name, test := range map[string]struct {
		lost, id, contract string
		after              *taskv1.Task
		over               bool
	}{
		"the same head reviewed": {lost: "ask-1", contract: reviewed, after: later("ask-2", reviewed, reviewOf("o/r", "b", "h"), minute), over: true},
		"reviewed before":        {lost: "ask-1", contract: reviewed, after: later("ask-2", reviewed, reviewOf("o/r", "b", "h"), 3*time.Hour)},
		"another head":           {lost: "ask-1", contract: reviewed, after: later("ask-2", reviewed, reviewOf("o/r", "b", "other"), minute)},
		"only its last part":     {lost: "ask-1", contract: reviewed, after: later("ask-2", reviewed, reviewOf("o/r", "later", "h"), minute)},
		"another repository":     {lost: "ask-1", contract: reviewed, after: later("ask-2", reviewed, reviewOf("o/s", "b", "h"), minute)},
		"newer documents":        {lost: "docs-a-1", contract: read, after: later("docs-b-1", read, nil, minute), over: true},
		"a newer record of help": {lost: "help-a-1", contract: read, after: later("help-b-1", read, nil, minute), over: true},
		"a newer choice":         {lost: "next-1", contract: read, after: later("next-2", read, nil, minute), over: true},
		"an older reading":       {lost: "docs-a-1", contract: read, after: later("docs-b-1", read, nil, 3*time.Hour)},
		"another beginning":      {lost: "docs-a-1", contract: read, after: later("help-b-1", read, nil, minute)},
		"another contract":       {lost: "docs-a-1", contract: read, after: later("docs-b-1", "other", nil, minute)},
		"the change of a choice": {lost: "next-1-change", contract: read, after: later("next-2-change", read, nil, minute)},
		"asked again":            {lost: "ask-1", after: change("Once more.\nAgain: ask-1\n", minute), over: true},
		"proposed again":         {lost: "ask-1", after: proposal("Once more.\r\nAgain: ask-1\r\n"), over: true},
		"an owner's asked again": {lost: "wish-1", after: change("Again: wish-1", minute), over: true},
		"asked before it ended":  {lost: "ask-1", after: change("Again: ask-1", 3*time.Hour)},
		"in a sentence":          {lost: "ask-1", after: change("Do it. Again: ask-1", minute)},
		"for another request":    {lost: "ask-1", after: change("Again: ask-10", minute)},
		"no time of asking":      {lost: "ask-1", after: &taskv1.Task{Id: "ask-9", Contract: develop.DevelopChange.Name}},
	} {
		t.Run(name, func(t *testing.T) {
			input := reviewOf("o/r", "b", "h")
			lost := gone(test.lost, test.contract, input)
			lost.Attempts = nil // Only the sign for the request is looked at here.
			key := "cause|" + test.lost + "|broke"
			if strings.HasPrefix(test.lost, "wish-") {
				key = "ended|" + test.lost
			}
			if test.over {
				key = "over|" + key
			}
			got := find([]*taskv1.Task{lost, test.after}, false)
			if len(got) != 1 || got[0].Key != key || test.over && got[0].Phone ||
				strings.Contains(got[0].Title, "asked again") == test.over {
				t.Errorf("found %+v, want %s", got, key)
			}
		})
	}
}

func TestFailedAttemptsAreOverOnceAsMuchWorkWasFinished(t *testing.T) {
	broke := func(id, implementation string) *taskv1.Task {
		return tried(id, implementation, "broke", time.Hour)
	}
	fine := func(id, implementation string, when time.Duration) *taskv1.Task {
		return worked(id, "c", implementation, when)
	}
	both := []*taskv1.Task{broke("ask-1", "i"), broke("ask-2", "i")}
	version := fine("ask-4", "i", time.Minute)
	version.ContractVersion = 2
	for name, test := range map[string]struct {
		after []*taskv1.Task
		over  bool
	}{
		"as many finished":       {[]*taskv1.Task{fine("ask-3", "i", time.Minute), fine("ask-4", "i", time.Minute)}, true},
		"one for two":            {[]*taskv1.Task{fine("ask-3", "i", time.Minute)}, false},
		"one before the failure": {[]*taskv1.Task{fine("ask-3", "i", time.Minute), fine("ask-4", "i", 2*time.Hour)}, false},
		"another implementation": {[]*taskv1.Task{fine("ask-3", "i", time.Minute), fine("ask-4", "j", time.Minute)}, false},
		"a newer version":        {[]*taskv1.Task{fine("ask-3", "i", time.Minute), version}, true},
	} {
		t.Run(name, func(t *testing.T) {
			want := "cause|ask-2|broke"
			if test.over {
				want = "over|" + want
			}
			expect(t, append(slices.Clone(both), test.after...), want)
		})
	}
	// What works for others does not show that work which is still to be done will.
	for state, over := range map[taskv1.State]bool{
		taskv1.State_STATE_READY: false, taskv1.State_STATE_RUNNING: false, taskv1.State_STATE_BLOCKED: false,
		taskv1.State_STATE_CANCELLED: true, taskv1.State_STATE_HANDED_OFF: true,
	} {
		// It is for a person, so it is no case of its own while it is ready.
		hard := tried("ask-1", "i", "broke", 2*time.Hour, time.Hour)
		hard.State, hard.Human = state, true
		want := "cause|ask-1|broke"
		if over {
			want = "over|" + want
		}
		expect(t, []*taskv1.Task{hard, fine("ask-2", "i", time.Minute), fine("ask-3", "i", time.Minute)}, want)
	}
	// Nor does it for a step that failed for good while its request went on.
	step := tried("ask-1/opinion", "i", "broke", 2*time.Hour, time.Hour)
	step.State = taskv1.State_STATE_FAILED
	expect(t, []*taskv1.Task{step, fine("ask-2", "i", time.Minute), fine("ask-3", "i", time.Minute)}, "cause|ask-1|broke")
	// Each implementation that had the cause has to work again.
	two := []*taskv1.Task{broke("ask-1", "i"), broke("ask-2", "j"), fine("ask-3", "i", time.Minute)}
	expect(t, two, "cause|ask-2|broke")
	expect(t, append(two, fine("ask-4", "j", time.Minute)), "over|cause|ask-2|broke")
}

func TestACauseIsOverOnlyWhenAllOfItIs(t *testing.T) {
	read := func(id string) *taskv1.Task { return gone(id, "read", nil) }
	newer := worked("docs-c-1", "read", "i", time.Minute)
	// Both readings were replaced, and so their failed attempts are over too.
	expect(t, []*taskv1.Task{read("docs-a-1"), read("docs-b-1"), newer}, "over|cause|docs-b-1|broke")
	// Only one of two lost requests is over.
	expect(t, []*taskv1.Task{read("docs-a-1"), read("ask-1"), newer}, "cause|docs-a-1|broke")
}

func TestACauseIsNotOverWhileALostRequestCannotBeRead(t *testing.T) {
	read, unread := gone("docs-a-1", "read", nil), gone("ask-1", "c", nil)
	unread.Attempts = nil
	tasks := []*taskv1.Task{read, unread, worked("docs-b-1", "read", "i", time.Minute)}
	ended := map[string]time.Time{"docs-a-1": now.Add(-time.Hour)}
	if got := keys(trouble.Find(tasks, ended, now, false)); !slices.Equal(got, []string{"cause|docs-a-1|broke"}) {
		t.Errorf("found %q", got)
	}
	// By itself it makes no case, since nobody knows when it ended.
	if got := keys(trouble.Find([]*taskv1.Task{unread}, nil, now, false)); len(got) != 0 {
		t.Errorf("found %q", got)
	}
}

func TestACauseIsCountedOverItsRequests(t *testing.T) {
	step := tried("ask-1/write", "i", "the patch changes nothing; the writer says: No.", 3*time.Hour, 2*time.Hour)
	lost := failed("ask-1", "ask-1/write: the patch changes nothing; the writer says: Why?", time.Hour)
	lost.Attempts = nil
	other := failed("ask-2", "the patch changes nothing; the writer says: Because.", time.Hour)
	other.Attempts = nil
	got := find([]*taskv1.Task{lost, step, other}, false)
	const title = "A patch changed nothing (3 times in the last day, last in request ask-2). Den can't tell whether somebody asked again"
	if len(got) != 1 || got[0].Key != "cause|ask-2|the patch changes nothing; the writer says:" || got[0].Title != title || got[0].Task != "ask-2" {
		t.Errorf("found %+v", got)
	}
	// The cause comes back after it was over, under the request that it happened to.
	before := []*taskv1.Task{tried("ask-1", "i", "broke", 3*time.Hour, 3*time.Hour), worked("ask-2", "c", "i", 2*time.Hour)}
	expect(t, before, "over|cause|ask-1|broke")
	expect(t, append(before, tried("ask-3", "i", "broke", time.Minute)), "cause|ask-3|broke")
}

func TestTheCausesThatDendenWordsAreSaidPlainly(t *testing.T) {
	for why, want := range map[string]string{
		"the change is too large to review: it takes 9 bytes, over 8":             "A change was too large to review",
		`refused: "a_test.go" may only be changed if the request names it`:        "A change needed a file that the request does not name",
		`refused: "internal/testkit/a.go" is part of the test harness`:            "A change needed the test harness, which is closed to it",
		"project documents are incomplete, too large or may contain a credential": "The project's documents could not be read",
		"the patch changes nothing":                                               "A patch changed nothing",
		"the fix of a failed check changed nothing":                               "The fix of a failed check changed nothing",
		"the answer would cost more than one attempt may spend":                   "An answer would have cost too much",
		"the project cannot be read: refused":                                     "The project's documents could not be read",
		"something else happened":                                                 "something else happened",
	} {
		got := find([]*taskv1.Task{tried("ask-1", "i", why, time.Hour, time.Hour)}, false)
		if len(got) != 1 || got[0].Title != want+" (2 times in the last day, last in request ask-1)" {
			t.Errorf("%s: found %+v", why, got)
		}
	}
	got := find([]*taskv1.Task{gone("ask-1", "c", nil)}, false)
	if len(got) != 1 || !strings.HasPrefix(got[0].Title, "broke (once in the last day") || got[0].Phone {
		t.Errorf("found %+v", got)
	}
}
