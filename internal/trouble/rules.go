package trouble

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/task"
)

const (
	// recent is how long what has happened is still news.
	recent = 24 * time.Hour
	// unmoved is how long a task may wait with nobody working on it.
	unmoved = 10 * time.Minute
	// longest bounds the text of a cause.
	longest = 160
	// check is what a task waits for while GitHub checks a commit, which is work
	// that goes on.
	check = "GitHub's check"
)

// Case is one thing that is wrong. Its key names it, so that it is told only once.
// One that is about no task has none.
type Case struct {
	Key, Title, Task string
	// Waits says that it counts only once its task has waited for long, or for the
	// case of the disk, once the room has been low for long.
	Waits bool
	// Phone says that the owner can do something about it, or loses something, so
	// their phone is told. Every other case is listed only. It is needsOwner of the key.
	Phone bool
	// New says that it is a cause that came with the release.
	New bool
	// after is when the request of the task was last let go on. No wait counts
	// from before it.
	after time.Time
}

// signIn is in what a task waits for when a sign-in no longer works.
const signIn = "login works"

// repairPrefix names a request for a repair in words of Denden's own, which a card or
// Denden itself started. It is not the name of one from the box, which says that a
// person worded it.
const repairPrefix = "fix-"

// owners reports whether a request was started in Den, in its box or by a button of
// a card. What is asked on GitHub is answered there, to whoever asked, and nobody
// asked for what Denden started by itself.
func owners(id string) bool {
	return strings.HasPrefix(id, "wish-") || strings.HasPrefix(id, repairPrefix) && !byDenden(id)
}

var varying = regexp.MustCompile(`"[^"]*"|'[^']*'|\S*[0-9/]\S*`)

// writerSays begins what a model said of its own patch, which differs each time.
const writerSays = "the writer says:"

// cause is why something failed. A request and its failed step have the same one,
// so it leaves out what names the step, and what the writer said.
func cause(explanation string) string {
	if before, _, found := strings.Cut(explanation, writerSays); found {
		explanation = before + writerSays
	}
	why := words(explanation)
	for strings.HasPrefix(why, "…") {
		why = strings.TrimSpace(strings.TrimPrefix(why, "…"))
	}
	return bounded(why)
}

// steady is what a text says, without what differs from one time to the next.
func steady(text string) string { return bounded(words(text)) }

func words(text string) string {
	return strings.Join(strings.Fields(varying.ReplaceAllString(text, "…")), " ")
}

func bounded(said string) string {
	if said == "" {
		return "no reason given"
	}
	if runes := []rune(said); len(runes) > longest {
		said = string(runes[:longest])
	}
	return said
}

// Find returns what is wrong with some tasks now. Ended holds when the requests of
// EndedWithout ended. Several tasks can wait for the same thing, and each is a case
// with that key. While Denden is stopped, nothing is expected to move.
func Find(tasks []*taskv1.Task, ended map[string]time.Time, now time.Time, stopped bool) []Case {
	cases := byCause(tasks, ended, now)
	// The implementations that run now, and those that have run each contract.
	busy, served := map[string]bool{}, map[string][]string{}
	for _, t := range tasks {
		for _, a := range t.Attempts {
			served[kind(t)] = append(served[kind(t)], a.Implementation)
			if a.State == taskv1.AttemptState_ATTEMPT_STATE_ACTIVE {
				busy[a.Implementation] = true
			}
		}
	}
	for _, t := range tasks {
		if !stopped && t.State == taskv1.State_STATE_READY && !t.Human && !checking(t, now) {
			// Work that waits its turn behind a busy worker is not stuck.
			behind := slices.ContainsFunc(served[kind(t)], func(name string) bool { return busy[name] })
			if c := stuck(t, now); !behind || !strings.HasPrefix(c.Key, untaken) {
				cases = append(cases, c)
			}
		}
	}
	slices.SortFunc(cases, func(a, b Case) int { return cmp.Or(cmp.Compare(a.Key, b.Key), cmp.Compare(a.Task, b.Task)) })
	return cases
}

