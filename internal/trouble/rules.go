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
)

// Case is one thing that is wrong. Its key names it, so that it is told only once.
type Case struct {
	Key, Title, Task string
	// Hold is how long the state must last before it counts.
	Hold time.Duration
}

var varying = regexp.MustCompile(`"[^"]*"|'[^']*'|\S*[0-9/]\S*`)

// cause is what an explanation says, without what differs from one time to the next.
func cause(explanation string) string {
	said := strings.Join(strings.Fields(varying.ReplaceAllString(explanation, "…")), " ")
	if said == "" {
		return "no reason given"
	}
	if runes := []rune(said); len(runes) > longest {
		said = string(runes[:longest])
	}
	return said
}

// Find returns what is wrong with some tasks now, one case for each key. While
// Denden is stopped, nothing is expected to move.
func Find(tasks []*taskv1.Task, now time.Time, stopped bool) []Case {
	trees := map[string][]*taskv1.Task{}
	for _, t := range tasks {
		trees[task.Root(t.Id)] = append(trees[task.Root(t.Id)], t)
	}
	found := map[string]Case{}
	add := func(c Case) {
		if _, ok := found[c.Key]; !ok {
			found[c.Key] = c
		}
	}
	troubled := map[string][]string{} // The tasks of each cause, once for each time.
	for root, all := range trees {
		var ended time.Time
		for _, t := range all {
			for _, a := range t.Attempts {
				at := a.GetEndedAt().AsTime()
				if a.EndedAt != nil && at.After(ended) {
					ended = at
				}
				if a.EndedAt != nil && now.Sub(at) < recent && brokeOrHandedBack(a) {
					why := cause(a.Explanation)
					troubled[why] = append(troubled[why], t.Id)
				}
			}
		}
		for _, t := range all {
			if why, ok := endedWithout(t, t.Id == root); ok && now.Sub(ended) < recent {
				add(Case{Key: "ended|" + why, Title: "A request ended without a result: " + why, Task: root})
			}
			if !stopped && t.State == taskv1.State_STATE_READY && !t.Human {
				if c, ok := stuck(all, t, now); ok {
					add(c)
				}
			}
		}
	}
	for why, ids := range troubled {
		if len(ids) > 1 {
			add(Case{Key: "twice|" + why, Title: "The same trouble twice in a day: " + why, Task: slices.Max(ids)})
		}
	}
	cases := make([]Case, 0, len(found))
	for _, c := range found {
		cases = append(cases, c)
	}
	slices.SortFunc(cases, func(a, b Case) int { return cmp.Compare(a.Key, b.Key) })
	return cases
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

// endedWithout says why a task shows that its request gave nothing, if it does. A
// failure counts at the root only, which has the outcome of the request. One that
// a person cancelled is what they wanted.
func endedWithout(t *taskv1.Task, root bool) (string, bool) {
	if root && t.State == taskv1.State_STATE_FAILED {
		return cause(t.GetOutcome().GetFailure().GetExplanation()), true
	}
	developed := &changev1.Developed{}
	if t.State != taskv1.State_STATE_SUCCEEDED || t.GetOutcome().GetValue().UnmarshalTo(developed) != nil {
		return "", false
	}
	return "the fix of a failed check changed nothing", developed.GetStopped() == changev1.Developed_STOPPED_NOTHING_CHANGED
}

// stuck says what a ready task waits for, if that is worth telling once it has
// lasted. One case stands for everything that waits for the same thing.
func stuck(tree []*taskv1.Task, t *taskv1.Task, now time.Time) (Case, bool) {
	c := Case{Task: t.Id, Hold: unmoved}
	switch price := t.UnaffordableMicrodollars; {
	case strings.Contains(t.WaitingFor, "GitHub"):
		return c, false
	case t.MonthlyHeldMicrodollars > 0:
		c.Key, c.Title = "stuck|month", "Work is held by the monthly budget"
	case price > 0 && price > task.NewTree(tree...).Left():
		c.Key = "stuck|cap|" + task.Root(t.Id)
		c.Title = fmt.Sprintf("Request %s is held by its cap", task.Root(t.Id))
	case task.PlanWindow(t):
		plan := t.Attempts[len(t.Attempts)-1].Quota
		c.Key, c.Title = "stuck|plan|"+plan, "Work waits for the plan "+plan
	case t.NotBefore != nil && t.NotBefore.AsTime().After(now):
		why := cause(t.WaitingFor)
		c.Key, c.Title = "stuck|wait|"+why, "Work is postponed because of "+why
	default:
		c.Key, c.Title = "stuck|untaken|"+t.Contract, "No worker takes "+t.Contract
	}
	return c, true
}
