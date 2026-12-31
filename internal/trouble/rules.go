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
	// their phone is told. Every other case is listed only.
	Phone bool
}

// signIn is in what a task waits for when a sign-in no longer works.
const signIn = "login works"

// repairPrefix names a request that a card started in words of Denden's own. It is not
// the name of one from the box, which says that a person worded it.
const repairPrefix = "fix-"

// owners reports whether a request was started in Den, in its box or by a button of
// a card. What is asked on GitHub is answered there, to whoever asked.
func owners(id string) bool {
	return strings.HasPrefix(id, "wish-") || strings.HasPrefix(id, repairPrefix)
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

// Find returns what is wrong with some tasks now. Ended holds when the requests of
// EndedWithout ended. Several tasks can wait for the same thing, and each is a case
// with that key. While Denden is stopped, nothing is expected to move.
func Find(tasks []*taskv1.Task, ended map[string]time.Time, now time.Time, stopped bool) []Case {
	var cases []Case
	troubled := map[string]int{} // How often each cause came up.
	latest := map[string]string{}
	// The implementations that run now, and those that have run each contract.
	busy, served := map[string]bool{}, map[string][]string{}
	for _, t := range tasks {
		for _, a := range t.Attempts {
			served[kind(t)] = append(served[kind(t)], a.Implementation)
			if a.State == taskv1.AttemptState_ATTEMPT_STATE_ACTIVE {
				busy[a.Implementation] = true
			}
			if a.EndedAt != nil && now.Sub(a.EndedAt.AsTime()) < recent && brokeOrHandedBack(a) {
				why := cause(a.Explanation)
				troubled[why]++
				latest[why] = max(latest[why], t.Id)
			}
		}
	}
	for _, t := range tasks {
		if why, ok := endedWithout(t); ok {
			if at, ok := ended[t.Id]; ok && now.Sub(at) < recent {
				cases = append(cases, Case{Key: "ended|" + t.Id, Title: fmt.Sprintf("Request %s ended without a result: %s", t.Id, why), Task: t.Id, Phone: owners(t.Id)})
			}
		}
		if !stopped && t.State == taskv1.State_STATE_READY && !t.Human && !checking(t, now) {
			// Work that waits its turn behind a busy worker is not stuck.
			behind := slices.ContainsFunc(served[kind(t)], func(name string) bool { return busy[name] })
			if c := stuck(t, now); !behind || !strings.HasPrefix(c.Key, untaken) {
				cases = append(cases, c)
			}
		}
	}
	for why, times := range troubled {
		if times > 1 {
			cases = append(cases, Case{Key: "twice|" + why, Title: "The same trouble twice in a day: " + why, Task: latest[why]})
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

// untaken starts the key of a task that could run, and that no worker takes.
const untaken = "stuck|untaken|"

// stuck says what a ready task waits for. One key stands for everything that waits
// for the same thing.
func stuck(t *taskv1.Task, now time.Time) Case {
	c := Case{Task: t.Id, Waits: true}
	switch {
	case t.MonthlyHeldMicrodollars > 0:
		c.Key, c.Title, c.Phone = "stuck|month", "Work is held by the monthly budget", true
	case t.UnaffordableMicrodollars > 0:
		c.Key = "stuck|cap|" + task.Root(t.Id)
		c.Title = fmt.Sprintf("Request %s is held by its cap", task.Root(t.Id))
		c.Phone = owners(t.Id)
	// A refused sign-in can be a routed task's plan wait too, and only the owner
	// repairs it, so it is looked at first.
	case t.NotBefore != nil && t.NotBefore.AsTime().After(now) && strings.Contains(t.WaitingFor, signIn):
		why := cause(t.WaitingFor)
		c.Key, c.Title, c.Phone = "stuck|wait|"+why, "Work is postponed because of "+why, true
	case task.PlanWindow(t):
		plan := t.Attempts[len(t.Attempts)-1].Quota
		c.Key, c.Title = "stuck|plan|"+plan, "Work waits for the plan "+plan
	case t.NotBefore != nil && t.NotBefore.AsTime().After(now):
		why := cause(t.WaitingFor)
		c.Key, c.Title = "stuck|wait|"+why, "Work is postponed because of "+why // Limits and other services pass.
	default:
		c.Key, c.Title, c.Phone = untaken+t.Contract, "No worker takes "+t.Contract, true
	}
	return c
}
