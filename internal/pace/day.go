package pace

// What cost time over a day, and which fixed rule says what would help.

import (
	"cmp"
	"slices"
	"time"

	"google.golang.org/protobuf/proto"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/story"
	"github.com/davecarr1024/denden/internal/task"
)

// Day is how far back Lost counts.
const Day = 24 * time.Hour

// Unasked is the cause of the time in which no request was open.
const Unasked Cause = "nothing was asked"

const (
	// leastLost is the least time that a cause is named for.
	leastLost = 10 * time.Minute
	// writerLost and planUnused are the least for which one more writer is
	// suggested.
	writerLost = 2 * time.Hour
	planUnused = 10
)

// Loss is the time that a cause cost.
type Loss struct {
	Cause Cause
	For   time.Duration
	// Requests counts those that lost time to it. It is zero for Unasked.
	Requests int
}

// Advice is the rule that says what would help, or "" if none holds.
type Advice string

// The rules.
const (
	OneMoreWriter Advice = "one more writer"
	Answer        Advice = "answer"
	AskForMore    Advice = "ask for something"
)

// Facts are what the rules go by, beside what was lost.
type Facts struct {
	// Unused is the percent of the writers' plan that will be left at its reset,
	// or zero if that is not known. It is asked for only if a rule needs it.
	Unused func() int32
	// Questions counts what waits for a person now, and Open the open requests.
	Questions, Open int
}

// Advise says which rule holds for the cause that cost the most.
func Advise(most Loss, facts Facts) Advice {
	switch {
	case most.Cause == Writer && most.For >= writerLost && facts.Unused() >= planUnused:
		return OneMoreWriter
	case most.Cause == You && facts.Questions > 0:
		return Answer
	case most.Cause == Unasked && facts.Open == 0:
		return AskForMore
	}
	return ""
}

// WriterPlan is the plan that the latest try to write or repair a change used,
// or "" if none of the requests had one.
func WriterPlan(requests []Request) string {
	var plan string
	var latest time.Time
	for _, r := range requests {
		writes := map[string]bool{}
		for _, t := range r.Tasks {
			writes[t.Id] = t.Contract == develop.WriteChange.Name || t.Contract == develop.FixChange.Name
		}
		for _, p := range r.Story {
			if p.Kind == story.Try && writes[p.Task] && p.Plan != "" && p.Began.AsTime().After(latest) {
				plan, latest = p.Plan, p.Began.AsTime()
			}
		}
	}
	return plan
}

// WithoutLooks returns the tasks as they were before each try that so far only
// looks whether something is over, so that the task goes on waiting for it. Such
// a try follows one that only looked, and takes no longer than a short wait.
func WithoutLooks(tasks []*taskv1.Task, now time.Time) []*taskv1.Task {
	made := slices.Clone(tasks)
	for i, t := range made {
		if !looks(t, now) {
			continue
		}
		before, _ := proto.Clone(t).(*taskv1.Task)
		before.State, before.Attempts = taskv1.State_STATE_READY, before.Attempts[:len(before.Attempts)-1]
		made[i] = before
	}
	return made
}

func looks(t *taskv1.Task, now time.Time) bool {
	n := len(t.Attempts)
	if t.State != taskv1.State_STATE_RUNNING || n < 2 {
		return false
	}
	// Only these wait for something that they look at.
	switch t.Contract {
	case publish.CheckChange.Name, publish.PublishChange.Name, publish.AssessChange.Name, publish.LandChange.Name:
	default:
		return false
	}
	last, before := t.Attempts[n-1], t.Attempts[n-2]
	return last.State == taskv1.AttemptState_ATTEMPT_STATE_ACTIVE && now.Sub(last.StartedAt.AsTime()) < shortWait &&
		story.OnlyLooked(before) && !before.QuotaLimited && before.PlanRetryAt == nil && before.Implementation == last.Implementation
}

// span is a time within the day. began is when it began, also before the day.
type span struct {
	from, to, began time.Time
	cause           Cause
}

