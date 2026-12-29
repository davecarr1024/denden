package pages

import (
	"slices"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/task"
)

// stays is how long a task that has ended stays on the map.
const stays = time.Minute

// finishes reads from the records of a tree when its tasks ended.
type finishes struct {
	tree  *task.Tree
	found map[string]time.Time
}

// of is when a task ended, or the zero time if it has not, or if no time of
// that is recorded.
func (f finishes) of(id string) time.Time {
	at, ok := f.found[id]
	if !ok {
		at = f.read(f.tree.Task(id))
		f.found[id] = at
	}
	return at
}

// read takes a finish from the attempt that ended the task. A finish without
// one takes the latest recorded end among what caused it. A wait, an expired
// lease, or a handoff ends nothing by itself.
func (f finishes) read(t *taskv1.Task) time.Time {
	if !task.Final(t.GetState()) {
		return time.Time{}
	}
	var last *taskv1.Attempt
	if n := len(t.Attempts); n > 0 {
		last = t.Attempts[n-1]
	}
	switch {
	case t.State == taskv1.State_STATE_CANCELLED:
		// Only an attempt that the cancelling ended says when it was.
		if last.GetState() != taskv1.AttemptState_ATTEMPT_STATE_CANCELLED {
			return time.Time{}
		}
		return timeOf(last.EndedAt)
	case t.HandedOffTo != "":
		child := f.of(t.HandedOffTo)
		if child.IsZero() {
			return child
		}
		// The child may have ended before the work was handed to it.
		return latest(child, timeOf(last.GetEndedAt()))
	case last != nil:
		return timeOf(last.EndedAt)
	}
	// No attempt: it reused a view, or what it needs failed. Either may have
	// been so already when it was submitted.
	var causes []string
	if cause := t.Outcome.GetFailure().GetCause(); cause != "" {
		causes = []string{cause}
	} else {
		for _, b := range t.Bindings {
			causes = append(causes, task.Owner(t.Id)+"/"+b.From)
		}
	}
	at := timeOf(t.SubmittedAt)
	for _, id := range causes {
		cause := f.of(id)
		if cause.IsZero() {
			return cause
		}
		at = latest(at, cause)
	}
	return at
}

// timeOf is a recorded time, or the zero time if none is.
func timeOf(at *timestamppb.Timestamp) time.Time {
	if at == nil {
		return time.Time{}
	}
	return at.AsTime()
}

func latest(times ...time.Time) time.Time {
	return slices.MaxFunc(times, time.Time.Compare)
}

// showOnMap marks a task that the map draws: one that a worker is running while
// its lease holds, a question that waits for a person, and one that ended less
// than a minute before the tasks were read.
func (f finishes) showOnMap(n *node, readAt time.Time) {
	running := n.State == taskv1.State_STATE_RUNNING && len(n.Attempts) > 0 &&
		timeOf(n.Attempts[len(n.Attempts)-1].Deadline).After(readAt)
	n.OnMap = running || n.Sign.Look == "asks"
	if at := f.of(n.Id); !at.IsZero() && readAt.Sub(at) < stays {
		n.OnMap, n.Finished = true, timestamppb.New(at)
	}
}

// mayBeRecent reports whether a request that has ended may have changed within
// the time that the map shows. It may, if when it ended is not recorded.
func (f finishes) mayBeRecent(root string, readAt time.Time) bool {
	at := f.of(root)
	if at.IsZero() {
		return true
	}
	// A report of usage that arrives later changes the request too.
	for _, t := range f.tree.Tasks() {
		for _, a := range t.Attempts {
			at = latest(at, timeOf(a.EndedAt), timeOf(a.UsageReportedAt))
		}
	}
	return readAt.Sub(at) < stays
}
