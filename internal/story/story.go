// Package story puts together how a request went, from its tasks and their
// transitions. It reads and stores nothing, and copies no text of a person or a
// model: the ID of a task and the number of a try find them.
package story

import (
	"slices"
	"strings"

	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/task"
)

// Kind is what a part of a story is.
type Kind string

// The kinds of parts.
const (
	Request  Kind = "request"
	Task     Kind = "task"
	Try      Kind = "try"
	Wait     Kind = "wait"
	Question Kind = "question"
)

// WaitKind is what a wait was for.
type WaitKind string

// The kinds of waits, each in words that follow "waited for".
const (
	ForTasks   WaitKind = "other tasks"
	ForWorker  WaitKind = "a worker"
	ForOutside WaitKind = "a time or something outside"
	ForBudget  WaitKind = "a plan or money"
	ForPerson  WaitKind = "a person"
)

// Part is one part of how a request went. What is not recorded is nil, empty or
// zero.
type Part struct {
	Kind Kind

	// Parent is the index in the list of the part that this one belongs to, or -1
	// for the request.
	Parent int
	Task   string

	// Submitted, Ready (when it could begin), Began and Ended are nil if they are
	// not recorded. What still goes on has no Ended.
	Submitted, Ready, Began, Ended *timestamppb.Timestamp

	// By is who did it: the worker, the person, or a reused view. How is how it
	// ended, such as "succeeded" or "postponed". A wait has none.
	By, How string

	// Reason is why a task failed or was cancelled.
	Reason taskv1.Reason

	// Wait is what a wait was for, and Looks how often it was looked whether it
	// was over, if anybody did.
	Wait  WaitKind
	Looks int

	// The following are of a try.
	Number               int32
	Implementation, Plan string
	Models               []string
	Usage                *taskv1.Usage

	// Origin is where the request came from.
	Origin *taskv1.Origin
}

// times are those of a task that only its transitions record.
type times struct{ ready, ended *timestamppb.Timestamp }

type teller struct {
	parts    []Part
	tasks    []*taskv1.Task
	recorded map[string]times
}

// Tell puts together the story of one request from all of its tasks, each owner
// before its children, as List returns them, and its transitions in order, as
// History returns them. The parts are in the order in which they began.
func Tell(tasks []*taskv1.Task, transitions []*taskv1.Transition) []Part {
	t := &teller{tasks: tasks, recorded: map[string]times{}}
	state := map[string]taskv1.State{}
	for _, one := range tasks {
		state[one.Id] = one.State
	}
	for _, change := range transitions {
		at := t.recorded[change.Task]
		if change.To == taskv1.State_STATE_READY && at.ready == nil {
			at.ready = change.At
		}
		if task.Final(change.To) && change.To == state[change.Task] {
			at.ended = change.At
		}
		t.recorded[change.Task] = at
	}
	index := map[string]int{}
	for _, one := range tasks {
		owner, ok := index[task.Owner(one.Id)]
		if !ok {
			owner = -1
		}
		index[one.Id] = t.tell(one, owner)
	}
	return ordered(t.parts)
}

func (t *teller) add(p Part) int {
	t.parts = append(t.parts, p)
	return len(t.parts) - 1
}

// tell adds the parts of one task, and returns the index of the one that its
// children belong to.
func (t *teller) tell(one *taskv1.Task, owner int) int {
	at := t.recorded[one.Id]
	whole := Part{
		Kind: Task, Parent: owner, Task: one.Id,
		Submitted: one.SubmittedAt, Ready: at.ready, Ended: at.ended,
		Reason: one.Outcome.GetFailure().GetReason(),
	}
	if task.Final(one.State) {
		whole.How = word(one.State.String(), "STATE_")
	}
	if n := len(one.Attempts); n > 0 {
		whole.Began, whole.By = one.Attempts[0].StartedAt, one.Attempts[n-1].Worker
	} else if one.ReusedView != 0 {
		whole.By = "a reused view"
	}
	if one.Human {
		whole.Kind = Question
	}
	if owner >= 0 {
		id := t.add(whole)
		t.within(one, id)
		return id
	}
	request := whole
	request.Kind, request.Origin = Request, one.Origin
	id := t.add(request)
	of := id
	if one.Human { // A request that is itself a question has both.
		whole.Parent = id
		of = t.add(whole)
	}
	t.within(one, of)
	return id
}

