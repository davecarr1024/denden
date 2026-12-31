package pages

// Below what holds work back now, Bootstrap says what cost time over the last
// day, what would help, and how long a change took to reach main.
// internal/pace counts what cost time, and pace.html shows it all.

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"connectrpc.com/connect"

	planv1 "github.com/davecarr1024/denden/gen/denden/plan/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/pace"
	"github.com/davecarr1024/denden/internal/plans"
	"github.com/davecarr1024/denden/internal/plans/readingage"
	"github.com/davecarr1024/denden/internal/story"
	"github.com/davecarr1024/denden/internal/task"
)

const (
	// lostReads is how many ended requests one view of the page reads at most,
	// and lostListed how many it lists.
	lostReads  = 10
	lostListed = 1000
	// fewestTimed is the fewest changes of which a middle is said.
	fewestTimed = 3
	// notAllRead is said of a day that is not whole if no number says more.
	notAllRead = "Not all of the last 24 hours is read yet"
)

// lostCache keeps the ended requests that were read, whose stories do not
// change, and the section of the latest day that was whole.
type lostCache struct {
	// Held only while the fields are used, so views that come together may read
	// the same request.
	mu   sync.Mutex
	kept map[string]lostKept
	// whole was read in the minute at. recorded says that it was made with the
	// whole record of who helped.
	whole    *lostPart
	at       time.Time
	recorded bool
}

// section returns what was kept of the minute, or nil.
func (c *lostCache) section(at time.Time, recorded bool) *lostPart {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.at.Equal(at) || c.recorded != recorded {
		return nil
	}
	return c.whole
}

// keepSection keeps a section, which nothing changes afterwards.
func (c *lostCache) keepSection(at time.Time, recorded bool, whole *lostPart) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at, c.recorded, c.whole = at, recorded, whole
}

// lostKept is what is kept of an ended request. latest is its latest transition.
type lostKept struct {
	request pace.Request
	latest  time.Time
}

func (c *lostCache) get(id string) (lostKept, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	kept, ok := c.kept[id]
	return kept, ok
}

func (c *lostCache) keep(id string, kept lostKept) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.kept[id] = kept
}

// drop forgets what changed last before the day.
func (c *lostCache) drop(from time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	maps.DeleteFunc(c.kept, func(_ string, kept lostKept) bool { return kept.latest.Before(from) })
}

// lostPart is what the section says of the last day.
type lostPart struct {
	// Lines are the causes, the one that cost the most first.
	Lines []string
	// Partial says how much of the day is not read, without a full stop, or is ""
	// if all of it is.
	Partial string
	// Advice stands beside the first line, with the numbers that it rests on.
	Advice    pace.Advice
	Unused    int32
	Questions string
	// Unasked is how long nothing was asked, or "" if that is not said, and Ask
	// whether to suggest asking for something.
	Unasked string
	Ask     bool
	// Took says how long a change took, or is "" if not all is read.
	Took string
}

// Unsure reports whether the times only may be too low, as nothing of the day is
// known not to be read.
func (p *lostPart) Unsure() bool { return p.Partial == notAllRead }

