package pages

import (
	"context"
	"slices"
	"strconv"
	"time"

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/task"
)

// liveFor is how long a finished task stays on the map.
const liveFor = time.Minute

// keepLive decides which tasks the map shows: those at work, those that wait for
// a person, and those that finished less than liveFor before they were read, by
// the database's clock.
func (r *request) keepLive() {
	ends := r.ends()
	for _, n := range r.All {
		switch {
		case n.Sign.Look == "lit" || n.Sign.Look == "asks":
			n.Visible = true
		case task.Final(n.State):
			at := ends(n.Id)
			if age := r.ReadAt.Sub(at); !at.IsZero() && age < liveFor {
				n.Visible, n.Age = true, strconv.Itoa(int(max(age, 0)/time.Second))
			}
		}
		r.Live = r.Live || n.Visible
	}
}

// outOfBudget says that a task failed for want of budget.
func outOfBudget(n *node) bool {
	return n.State == taskv1.State_STATE_FAILED && n.Outcome.GetFailure().GetReason() == taskv1.Reason_REASON_BUDGET_EXHAUSTED
}

// timeFailures finds when the tasks of a request that failed for want of budget
// did so. One that is given up because its cap is used up has no attempt that
// ended then, so only the history says. It is read only if there is such a task.
// It returns false if the history was needed and could not be read.
func (p pages) timeFailures(ctx context.Context, r *request) bool {
	failed := map[string]*node{}
	for _, n := range r.All {
		if outOfBudget(n) {
			failed[n.Id] = n
		}
	}
	if len(failed) == 0 {
		return true
	}
	changes, read := p.transitions(ctx, r.ID)
	for _, change := range changes {
		if n := failed[change.Task]; n != nil && change.To == taskv1.State_STATE_FAILED {
			n.FailedAt = change.At.AsTime()
		}
	}
	return read
}

// fallsShort says whether a request that ended within liveFor may be missing from
// a full list of those that ended last, and whether what it took to tell could be
// read. Those not in the list changed before any that is, so the last one that
// has a time of its finish says how far back the list reaches. One cancelled
// while it waited has none. If that is so of all of them, the history of the last
// says when it was cancelled.
func (p pages) fallsShort(ctx context.Context, done []request) (short, read bool) {
	for _, r := range slices.Backward(done) {
		if at := r.ends()(r.ID); !at.IsZero() {
			return r.ReadAt.Sub(at) < liveFor, true
		}
	}
	last := done[len(done)-1]
	changes, read := p.transitions(ctx, last.ID)
	for _, change := range slices.Backward(changes) {
		if change.Task == last.ID {
			return last.ReadAt.Sub(change.At.AsTime()) < liveFor, true
		}
	}
	return true, read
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

// ends returns when each task of a request that is in a final state finished, as
// far as that is recorded. It is the zero time if it is not.
func (r *request) ends() func(id string) time.Time {
	nodes := map[string]*node{}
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
			// earlier attempts did not end it.
			if last.GetState() == taskv1.AttemptState_ATTEMPT_STATE_CANCELLED && last.EndedAt != nil {
				at = last.EndedAt.AsTime()
			}
		case outOfBudget(n):
			// Zero if the history did not say. Its attempts did not end it.
			at = n.FailedAt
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
		return at
	}
	return end
}
