package pages

// What holds work back now is a section of the overview and of Bootstrap. It is
// whole in itself, its reading and words here and its template in pace.html.

import (
	"context"
	"fmt"
	"slices"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/pace"
	"github.com/davecarr1024/denden/internal/project"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/story"
	"github.com/davecarr1024/denden/internal/task"
	alignment "github.com/davecarr1024/denden/internal/upkeep"
)

const (
	// paceWait is how long this section may hold up the rest of the page.
	paceWait = time.Second
	// paceShown is how many requests of a cause have a link.
	paceShown = 5
)

var causeWords = map[pace.Cause]string{
	pace.You:      "you",
	pace.Budget:   "a plan's limit or money",
	pace.Writer:   "a free writer",
	pace.Reviewer: "a free reviewer",
	pace.Worker:   "another free worker",
	pace.Check:    "GitHub's check",
	pace.Landing:  "the landing",
	pace.Outside:  "something outside",
}

// paceSection is what the section shows: the first of these that is set, else
// Quiet.
type paceSection struct {
	// Unread says that what holds work back cannot be read.
	Unread bool
	// Stopped says that Denden is stopped, and Since when.
	Stopped bool
	Since   *timestamppb.Timestamp
	// Idle says that no request is open. Last is the one that ended last, and
	// Ended when it did.
	Idle  bool
	Last  *paceLink
	Ended *timestamppb.Timestamp

	Causes []paceCause
	Quiet  string

	// Lost is what cost time over the last day, which only Bootstrap says.
	Lost *lostPart
}

type paceLink struct{ ID, Name string }

type paceCause struct {
	Words string
	// GoesOn is when the first of its requests can go on, which Next says.
	Next   string
	GoesOn *timestamppb.Timestamp
	Links  []paceLink
	More   int
}

// pace reads the section, or nil while Den is updating, which the line above the
// page says already.
func (o *onceReader) pace(ctx context.Context, open []request) *paceSection {
	ctx, cancel := context.WithTimeout(ctx, paceWait)
	defer cancel()
	p := o.p
	if p.Updating != nil {
		if held, _, err := p.Updating(ctx); err == nil && held {
			return nil
		}
	}
	if p.Stopping != nil {
		stopped, since, err := p.Stopping(ctx)
		if err != nil {
			// The error itself may hold an address.
			p.log.ErrorContext(ctx, "whether work is stopped could not be read", "code", connect.CodeOf(err))
			return &paceSection{Unread: true}
		}
		if stopped {
			return &paceSection{Stopped: true, Since: wholeMinute(since)}
		}
	}
	open = slices.DeleteFunc(slices.Clone(open), func(r request) bool { return r.Root != nil && upkeep(r.Root.Task) })
	if len(open) == 0 {
		return o.lastEnded(ctx)
	}
	var now time.Time
	for _, r := range open {
		if r.ReadAt.After(now) {
			now = r.ReadAt
		}
	}
	holds, err := p.Holdings.read(ctx)
	if err != nil {
		p.log.ErrorContext(ctx, "which requests are held could not be read", "code", connect.CodeOf(err))
		return &paceSection{Unread: true}
	}
	asked := make([]pace.Request, 0, len(open))
	byID := map[string]*request{}
	for i, r := range open {
		byID[r.ID] = &open[i]
		one := pace.Request{ID: r.ID, Holds: holdSpans(holds[r.ID])}
		for _, n := range r.All {
			one.Tasks = append(one.Tasks, n.Task)
		}
		one.Tasks = pace.WithoutLooks(one.Tasks, now)
		if !pace.Runs(one.Tasks, now) {
			changes, err := o.history(ctx, r.ID)
			if err != nil {
				return &paceSection{Unread: true}
			}
			one.Story = story.Tell(one.Tasks, changes)
		}
		asked = append(asked, one)
	}
	return paceOf(pace.Of(asked, now), byID, now)
}

