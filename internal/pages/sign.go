package pages

import (
	"fmt"
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/show"
	"github.com/davecarr1024/denden/internal/task"
)

// sign is how a page shows where a task stands. Each comes from a recorded
// fact, and its words say the same as its look.
type sign struct {
	// Look is the style: lit, asks, dim, passed, succeeded, failed, or cancelled.
	Look string
	// Words say it in short, and Why gives the details.
	Words, Why string
	// At is a time that belongs to the details, and When is the word before it.
	When string
	At   *timestamppb.Timestamp
	// Marks are what else happened to the task, such as a retry.
	Marks []string
}

// untaken is the word for a task that a worker could take now.
const untaken = "ready"

// signOf decides the sign of a task among the others of its tree. Leases and
// delays are judged by the database's time when the tasks were read.
func signOf(tree *task.Tree, t *taskv1.Task, readAt time.Time) sign {
	s := stateSign(tree, t, readAt)
	if t.ReusedView != 0 {
		s.Marks = append(s.Marks, fmt.Sprintf("reused view %d", t.ReusedView))
	}
	if broken := brokenAttempts(t); broken > 0 {
		s.Marks = append(s.Marks, fmt.Sprintf("%d broken %s", broken, plural(broken, "attempt")))
	}
	return s
}

func stateSign(tree *task.Tree, t *taskv1.Task, readAt time.Time) sign {
	if t.Stalled {
		why := fmt.Sprintf("because only a server with version %d of %s can go on with it", t.ContractVersion, show.ShortName(t.Contract))
		if t.HandedOffTo != "" {
			why += ", although " + t.HandedOffTo + " took over and is done"
		}
		return sign{Look: "dim", Words: "held up", Why: why}
	}
	switch t.State {
	case taskv1.State_STATE_BLOCKED:
		if waits := unfinishedInputs(tree, t); len(waits) > 0 {
			return sign{Look: "dim", Words: "held up", Why: "because it needs the value of " + strings.Join(waits, ", ")}
		}
		return sign{Look: "dim", Words: "held up", Why: "everything it needs has ended, and no server has gone on with it; the reason is not known"}
	case taskv1.State_STATE_READY:
		return readySign(tree, t, readAt)
	case taskv1.State_STATE_RUNNING:
		return runningSign(tree, t, readAt)
	case taskv1.State_STATE_HANDED_OFF:
		return sign{Look: "passed", Words: "handed off", Why: "to " + t.HandedOffTo}
	case taskv1.State_STATE_SUCCEEDED:
		if t.HandedOffTo != "" {
			return sign{Look: "succeeded", Words: "succeeded", Why: "because " + t.HandedOffTo + " took over and is done"}
		}
		return sign{Look: "succeeded", Words: "succeeded", Why: "by " + show.FulfilledBy(t)}
	case taskv1.State_STATE_FAILED:
		return sign{Look: "failed", Words: "failed", Why: t.Outcome.GetFailure().GetExplanation()}
	case taskv1.State_STATE_CANCELLED:
		return sign{Look: "cancelled", Words: "cancelled", Why: t.Outcome.GetFailure().GetExplanation()}
	}
	return sign{Look: "dim", Words: show.StateName(t.State), Why: "this program does not know the state"}
}

func readySign(tree *task.Tree, t *taskv1.Task, readAt time.Time) sign {
	switch {
	case t.Human:
		return sign{Look: "asks", Words: "waits for you", Why: "to answer " + show.ShortName(t.Contract)}
	case task.PlanWindow(t):
		at := task.FirstPlanRetry(t)
		if at.IsZero() {
			return sign{Look: "dim", Words: "needs another plan", Why: show.State(t)}
		}
		if at.After(readAt) {
			return sign{Look: "dim", Words: "plan wait", Why: show.State(t)}
		}
	case t.NotBefore != nil && t.NotBefore.AsTime().After(readAt):
		return sign{Look: "dim", Words: "postponed", Why: "because of " + t.WaitingFor, When: "until", At: t.NotBefore}
	}
	if t.MonthlyHeldMicrodollars > 0 {
		return sign{Look: "dim", Words: "held up", Why: "held by the monthly budget"}
	}
	if price := t.UnaffordableMicrodollars; price > 0 && price > tree.Left() {
		return sign{Look: "dim", Words: "held up", Why: fmt.Sprintf(
			"because an attempt may cost %s, and %s is left of the cap", show.Dollars(price), show.Dollars(max(tree.Left(), 0)))}
	}
	if task.PlanWindow(t) {
		return sign{Look: "dim", Words: untaken, Why: show.State(t), When: "since", At: timestamppb.New(task.FirstPlanRetry(t))}
	}
	return sign{Look: "dim", Words: untaken, Why: "no worker has taken it; the reason is not known"}
}

func runningSign(tree *task.Tree, t *taskv1.Task, readAt time.Time) sign {
	last := t.Attempts[len(t.Attempts)-1]
	if !last.Deadline.AsTime().After(readAt) {
		return sign{Look: "dim", Words: "worker went silent", Why: "the lease of " + last.Worker + " has ended, which is not recorded yet"}
	}
	why := "by " + last.Implementation + " on " + last.Worker
	var children []string
	for _, other := range tree.Tasks() {
		if task.Owner(other.Id) == t.Id && !task.Final(other.State) {
			children = append(children, key(other.Id))
		}
	}
	if len(children) > 0 {
		why += "; unfinished below it: " + strings.Join(children, ", ")
	}
	return sign{Look: "lit", Words: "running", Why: why}
}

// unfinishedInputs names the siblings whose values a task still needs.
func unfinishedInputs(tree *task.Tree, t *taskv1.Task) []string {
	var waits []string
	seen := map[string]bool{}
	for _, b := range t.Bindings {
		if sibling := tree.Task(task.Owner(t.Id) + "/" + b.From); !seen[b.From] && sibling != nil && !task.Final(sibling.State) {
			waits = append(waits, b.From)
		}
		seen[b.From] = true
	}
	return waits
}

// brokenAttempts counts the attempts that broke and were followed by another. One
// that was postponed did not break.
func brokenAttempts(t *taskv1.Task) int {
	broken := 0
	for i, a := range t.Attempts {
		followed := i < len(t.Attempts)-1
		if followed && (a.State == taskv1.AttemptState_ATTEMPT_STATE_FAILED || a.State == taskv1.AttemptState_ATTEMPT_STATE_EXPIRED) {
			broken++
		}
	}
	return broken
}

func key(id string) string { return id[strings.LastIndex(id, "/")+1:] }

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}
