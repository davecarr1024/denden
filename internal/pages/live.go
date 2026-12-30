package pages

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"time"

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/task"
)

// liveFor is how long a request stays on the map after it ended.
const liveFor = time.Minute

// mostTasks is how many tasks the map draws in each request, so that one with
// very many does not crowd out the rest.
const mostTasks = 40

// keepLive decides which tasks the map shows. A request is shown whole while it
// goes on, and for less than liveFor after it ended, by the database's clock,
// with one age for all of it. Of a request with more than mostTasks, those that
// wait for a person come first, then those that run, then those that wait or are
// blocked, and then the rest, each in the order of submission.
func (r *request) keepLive() {
	if r.Ended {
		at, _ := r.end()
		age := r.ReadAt.Sub(at)
		if at.IsZero() || age >= liveFor {
			return
		}
		r.Age = strconv.Itoa(int(max(age, 0) / time.Second))
	}
	first := slices.Clone(r.All)
	slices.SortStableFunc(first, func(a, b *node) int { return cmp.Compare(urgency(a), urgency(b)) })
	drawn := min(len(first), mostTasks)
	for _, n := range first[:drawn] {
		n.Visible, n.Age = true, r.Age
	}
	r.LeftOutTasks = len(first) - drawn
	r.Live = drawn > 0
	r.findAwaited()
}

// urgency orders tasks by how much they need to be seen.
func urgency(n *node) int {
	switch n.Sign.Look {
	case "asks":
		return 0
	case "lit":
		return 1
	case "dim": // What is still to be done.
		return 2
	}
	return 3
}

// findAwaited finds what a request that goes on waits for if nothing of it runs:
// a question, or else a task that waits for more than the values of others that
// are not done.
func (r *request) findAwaited() {
	if r.Ended || r.Running > 0 {
		return
	}
	var awaited []*node
	for _, n := range r.All {
		if n.Sign.Look == "asks" || n.Sign.Look == "dim" && !n.Behind {
			awaited = append(awaited, n)
		}
	}
	slices.SortStableFunc(awaited, func(a, b *node) int { return cmp.Compare(urgency(a), urgency(b)) })
	if len(awaited) > 0 {
		r.Awaited, r.AlsoAwaited = awaited[0], len(awaited)-1
	}
}

// outOfBudget says that a task failed for want of budget.
func outOfBudget(n *node) bool {
	return n.State == taskv1.State_STATE_FAILED && n.Outcome.GetFailure().GetReason() == taskv1.Reason_REASON_BUDGET_EXHAUSTED
}

// timeEnds finds in the history what the tasks of an ended request do not say
// about when it ended: when one that failed for want of budget did, or one that
// was cancelled while it waited. One that is given up because its cap is used up
// has no attempt that ended then. The history is read only if the end of the
// request depends on such a task. It returns false if it was needed and could
// not be read.
func (p pages) timeEnds(ctx context.Context, r *request) bool {
	if !r.Ended {
		return true
	}
	_, undated := r.end()
	if len(undated) == 0 {
		return true
	}
	changes, read := p.transitions(ctx, r.ID)
	for _, change := range changes {
		if n := undated[change.Task]; n != nil && change.To == n.State {
			n.RecordedAt = change.At.AsTime()
		}
	}
	return read
}

// fallsShort says whether a request that ended within a window may be missing
// from a full list of those that ended last. Those not in the list changed before
// any that is, so the last one that has a time of its finish says how far back
// the list reaches. If none has one, it may be missing.
func fallsShort(done []request, window time.Duration) bool {
	for _, r := range slices.Backward(done) {
		if at, _ := r.end(); !at.IsZero() {
			return r.ReadAt.Sub(at) < window
		}
	}
	return true
}

// transitions reads the history of a request for the map, which still shows the
// rest if it cannot. It returns false then.
func (p pages) transitions(ctx context.Context, root string) ([]*taskv1.Transition, bool) {
	history, err := p.Tasks.History(ctx, connect.NewRequest(&taskv1.HistoryRequest{Root: root}))
	if err != nil {
		// The error itself may hold an address.
		p.log.ErrorContext(ctx, "a history could not be read", "code", connect.CodeOf(err))
		return nil, false
	}
	return history.Msg.Transitions, true
}

// end returns when a request that is in a final state finished, as far as that
// is recorded. It is the zero time if it is not. It also returns those tasks
// that the answer depends on and that only the history can date.
func (r *request) end() (time.Time, map[string]*node) {
	nodes := map[string]*node{}
	undated := map[string]*node{}
	for _, n := range r.All {
		nodes[n.Id] = n
	}
	known := map[string]time.Time{}
	var end func(id string) time.Time
	end = func(id string) (at time.Time) {
		if found, ok := known[id]; ok {
			return found
		}
		defer func() { known[id] = at }()
		n := nodes[id]
		var last *taskv1.Attempt
		if len(n.Attempts) > 0 {
			last = n.Attempts[len(n.Attempts)-1]
		}
		switch {
		case n.State == taskv1.State_STATE_CANCELLED:
			// One that was cancelled while it waited has no time of its own, and
			// earlier attempts did not end it. Zero if the history did not say.
			at = n.RecordedAt
			if last.GetState() == taskv1.AttemptState_ATTEMPT_STATE_CANCELLED && last.EndedAt != nil {
				at = last.EndedAt.AsTime()
			}
		case outOfBudget(n):
			// Zero if the history did not say. Its attempts did not end it.
			at = n.RecordedAt
		case n.HandedOffTo != "":
			at = end(n.HandedOffTo)
		case last != nil:
			if last.EndedAt != nil {
				at = last.EndedAt.AsTime()
			}
		default:
			// It never ran: it ended when it was submitted, or later, when what it
			// waited for did.
			if n.SubmittedAt != nil {
				at = n.SubmittedAt.AsTime()
			}
			cause := n.Outcome.GetFailure().GetCause()
			for _, b := range n.Bindings {
				source := task.Owner(n.Id) + "/" + b.From
				if cause != "" && cause != source {
					continue
				}
				if other := end(source); other.After(at) {
					at = other
				}
			}
		}
		if at.IsZero() && (n.State == taskv1.State_STATE_CANCELLED || outOfBudget(n)) {
			undated[id] = n
		}
		return at
	}
	return end(r.ID), undated
}
