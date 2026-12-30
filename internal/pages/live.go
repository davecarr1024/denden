package pages

import (
	"strconv"
	"time"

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
