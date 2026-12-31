// Package pace says what holds the open requests back, and which cause comes
// first. It reads no database and no clock, and has no words for a page.
package pace

import (
	"cmp"
	"slices"
	"time"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/judge"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/review"
	"github.com/davecarr1024/denden/internal/story"
	"github.com/davecarr1024/denden/internal/task"
)

// Cause is what holds a request back.
type Cause string

// The causes.
const (
	You      Cause = "you"
	Budget   Cause = "a plan or money"
	Writer   Cause = "a writer"
	Reviewer Cause = "a reviewer"
	Worker   Cause = "another worker"
	Check    Cause = "the check"
	Landing  Cause = "the landing"
	Outside  Cause = "something outside"
)

// shortWait is how long a task may wait for a worker before that is a cause,
// since a worker looks for work every few seconds.
const shortWait = time.Minute

// Request is an open request.
type Request struct {
	ID string
	// Tasks are all of its tasks.
	Tasks []*taskv1.Task
	// Story is how it went so far. A request that runs needs none.
	Story []story.Part
	// Holds are the times for which it was held: no new step of it started.
	Holds []Span
}

// Span is a time for which a request was held. To is zero while it still is.
type Span struct{ From, To time.Time }

// onHold reports whether a request is held now.
func (r Request) onHold() bool {
	return slices.ContainsFunc(r.Holds, func(s Span) bool { return s.To.IsZero() })
}

// Held is a request that waits.
type Held struct {
	ID    string
	Since time.Time
	// GoesOn is when a wait for a plan or money ends, or zero if the task does
	// not know.
	GoesOn time.Time
}

// Wait is a cause and the requests that it holds, the longest waiting first.
type Wait struct {
	Cause    Cause
	Requests []Held
}

// Pace is what the open requests do.
type Pace struct {
	// Working counts the requests in which a task runs.
	Working int
	// OnHold counts the requests that are held, also those in which a task still
	// runs. They wait for nothing.
	OnHold int
	// Waits are the causes, the one that holds the most requests first, and of
	// two that hold as many the one that has waited longest.
	Waits []Wait
}

// Runs reports whether a task runs now: one whose lease has ended does not.
func Runs(tasks []*taskv1.Task, now time.Time) bool {
	return slices.ContainsFunc(tasks, func(t *taskv1.Task) bool {
		n := len(t.Attempts)
		return t.State == taskv1.State_STATE_RUNNING && n > 0 && t.Attempts[n-1].Deadline.AsTime().After(now)
	})
}

// Of says what holds the open requests back at a time.
func Of(requests []Request, now time.Time) Pace {
	var found Pace
	held := map[Cause][]Held{}
	for _, r := range requests {
		if r.onHold() {
			found.OnHold++
		}
		if Runs(r.Tasks, now) {
			found.Working++
			continue
		}
		if r.onHold() {
			continue
		}
		if cause, one, ok := waitOf(r, now); ok {
			held[cause] = append(held[cause], one)
		}
	}
	for _, cause := range []Cause{You, Budget, Writer, Reviewer, Worker, Check, Landing, Outside} {
		if of := held[cause]; len(of) > 0 {
			slices.SortStableFunc(of, func(a, b Held) int { return a.Since.Compare(b.Since) })
			found.Waits = append(found.Waits, Wait{Cause: cause, Requests: of})
		}
	}
	slices.SortStableFunc(found.Waits, func(a, b Wait) int {
		return cmp.Or(cmp.Compare(len(b.Requests), len(a.Requests)), a.Requests[0].Since.Compare(b.Requests[0].Since))
	})
	return found
}

// waitOf is the wait that holds a request: of its open ones that have a cause,
// the one that began first.
func waitOf(r Request, now time.Time) (Cause, Held, bool) {
	tasks := map[string]*taskv1.Task{}
	for _, t := range r.Tasks {
		tasks[t.Id] = t
	}
	var cause Cause
	held := Held{ID: r.ID}
	for _, p := range r.Story {
		one := tasks[p.Task]
		if p.Kind != story.Wait || p.Ended != nil || p.Began == nil || one == nil || task.Final(one.State) {
			continue
		}
		since := p.Began.AsTime()
		of, ok := causeOf(p.Wait, one.Contract, now.Sub(since))
		if !ok || cause != "" && !since.Before(held.Since) {
			continue
		}
		cause, held.Since, held.GoesOn = of, since, time.Time{}
		if of == Budget {
			held.GoesOn = goesOn(one, now)
		}
	}
	return cause, held, cause != ""
}

// causeOf is the cause of a wait of a task under a contract, if it has one. A
// wait for other tasks has none, because those have their own.
func causeOf(kind story.WaitKind, contract string, waited time.Duration) (Cause, bool) {
	switch kind {
	case story.ForPerson:
		return You, true
	case story.ForBudget:
		return Budget, true
	case story.ForWorker:
		if waited < shortWait {
			return "", false
		}
		switch contract {
		case develop.WriteChange.Name, develop.FixChange.Name:
			return Writer, true
		case review.SecondOpinion.Name, review.AvailableOpinion.Name, review.FindDefects.Name,
			review.FindSimplifications.Name, review.FindProjectDefects.Name, review.AvailableProjectDefects.Name,
			judge.JudgeChange.Name, judge.ExplainChange.Name:
			return Reviewer, true
		}
		return Worker, true
	case story.ForOutside:
		switch contract {
		case publish.CheckChange.Name:
			return Check, true
		case publish.AssessChange.Name, publish.LandChange.Name:
			return Landing, true
		}
		return Outside, true
	}
	return "", false
}

// goesOn is when a task that waits for a plan or money can go on, if it knows.
func goesOn(t *taskv1.Task, now time.Time) time.Time {
	var at time.Time
	switch {
	case task.PlanWindow(t):
		at = task.FirstPlanRetry(t)
	case t.NotBefore != nil:
		at = t.NotBefore.AsTime()
	}
	if !at.After(now) {
		return time.Time{}
	}
	return at
}