// kind names what a task asks, in its version.
func kind(t *taskv1.Task) string { return fmt.Sprintf("%s@%d", t.Contract, t.ContractVersion) }

// checking reports whether GitHub checks a commit for a task. Once the next look
// at the check is long overdue, nobody is waiting for it.
func checking(t *taskv1.Task, now time.Time) bool {
	return t.WaitingFor == check && now.Sub(t.NotBefore.AsTime()) < unmoved
}

// brokeOrHandedBack reports whether an attempt went wrong. A wait is not, but
// handing back work that it cannot do is.
func brokeOrHandedBack(a *taskv1.Attempt) bool {
	switch a.State {
	case taskv1.AttemptState_ATTEMPT_STATE_FAILED, taskv1.AttemptState_ATTEMPT_STATE_EXPIRED:
		return true
	case taskv1.AttemptState_ATTEMPT_STATE_POSTPONED:
		return a.PlanRetryAt.AsTime().Equal(task.IncompatibleUntil())
	}
	return false
}

// endedWithout says why a task shows that a request gave nothing, if it does. Only
// the root of a request has its outcome: a step below can fail while the request
// goes on. One that a person cancelled is what they wanted.
func endedWithout(t *taskv1.Task) (string, bool) {
	if t.Id != task.Root(t.Id) {
		return "", false
	}
	if t.State == taskv1.State_STATE_FAILED {
		return cause(t.GetOutcome().GetFailure().GetExplanation()), true
	}
	developed := &changev1.Developed{}
	if t.State != taskv1.State_STATE_SUCCEEDED || t.GetOutcome().GetValue().UnmarshalTo(developed) != nil {
		return "", false
	}
	return "the fix of a failed check changed nothing", developed.GetStopped() == changev1.Developed_STOPPED_NOTHING_CHANGED
}

// EndedWithout returns the requests that ended and gave nothing.
func EndedWithout(tasks []*taskv1.Task) []string {
	var roots []string
	for _, t := range tasks {
		if _, ok := endedWithout(t); ok {
			roots = append(roots, t.Id)
		}
	}
	return roots
}

// stuckPrefix starts the key of every case of work that does not move.
const stuckPrefix = "stuck|"

// untaken starts the key of a task that could run, and that no worker takes.
const untaken = stuckPrefix + "untaken|"

// stuck says what a ready task waits for. One key stands for everything that waits
// for the same thing.
func stuck(t *taskv1.Task, now time.Time) Case {
	c := Case{Task: t.Id, Waits: true}
	switch {
	case t.MonthlyHeldMicrodollars > 0:
		c.Key, c.Title = "stuck|month", "Work is held by the monthly budget"
	case t.UnaffordableMicrodollars > 0:
		c.Key = "stuck|cap|" + task.Root(t.Id)
		c.Title = fmt.Sprintf("Request %s is held by its cap", task.Root(t.Id))
	// A refused sign-in can be a routed task's plan wait too, and only the owner
	// repairs it, so it is looked at first.
	case t.NotBefore != nil && t.NotBefore.AsTime().After(now) && strings.Contains(t.WaitingFor, signIn):
		why := steady(t.WaitingFor)
		c.Key, c.Title = "stuck|wait|"+why, "Work is postponed because of "+why
	case task.PlanWindow(t):
		plan := t.Attempts[len(t.Attempts)-1].Quota
		c.Key, c.Title = "stuck|plan|"+plan, "Work waits for the plan "+plan
	case t.NotBefore != nil && t.NotBefore.AsTime().After(now):
		why := steady(t.WaitingFor)
		c.Key, c.Title = "stuck|wait|"+why, "Work is postponed because of "+why // Limits and other services pass.
	default:
		c.Key, c.Title = untaken+t.Contract, "No worker takes "+t.Contract
	}
	c.Phone = needsOwner(c.Key)
	return c
}