// Lost counts the time that each cause cost in the day up to now, from the
// stories of the requests that were open at any time in it. A moment of a
// request is lost to a cause if no try of it was running then and a wait with
// that cause was open. Of several, the one that began first counts. The causes
// that cost ten minutes or more are returned, the one that cost the most first.
func Lost(requests []Request, now time.Time) []Loss {
	from := now.Add(-Day)
	within := func(began, ended time.Time) span {
		made := span{from: began, to: ended, began: began}
		if began.Before(from) {
			made.from = from
		}
		if ended.After(now) {
			made.to = now
		}
		return made
	}
	lost := map[Cause]Loss{}
	var asked []span
	for _, r := range requests {
		tasks := map[string]*taskv1.Task{}
		for _, t := range r.Tasks {
			tasks[t.Id] = t
		}
		var tries, waits []span
		for _, p := range r.Story {
			end := now
			if p.Ended != nil {
				end = p.Ended.AsTime()
			}
			switch p.Kind {
			case story.Request:
				began := from
				if p.Submitted != nil {
					began = p.Submitted.AsTime()
				}
				asked = append(asked, within(began, end))
			case story.Try:
				if p.Began != nil {
					tries = append(tries, within(p.Began.AsTime(), end))
				}
			case story.Wait:
				one := tasks[p.Task]
				if p.Began == nil || one == nil || p.Ended == nil && task.Final(one.State) {
					continue
				}
				wait := within(p.Began.AsTime(), end)
				var ok bool
				if wait.cause, ok = causeOf(p.Wait, one.Contract, end.Sub(wait.began)); ok {
					waits = append(waits, wait)
				}
			}
		}
		// Held time is lost to nothing, so it counts as a try does.
		for _, held := range r.Holds {
			to := held.To
			if to.IsZero() {
				to = now
			}
			if one := within(held.From, to); one.to.After(one.from) {
				tries = append(tries, one)
			}
		}
		count(lost, tries, waits)
	}
	// What no request covers was not asked for.
	slices.SortFunc(asked, func(a, b span) int { return a.from.Compare(b.from) })
	unasked, upTo := Day, from
	for _, s := range asked {
		if s.from.After(upTo) {
			upTo = s.from
		}
		if s.to.After(upTo) {
			unasked -= s.to.Sub(upTo)
			upTo = s.to
		}
	}
	lost[Unasked] = Loss{Cause: Unasked, For: unasked}
	var found []Loss
	for _, cause := range []Cause{You, Budget, Writer, Reviewer, Worker, Check, Landing, Outside, Unasked} {
		if one := lost[cause]; one.For >= leastLost {
			found = append(found, one)
		}
	}
	slices.SortStableFunc(found, func(a, b Loss) int { return cmp.Compare(b.For, a.For) })
	return found
}

// count adds what one request lost. It goes through the pieces between the
// times at which a try or a wait begins or ends.
func count(lost map[Cause]Loss, tries, waits []span) {
	var cuts []time.Time
	for _, s := range slices.Concat(tries, waits) {
		cuts = append(cuts, s.from, s.to)
	}
	slices.SortFunc(cuts, time.Time.Compare)
	counted := map[Cause]bool{}
	for i := 1; i < len(cuts); i++ {
		a, b := cuts[i-1], cuts[i]
		covers := func(s span) bool { return !s.from.After(a) && !s.to.Before(b) }
		if !b.After(a) || slices.ContainsFunc(tries, covers) {
			continue
		}
		var first *span
		for j := range waits {
			if covers(waits[j]) && (first == nil || waits[j].began.Before(first.began)) {
				first = &waits[j]
			}
		}
		if first == nil {
			continue
		}
		one := lost[first.cause]
		one.Cause, one.For = first.cause, one.For+b.Sub(a)
		if !counted[first.cause] {
			counted[first.cause] = true
			one.Requests++
		}
		lost[first.cause] = one
	}
}
