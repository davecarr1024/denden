package pages

import (
	"slices"
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/pace"
	"github.com/davecarr1024/denden/internal/story"
	"github.com/davecarr1024/denden/internal/task"
)

// longWait is the most that a step may wait without its line saying so.
const longWait = time.Minute

// implementationWords names the implementations that a person knows by name.
var implementationWords = map[string]string{"github": "GitHub", "knowledge": "Knowledge"}

// wentStep is the line of one step in "How it went".
type wentStep struct {
	Task, Words, By string
	Tries           int

	// Took is how long its tries took, and Running how long one has run so far.
	Took, Running string

	// Waited says each long wait, Ended how it ended if not well, and Said what
	// a person answered.
	Waited      []string
	Ended, Said string
}

type went struct {
	// Result says what came of the request, or what runs now.
	Result string
	// Repair is what is left to repair, or nil.
	Repair *leftToRepair
	Steps  []wentStep

	// LeftOut counts the steps that only plan or hand on.
	LeftOut int
}

// howItWent makes the lines of a request from its story. The map gives no
// transitions, and its lines leave out what only they record.
func howItWent(r request, transitions []*taskv1.Transition, holds []pace.Span) *went {
	nodes := map[string]*node{}
	var tasks []*taskv1.Task
	for _, n := range r.All {
		nodes[n.Id] = n
		tasks = append(tasks, n.Task)
	}
	parts := story.Tell(tasks, transitions)
	within := map[string][]story.Part{}
	for _, p := range parts {
		if p.Kind == story.Try || p.Kind == story.Wait {
			within[p.Task] = append(within[p.Task], p)
		}
	}
	made := &went{Result: r.result(), Repair: r.toRepair()}
	seen := map[string]bool{}
	for _, p := range parts {
		n := nodes[p.Task]
		if p.Kind == story.Try || p.Kind == story.Wait || seen[p.Task] {
			continue // A request that is a question has two parts, and one line.
		}
		seen[p.Task] = true
		line := wentStep{Task: p.Task, Words: n.Name, By: p.By}
		// A person is named. A worker's ID tells nobody anything, so a program
		// is named by what it is, if there are words for that.
		if !n.Human && len(n.Attempts) > 0 {
			line.By = implementationWords[n.Attempts[len(n.Attempts)-1].Implementation]
		}
		var took time.Duration
		var models []string
		var handedOn, worked, looked, timed bool
		var onHold time.Duration
		onHoldOpen := false
		waited := map[story.WaitKind]time.Duration{}
		var kinds []story.WaitKind
		open := map[story.WaitKind]bool{}
		for _, part := range within[p.Task] {
			if part.Kind == story.Try {
				line.Tries++
				n.Tries = line.Tries
				for _, a := range n.Attempts {
					if a.Number == part.Number {
						n.tried = append(n.tried, a)
					}
				}
				handedOn = handedOn || part.How == "handed off"
				worked = worked || len(part.Models) > 0 || part.Usage != nil
				for _, model := range part.Models {
					if !slices.Contains(models, model) {
						models = append(models, model)
					}
				}
				if d, ok := between(part.Began, part.Ended); ok {
					took, timed = took+d, true
				} else if d, ok := between(part.Began, timestamppb.New(r.ReadAt)); ok && part.How == "" {
					line.Running = soFar(d)
				}
				continue
			}
			looked = looked || part.Looks > 0
			if handedOn {
				continue // What it waits for then is what took over.
			}
			// Only transitions say whether a task that has ended was what was
			// waited for, so without them this may be said of the wrong thing.
			if transitions == nil && part.Wait == story.ForOutside &&
				slices.ContainsFunc(n.Children, func(c *node) bool { return task.Final(c.State) }) {
				continue
			}
			end := part.Ended
			if end == nil && !task.Final(n.State) { // It still goes on.
				end, open[part.Wait] = timestamppb.New(r.ReadAt), true
			}
			if d, ok := between(part.Began, end); ok {
				// What was held did not wait for a worker.
				if part.Wait == story.ForWorker {
					held, still := heldWithin(holds, part.Began.AsTime(), end.AsTime())
					d, onHold, onHoldOpen = d-held, onHold+held, onHoldOpen || still
				}
				if !slices.Contains(kinds, part.Wait) {
					kinds = append(kinds, part.Wait)
				}
				waited[part.Wait] += d
			}
		}
		failed := p.How == "failed" && p.Reason != taskv1.Reason_REASON_DEPENDENCY_FAILED
		switch {
		case handedOn && !worked:
			made.LeftOut++
			continue
		case n.Human && (p.Ready != nil || p.Began != nil || n.State == taskv1.State_STATE_READY):
		case line.Tries > 0 || looked || failed:
		default:
			continue // It has done nothing.
		}
		if len(models) > 0 {
			line.By = strings.Join(models, ", ")
		}
		if timed {
			line.Took = duration(took)
		}
		for _, kind := range kinds {
			if d := waited[kind]; d > longWait {
				said := duration(d)
				if open[kind] {
					said = soFar(d)
				}
				line.Waited = append(line.Waited, said+" for "+string(kind))
			}
		}
		if onHold > longWait {
			said := duration(onHold)
			if onHoldOpen {
				said = soFar(onHold)
			}
			line.Waited = append(line.Waited, said+" on hold")
		}
		if p.How == "failed" || p.How == "cancelled" {
			line.Ended = p.How
			if p.Reason != taskv1.Reason_REASON_UNSPECIFIED && p.Reason != taskv1.Reason_REASON_CANCELLED {
				line.Ended += ": " + reasonWords(p.Reason)
			}
		}
		if n.Answered {
			line.By = "" // Its name says who answered, and what.
		} else if n.Human {
			line.Said = answered(n.Task)
		}
		made.Steps = append(made.Steps, line)
	}
	return made
}

// heldWithin is how much of a span a request was held, and whether it still is
// at the end of the span.
func heldWithin(holds []pace.Span, from, to time.Time) (held time.Duration, still bool) {
	for _, h := range holds {
		began, ended := h.From, h.To
		if ended.IsZero() {
			ended = to
		}
		if began.Before(from) {
			began = from
		}
		if ended.After(to) {
			ended = to
		}
		if ended.After(began) {
			held, still = held+ended.Sub(began), still || h.To.IsZero()
		}
	}
	return held, still
}

// answered is what a person answered, if that is recorded.
func answered(t *taskv1.Task) string {
	q, ok := questionOf(t)
	if !ok || q.Said == "" {
		return ""
	}
	// Of what is kept from a reader, nothing tells which option was chosen.
	for _, option := range q.Brief.GetOptions() {
		if option.Key == authority.Hidden {
			return authority.Hidden
		}
	}
	return q.Said
}

// between is how long it was from a start to an end, if both are recorded and in
// that order.
func between(start, end *timestamppb.Timestamp) (time.Duration, bool) {
	if start == nil || end == nil {
		return 0, false
	}
	d := end.AsTime().Sub(start.AsTime())
	return d, d >= 0
}

// soFar says how long something has gone on that still does, in whole minutes,
// so that an open page is not drawn anew at every reading.
func soFar(d time.Duration) string {
	if d < time.Minute {
		return "under 1m"
	}
	return duration(d.Truncate(time.Minute))
}

func duration(d time.Duration) string {
	if d = d.Round(time.Second); d == 0 {
		return "under 1s"
	}
	return d.String()
}