// within adds the tries and waits of a task, which belong to the part at id.
func (t *teller) within(one *taskv1.Task, id int) {
	at := t.recorded[one.Id]
	wait := func(kind WaitKind, from, to *timestamppb.Timestamp) {
		if from != nil && (to == nil || !to.AsTime().Equal(from.AsTime())) {
			t.add(Part{Kind: Wait, Parent: id, Task: one.Id, Wait: kind, Began: from, Ended: to})
		}
	}
	// A task with bindings waits for their values before it can begin.
	if until := first(at.ready, at.ended); len(one.Bindings) > 0 && (until != nil || one.State == taskv1.State_STATE_BLOCKED) {
		wait(ForTasks, one.SubmittedAt, until)
	}
	// free is since when nothing has been done, and looked the wait that is being
	// looked at, if the last attempt only did that.
	free, looked := at.ready, -1
	var last *taskv1.Attempt
	for _, a := range one.Attempts {
		look := OnlyLooked(a)
		if look && looked >= 0 && last.Implementation == a.Implementation && last.Explanation == a.Explanation {
			t.parts[looked].Looks++
			free, last = a.EndedAt, a
			continue
		}
		if looked >= 0 {
			t.parts[looked].Ended = a.StartedAt
			looked = -1
		} else if a.StartedAt != nil {
			wait(t.waitFor(one, last, free), free, a.StartedAt)
		}
		switch {
		case look:
			looked = t.add(Part{Kind: Wait, Parent: id, Task: one.Id, Wait: t.waitFor(one, a, a.EndedAt), Looks: 1, Began: a.StartedAt})
		case !one.Human: // The one attempt of a person is the answer.
			t.add(try(one, a, id))
		}
		free, last = a.EndedAt, a
	}
	if looked >= 0 {
		t.parts[looked].Ended = at.ended
		return
	}
	kind := t.waitFor(one, last, free)
	switch {
	case one.HandedOffTo != "":
		if at.ended != nil || !task.Final(one.State) {
			wait(ForTasks, free, at.ended)
		}
	case task.Final(one.State):
		if free != nil && at.ended != nil && at.ended.AsTime().After(free.AsTime()) {
			if one.Outcome.GetFailure().GetReason() == taskv1.Reason_REASON_BUDGET_EXHAUSTED {
				kind = ForBudget
			}
			wait(kind, free, at.ended)
		}
	case one.State == taskv1.State_STATE_READY:
		if one.MonthlyHeldMicrodollars > 0 || one.UnaffordableMicrodollars > 0 || task.PlanWindow(one) {
			kind = ForBudget
		}
		wait(kind, free, nil)
	}
}

// waitFor says what a task waited for after an attempt, or before its first.
func (t *teller) waitFor(one *taskv1.Task, after *taskv1.Attempt, since *timestamppb.Timestamp) WaitKind {
	switch {
	case one.Human:
		return ForPerson
	case after == nil || after.State != taskv1.AttemptState_ATTEMPT_STATE_POSTPONED:
		return ForWorker
	case after.QuotaLimited || after.PlanRetryAt != nil:
		return ForBudget
	case since != nil && slices.ContainsFunc(t.tasks, func(child *taskv1.Task) bool {
		ended := t.recorded[child.Id].ended
		return task.Owner(child.Id) == one.Id && child.SubmittedAt != nil && !child.SubmittedAt.AsTime().After(since.AsTime()) &&
			(!task.Final(child.State) || ended != nil && ended.AsTime().After(since.AsTime()))
	}):
		return ForTasks
	}
	return ForOutside
}

// OnlyLooked reports whether an attempt did no more than find that the task has
// to wait: no model or plan had a part in it.
func OnlyLooked(a *taskv1.Attempt) bool {
	return a.State == taskv1.AttemptState_ATTEMPT_STATE_POSTPONED &&
		a.Quota == "" && a.Usage == nil && len(a.Models) == 0 && a.ReservedMicrodollars == 0
}

func try(one *taskv1.Task, a *taskv1.Attempt, parent int) Part {
	p := Part{
		Kind: Try, Parent: parent, Task: one.Id, Began: a.StartedAt, Ended: a.EndedAt, By: a.Worker,
		Number: a.Number, Implementation: a.Implementation, Plan: a.Quota, Models: slices.Clone(a.Models), Usage: a.Usage,
	}
	if a.State != taskv1.AttemptState_ATTEMPT_STATE_ACTIVE {
		p.How = word(a.State.String(), "ATTEMPT_STATE_")
	}
	return p
}

func word(name, prefix string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimPrefix(name, prefix), "_", " "))
}

func first(recorded ...*timestamppb.Timestamp) *timestamppb.Timestamp {
	for _, at := range recorded {
		if at != nil {
			return at
		}
	}
	return nil
}

// start is when a part began, as far as that is recorded. A question began when
// it was asked, not when it was answered.
func start(p Part) *timestamppb.Timestamp {
	if p.Kind == Question {
		return first(p.Ready, p.Submitted, p.Began)
	}
	return first(p.Began, p.Ready, p.Submitted)
}

// ordered leaves the request first, sorts the other parts by when they began,
// those without any time last, and keeps the parents right.
func ordered(parts []Part) []Part {
	order := make([]int, len(parts))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order[min(1, len(order)):], func(i, j int) int {
		a, b := start(parts[i]), start(parts[j])
		switch {
		case a != nil && b != nil:
			return a.AsTime().Compare(b.AsTime())
		case a != nil:
			return -1
		case b != nil:
			return 1
		}
		return 0
	})
	moved := make([]int, len(parts))
	for to, from := range order {
		moved[from] = to
	}
	sorted := make([]Part, len(parts))
	for to, from := range order {
		sorted[to] = parts[from]
		if parent := sorted[to].Parent; parent >= 0 {
			sorted[to].Parent = moved[parent]
		}
	}
	return sorted
}