// paceNow is the section for a page that has not read the open requests.
func (o *onceReader) paceNow(ctx context.Context) *paceSection {
	ctx, cancel := context.WithTimeout(ctx, paceWait)
	defer cancel()
	listed, err := o.unfinished(ctx)
	if err != nil {
		o.p.log.ErrorContext(ctx, "the open requests could not be read", "code", connect.CodeOf(err))
		return &paceSection{Unread: true}
	}
	var open []request
	for _, root := range listed.Tasks {
		if task.Final(root.State) || upkeep(root) {
			continue
		}
		r, ok := o.request(ctx, root, listed.ReadAt.AsTime())
		if !ok {
			return &paceSection{Unread: true}
		}
		open = append(open, r)
	}
	return o.pace(ctx, open)
}

// paceOf puts what holds the requests back into words.
func paceOf(found pace.Pace, byID map[string]*request, now time.Time) *paceSection {
	made := &paceSection{}
	for _, wait := range found.Waits {
		count := len(wait.Requests)
		longest := waited(now.Sub(wait.Requests[0].Since))
		cause := paceCause{Words: fmt.Sprintf("1 request waits for %s, for %s", causeWords[wait.Cause], longest)}
		next := ", and can go on at"
		if count > 1 {
			cause.Words = fmt.Sprintf("%d requests wait for %s, the longest for %s", count, causeWords[wait.Cause], longest)
			next = ", the first can go on at"
		}
		var first time.Time
		for i, held := range wait.Requests {
			if !held.GoesOn.IsZero() && (first.IsZero() || held.GoesOn.Before(first)) {
				first = held.GoesOn
			}
			if i < paceShown {
				cause.Links = append(cause.Links, paceLink{ID: held.ID, Name: byID[held.ID].name()})
			}
		}
		if !first.IsZero() {
			cause.Next, cause.GoesOn = next, wholeMinute(first)
		}
		cause.More = count - len(cause.Links)
		made.Causes = append(made.Causes, cause)
	}
	switch {
	case found.OnHold == 1 && len(byID) == 1:
		made.Quiet = "Only held requests are open: 1 request is held."
	case found.OnHold > 1 && found.OnHold == len(byID):
		made.Quiet = fmt.Sprintf("Only held requests are open: %d requests are held.", found.OnHold)
	case found.Working == 0:
		made.Quiet = "No request is at work right now, and none has a wait to name."
	case found.Working == 1:
		made.Quiet = "Nothing holds work back. 1 request is at work."
	default:
		made.Quiet = fmt.Sprintf("Nothing holds work back. %d requests are at work.", found.Working)
	}
	return made
}

// upkeep reports whether a request only keeps Denden's own records, or asks whether
// its design still holds or the pieces of its plan are there. Denden starts these by
// itself again and again, so they do not mean that anything was asked.
func upkeep(root *taskv1.Task) bool {
	return slices.Contains([]string{project.ReconcileDocuments.Name, project.RecordHelp.Name, publish.KeepLessons.Name,
		alignment.ReviewAlignment.Name, alignment.CheckPieces.Name}, root.Contract)
}

// lastEnded says that nothing is asked, and which request ended last.
func (o *onceReader) lastEnded(ctx context.Context) *paceSection {
	listed, err := o.ended(ctx)
	if err != nil {
		o.p.log.ErrorContext(ctx, "the last request could not be read", "code", connect.CodeOf(err))
		return &paceSection{Unread: true}
	}
	made := &paceSection{Idle: true}
	asked := slices.DeleteFunc(slices.Clone(listed.Tasks), upkeep)
	for _, root := range asked[:min(1, len(asked))] {
		changes, err := o.history(ctx, root.Id)
		if err != nil {
			return &paceSection{Unread: true}
		}
		for _, change := range changes {
			if change.Task == root.Id && task.Final(change.To) {
				made.Ended = wholeMinute(change.At.AsTime())
			}
		}
		made.Last = &paceLink{ID: root.Id, Name: lineOf(root).Name}
		if r, ok := o.request(ctx, root, listed.ReadAt.AsTime()); ok {
			made.Last.Name = r.name()
		}
	}
	return made
}

// wholeMinute is a time without its seconds, so that the page does not change at
// each reading.
func wholeMinute(at time.Time) *timestamppb.Timestamp {
	return timestamppb.New(at.Truncate(time.Minute))
}

// waited says in whole minutes how long a wait has lasted.
func waited(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "under 1 min"
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	}
	return fmt.Sprintf("%d h %d min", int(d.Hours()), int(d.Minutes())%60)
}