// lost reads the requests that were open in the last day, and says what cost
// time. recorded says that the whole record of who helped is read.
func (o *onceReader) lost(ctx context.Context, recorded bool) *lostPart {
	ctx, cancel := context.WithTimeout(ctx, paceWait)
	defer cancel()
	unread := &lostPart{Partial: notAllRead}
	open, err := o.unfinished(ctx)
	if err != nil {
		return unread
	}
	// What was kept in this minute says the same, as its times are whole minutes.
	// A reader gets nothing that was kept.
	reader := authority.Reader(ctx)
	if !reader {
		if whole := o.p.ends.section(open.ReadAt.AsTime().Truncate(time.Minute), recorded); whole != nil {
			return whole
		}
	}
	holds, err := o.p.Holdings.read(ctx)
	if err != nil {
		o.p.log.ErrorContext(ctx, "which requests are held could not be read", "code", connect.CodeOf(err))
		return unread
	}
	// Asked after the open ones, so that it has every request that ended meanwhile.
	ended, err := o.p.list(ctx, &taskv1.ListRequest{Roots: true, Progress: taskv1.Progress_PROGRESS_ENDED, LastChangedFirst: true, Limit: lostListed})
	if err != nil {
		o.p.log.ErrorContext(ctx, "the ended requests could not be read", "code", connect.CodeOf(err))
		return unread
	}
	// In whole minutes, so that the page does not change at each reading.
	now := ended.ReadAt.AsTime().Truncate(time.Minute)
	requests, done, missing, short, complete := o.endedDay(ctx, ended.Tasks, now.Add(-pace.Day))
	over := requests // The open ones are added to requests below.
	var questions, unfinished int
	for _, root := range open.Tasks {
		if task.Final(root.State) || done[root.Id] || upkeep(root) {
			continue
		}
		unfinished++
		r, ok := o.request(ctx, root, open.ReadAt.AsTime())
		changes, err := o.history(ctx, root.Id)
		if !ok || err != nil {
			complete = false
			missing++
			continue
		}
		one := pace.Request{ID: root.Id}
		for _, n := range r.All {
			one.Tasks = append(one.Tasks, n.Task)
			// A question of a held request is no reason to suggest an answer.
			if _, held := currentHold(holds[root.Id]); !held && n.Human && n.State == taskv1.State_STATE_READY {
				questions++
			}
		}
		one.Tasks = pace.WithoutLooks(one.Tasks, open.ReadAt.AsTime())
		one.Story = story.Tell(one.Tasks, changes)
		requests = append(requests, one)
	}
	made := &lostPart{}
	if !complete {
		made.Partial = unreadOf(missing, short)
	}
	// The time in which nothing was asked is of the day and not of requests, so
	// it is not one of the causes.
	var causes []pace.Loss
	var unasked pace.Loss
	for i := range requests {
		requests[i].Holds = holdSpans(holds[requests[i].ID])
	}
	for _, loss := range pace.Lost(requests, now) {
		if loss.Cause == pace.Unasked {
			unasked = loss
			continue
		}
		causes = append(causes, loss)
		made.Lines = append(made.Lines, lostLine(loss))
	}
	if !complete { // What is not read may have been asked for at any time.
		return made
	}
	facts := pace.Facts{Questions: questions, Open: unfinished, Unused: func() int32 {
		made.Unused = o.unused(ctx, pace.WriterPlan(requests))
		return made.Unused
	}}
	if unasked.For > 0 {
		made.Unasked = waited(unasked.For)
		made.Ask = pace.Advise(unasked, facts) == pace.AskForMore
	}
	if len(causes) > 0 {
		made.Advice = pace.Advise(causes[0], facts)
	}
	made.Questions = "1 question waits for you"
	if questions != 1 {
		made.Questions = fmt.Sprintf("%d questions wait for you", questions)
	}
	// Last, so that the histories it reads leave the advice its time.
	if recorded {
		made.Took = o.changeTime(ctx, ended.Tasks, over, now.Add(-pace.Day))
	}
	if !reader {
		o.p.ends.keepSection(now, recorded, made)
	}
	return made
}

// unreadOf says how much of a day is not read. short says that the list is full
// and does not reach back over the day, and missing counts the requests of the
// day that are known not to be read.
func unreadOf(missing int, short bool) string {
	switch {
	case short:
		return fmt.Sprintf("More than %d requests ended in the last 24 hours, and not all are read", lostListed)
	case missing == 1:
		return "1 request of the last 24 hours is not read yet"
	case missing > 1:
		return fmt.Sprintf("%d requests of the last 24 hours are not read yet", missing)
	}
	return notAllRead
}

// changedSince reports whether the times on a request's own task show that it
// changed since from. One that did may show none.
func changedSince(root *taskv1.Task, from time.Time) bool {
	return !root.SubmittedAt.AsTime().Before(from) ||
		slices.ContainsFunc(root.Attempts, func(a *taskv1.Attempt) bool { return !a.EndedAt.AsTime().Before(from) })
}

// lostLine says what a cause cost, added up over the requests that lost time to
// it, and with several also the mean for one, to the nearest minute.
func lostLine(loss pace.Loss) string {
	line := fmt.Sprintf("%s: %s in %d %s", causeWords[loss.Cause], waited(loss.For), loss.Requests, plural(loss.Requests, "request"))
	if loss.Requests < 2 {
		return line
	}
	mean := (loss.For / time.Duration(loss.Requests)).Round(time.Minute)
	if mean < time.Minute {
		return line + ", under 1 min each"
	}
	return line + ", about " + waited(mean) + " each"
}

// about says a time as a rough one. "under 1 min" is one already.
func about(d time.Duration) string {
	if d < time.Minute {
		return waited(d)
	}
	return "about " + waited(d)
}

// changeTime says the middle of how long the changes took that landed since
// from, from their requests to main, and how that divides at the end of the
// request. over are the ended requests of the day. A request may have ended
// before it and landed in it: its end is read from its history, of at most
// lostReads such requests that this view has not read yet, and without every end
// the time is not divided.
func (o *onceReader) changeTime(ctx context.Context, listed []*taskv1.Task, over []pace.Request, from time.Time) string {
	type timed struct {
		id                string
		submitted, landed time.Time
	}
	var changes []timed
	var whole []time.Duration
	for _, root := range listed {
		if root.Contract != develop.DevelopChange.Name {
			continue
		}
		// The record holds only changes of this project.
		landed, ok := o.p.help.named(root.Id)
		submitted := root.SubmittedAt.AsTime()
		if !ok || landed.at.Before(from) || root.SubmittedAt == nil || landed.at.Before(submitted) {
			continue
		}
		whole = append(whole, landed.at.Sub(submitted))
		changes = append(changes, timed{root.Id, submitted, landed.at})
	}
	if len(whole) < fewestTimed {
		return fmt.Sprintf("Changes that landed from their requests in the last 24 hours: %d, too few to say how long one takes.", len(whole))
	}
	ends := map[string]time.Time{}
	for _, r := range over {
		ends[r.ID] = r.Story[0].Ended.AsTime()
	}
	var asked, waiting []time.Duration
	reads := 0
	for _, one := range changes {
		end, ok := ends[one.id]
		if !ok {
			if _, read := o.histories[one.id]; read || reads < lostReads {
				if !read {
					reads++
				}
				// One that cannot be read has no transitions, and so no end.
				transitions, _ := o.history(ctx, one.id)
				for _, change := range transitions {
					if change.Task == one.id && task.Final(change.To) {
						end, ok = change.At.AsTime(), true
					}
				}
			}
		}
		if !ok {
			continue
		}
		// A request that landed its change ends after that.
		if end.After(one.landed) {
			end = one.landed
		}
		asked = append(asked, end.Sub(one.submitted))
		waiting = append(waiting, one.landed.Sub(end))
	}
	said := fmt.Sprintf("Typically %s from request to main (%d changes)", waited(middleOf(whole)), len(whole))
	if len(asked) < len(whole) {
		return said + ". How that divides is not said, as not every end of a request is read."
	}
	return said + fmt.Sprintf(": %s until the request ended, and %s from then until main.", about(middleOf(asked)), about(middleOf(waiting)))
}

// endedDay returns the ended requests that changed since from, as far as they
// are kept or can be read now, which of the listed ones have ended, how many of
// the day are known not to be read, whether the list is full and does not reach
// back to from, and whether these are all of the day.
func (o *onceReader) endedDay(ctx context.Context, listed []*taskv1.Task, from time.Time) (requests []pace.Request, done map[string]bool, missing int, short, complete bool) {
	done = map[string]bool{}
	// Requests are listed by their latest change, so all up to the last one that
	// shows a change in the day are of the day, also those of upkeep.
	last := -1
	for i, root := range listed {
		if task.Final(root.State) {
			done[root.Id] = true
		}
		if changedSince(root, from) {
			last = i
		}
	}
	o.p.ends.drop(from)
	// Past a full list there may be more of the day.
	complete, reached := true, len(listed) < lostListed
	reads := 0
	if !reached {
		// The history of its last request says whether it reaches back.
		reads++
		if kept, ok := o.readEnded(ctx, listed[len(listed)-1]); ok {
			reached = kept.latest.Before(from)
			short = !reached
		}
	}
	for i, root := range listed {
		if !done[root.Id] || upkeep(root) {
			continue
		}
		kept, ok := o.p.ends.get(root.Id)
		if !ok {
			if reads == lostReads {
				complete = false
				if i <= last {
					missing++
				}
				continue
			}
			reads++
			if kept, ok = o.readEnded(ctx, root); !ok {
				complete = false
				missing++
				continue
			}
		}
		// A request has no transition after its latest one, so those behind this
		// one in the list changed before the day too.
		if kept.latest.Before(from) {
			reached = true
			break
		}
		// Nothing is kept from what a reader gets, which lacks its texts.
		if !authority.Reader(ctx) {
			o.p.ends.keep(root.Id, kept)
		}
		requests = append(requests, kept.request)
	}
	return requests, done, missing, short, complete && reached
}

// readEnded reads an ended request, and keeps of its tasks only what counting
// needs. One whose end is not recorded counts as not read.
func (o *onceReader) readEnded(ctx context.Context, root *taskv1.Task) (lostKept, bool) {
	r, ok := o.request(ctx, root, time.Time{})
	changes, err := o.history(ctx, root.Id)
	if !ok || err != nil {
		return lostKept{}, false
	}
	var tasks []*taskv1.Task
	for _, n := range r.All {
		tasks = append(tasks, n.Task)
	}
	kept := lostKept{request: pace.Request{ID: root.Id, Story: story.Tell(tasks, changes)}}
	for _, t := range tasks {
		kept.request.Tasks = append(kept.request.Tasks, &taskv1.Task{Id: t.Id, Contract: t.Contract, State: t.State})
	}
	for _, change := range changes {
		if at := change.At.AsTime(); task.Root(change.Task) == root.Id && at.After(kept.latest) {
			kept.latest = at
		}
	}
	return kept, kept.request.Story[0].Ended != nil
}

// unused is the percent of a plan that will be left when the first of its
// windows resets with the least, or zero if a recent reading does not say.
func (o *onceReader) unused(ctx context.Context, plan string) int32 {
	response, err := o.p.Plans.ListReadings(ctx, connect.NewRequest(&planv1.ListReadingsRequest{}))
	if err != nil {
		o.p.log.ErrorContext(ctx, "the plans' readings could not be read", "code", connect.CodeOf(err))
		return 0
	}
	now := response.Msg.ReadAt.AsTime()
	for _, r := range response.Msg.Readings {
		if r.Plan != plan || len(r.Windows) == 0 || now.Sub(r.ReadAt.AsTime()) > readingage.Limit {
			continue
		}
		least := r.StopPercent
		for _, w := range r.Windows {
			left, known := plans.AtReset(w, r.StopPercent, r.ReadAt.AsTime(), now)
			if !known {
				return 0
			}
			least = min(least, left)
		}
		return least
	}
	return 0
}
