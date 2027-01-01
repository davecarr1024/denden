package pages

// When no request is on the map, the world says below "Nothing running." why, so
// that idle never looks like stuck: what ended last, why nothing follows, and what
// Denden chose itself. All are read from what is recorded, and nothing is guessed.

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	denden "github.com/davecarr1024/denden"
	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	planv1 "github.com/davecarr1024/denden/gen/denden/plan/v1"
	planningv1 "github.com/davecarr1024/denden/gen/denden/planning/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/approval"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/build"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/planning"
	"github.com/davecarr1024/denden/internal/plans"
	"github.com/davecarr1024/denden/internal/plans/readingage"
	"github.com/davecarr1024/denden/internal/show"
	"github.com/davecarr1024/denden/internal/task"
)

const (
	// chosenDay is the time in which Denden starts only so many changes of its own.
	chosenDay = 24 * time.Hour
	// chosenWaiting is how many changes that Denden chose may wait for a person
	// before it chooses nothing more, and chosenSpare how many choices beyond the
	// daily changes it may make in a day. The desk has the same numbers.
	chosenWaiting, chosenSpare = 3, 1
	// usedUntil is how the table of the plans ends the row of a window that is
	// used up.
	usedUntil = ", used up until then"
)

// whyNothing is what the world says below "Nothing running.".
type whyNothing struct {
	// Last is the request that ended last, or nil if that cannot be told.
	Last *lastDone
	// Of the reasons why nothing follows, at most one is set.
	Stopped, StopUnread bool
	Since               *timestamppb.Timestamp
	Used                *show.PlanRow
	// PlansUnread says that whether a plan is used up cannot be read, so that no
	// later reason is given.
	PlansUnread bool
	// Chosen is what Denden chose itself, or nil if that is not said.
	Chosen *chosenPart
	// Box says that whoever asked can send a request from the box.
	Box bool
}

// lastDone is an ended request, what came of it, and how long ago it ended.
type lastDone struct{ ID, Name, Came, Ago string }

// chosenPart is what Denden started of its own accord.
type chosenPart struct {
	// Started counts its changes of the last 24 hours.
	Started int
	// Ago is how long ago the last choice was made, or "" if none is recorded,
	// and Picked what came of it, or "" if that cannot be read.
	Ago, Picked string
	// Waiting counts its changes that, by leftWaiting, still wait for a person, if
	// they are so many that it chooses nothing more. Newer says that some of them
	// are newer than the last choice, so that it was not told of them. Without
	// such a count, Next is when it may start the next one, if it has reached a
	// limit of the day.
	Waiting int
	Newer   bool
	Next    *timestamppb.Timestamp
	// Unsaid says that when it may choose again is not told: Denden is or may be
	// stopped, a plan of the writers is used up, or it cannot be read how many of
	// its changes wait.
	Unsaid bool
	// Short says that, by plans.Short, its own work waits for the model plans.
	Short bool
}

// whyIdle reads why nothing runs. done are the ended requests that the map has
// read, so the choices of next work are the only further list of tasks.
func (p pages) whyIdle(ctx context.Context, done []request) *whyNothing {
	ctx, cancel := context.WithTimeout(ctx, paceWait)
	defer cancel()
	// As the box itself: a proposal is about the commit that the server was built
	// from, and a reader can send nothing.
	why := &whyNothing{Last: lastOfDone(done), Box: build.Commit() != build.Unknown && !authority.Reader(ctx)}
	short := p.whyNoMore(ctx, why)
	if daily := approval.Daily(denden.Project); daily > 0 {
		why.Chosen = p.chose(ctx, daily)
	}
	if why.Chosen != nil {
		why.Chosen.Short = short
	}
	if why.Chosen != nil && (why.Stopped || why.StopUnread || why.Used != nil) {
		why.Chosen.Unsaid = true
	}
	return why
}

// lastOfDone is the request that ended last. It is nil if one of them has no
// recorded end, because that one may be the last.
func lastOfDone(done []request) *lastDone {
	var last *request
	var ended time.Time
	for i := range done {
		r := &done[i]
		if !r.Ended || upkeep(r.Root.Task) {
			continue
		}
		at, _ := r.end()
		if at.IsZero() {
			return nil
		}
		if at.After(ended) {
			last, ended = r, at
		}
	}
	if last == nil {
		return nil
	}
	return &lastDone{ID: last.ID, Name: last.name(), Came: cameTo(last.Root.Task), Ago: waited(last.ReadAt.Sub(ended))}
}

// whyNoMore sets the first reason that holds why nothing follows. Nothing is open,
// or the map would show it, so the last reason is that nobody has asked. If it
// cannot be read whether Denden is stopped, no reason is given. short is what
// plans.Short says of the readings, and false if they were not read.
func (p pages) whyNoMore(ctx context.Context, why *whyNothing) (short bool) {
	if p.Stopping == nil {
		why.Used, short, why.PlansUnread = p.usedUp(ctx)
		return short
	}
	stopped, since, err := p.Stopping(ctx)
	switch {
	case err != nil:
		// The error itself may hold an address.
		p.log.ErrorContext(ctx, "whether work is stopped could not be read", "code", connect.CodeOf(err))
		why.StopUnread = true
	case stopped:
		why.Stopped, why.Since = true, wholeMinute(since)
	default:
		why.Used, short, why.PlansUnread = p.usedUp(ctx)
	}
	return short
}

// usedUp is the window of a plan that keeps the writers from work, as the table
// of the plans shows it, or nil. The writers draw on Claude's plan, and may be
// routed to Codex's, so neither is said to be used up while a recent reading of
// the other has room. short is what plans.Short says of the same readings, and
// unread says that they cannot be read.
func (p pages) usedUp(ctx context.Context) (window *show.PlanRow, short, unread bool) {
	response, err := p.Plans.ListReadings(ctx, connect.NewRequest(&planv1.ListReadingsRequest{}))
	if err != nil {
		p.log.ErrorContext(ctx, "the plans' readings could not be read", "code", connect.CodeOf(err))
		return nil, false, true
	}
	short = plans.Short(response.Msg)
	rows := show.Plans(response.Msg)
	recent := map[string]bool{}
	// Of each plan, the used-up window that resets last, and when it does.
	used, resets := map[string]show.PlanRow{}, map[string]time.Time{}
	for _, r := range response.Msg.Readings {
		recent[r.Plan] = response.Msg.ReadAt.AsTime().Sub(r.ReadAt.AsTime()) <= readingage.Limit
		for _, row := range rows {
			if row.Plan != r.Plan || !strings.HasSuffix(row.Resets, usedUntil) {
				continue
			}
			for _, w := range r.Windows {
				if at := w.ResetsAt.AsTime(); w.Name == row.Window && at.After(resets[r.Plan]) {
					row.Resets = strings.TrimSuffix(row.Resets, usedUntil)
					used[r.Plan], resets[r.Plan] = row, at
				}
			}
		}
	}
	const claude, codex = "claude-plan", "codex-plan"
	first, claudeUsed := used[claude]
	other, codexUsed := used[codex]
	switch {
	case !claudeUsed || !codexUsed && recent[codex]:
		return nil, short, false
	case codexUsed && resets[codex].Before(resets[claude]):
		return &other, short, false
	}
	return &first, short, false
}

// chose reads the latest choices of next work and the changes that came of them,
// or nil if they cannot be read. daily is how many changes Denden may start in a
// day.
func (p pages) chose(ctx context.Context, daily int) *chosenPart {
	listed, err := p.list(ctx, &taskv1.ListRequest{Roots: true, LastChangedFirst: true, Limit: recurringListed, IdPrefix: choicePrefix})
	if err != nil {
		p.log.ErrorContext(ctx, "the choices of next work could not be read", "code", connect.CodeOf(err))
		return nil
	}
	now := listed.ReadAt.AsTime()
	var last *taskv1.Task
	var changes []*taskv1.Task
	// When the changes and the choices of the last day were asked for.
	var started, choices []time.Time
	for _, t := range listed.Tasks {
		at := t.SubmittedAt.AsTime()
		today := now.Sub(at) < chosenDay
		switch {
		case !strings.HasPrefix(t.Id, choicePrefix):
		case t.Contract == planning.ChooseNext.Name:
			if last == nil || at.After(last.SubmittedAt.AsTime()) {
				last = t
			}
			if today {
				choices = append(choices, at)
			}
		case t.Contract == develop.DevelopChange.Name && strings.HasSuffix(t.Id, choiceChange):
			changes = append(changes, t)
			if today {
				started = append(started, at)
			}
		}
	}
	made := &chosenPart{Started: len(started)}
	if last != nil {
		made.Ago, made.Picked = waited(now.Sub(last.SubmittedAt.AsTime())), picked(last)
	}
	waiting, newer, unsure := leftWaiting(changes, last)
	if waiting >= chosenWaiting {
		made.Waiting, made.Newer = waiting, newer > 0
		return made
	}
	// Those that cannot be told may be enough to stop it.
	made.Unsaid = waiting+unsure >= chosenWaiting
	next := freeAgain(started, daily)
	if at := freeAgain(choices, daily+chosenSpare); at.After(next) {
		next = at
	}
	if !next.IsZero() {
		made.Next = wholeMinute(next)
	}
	return made
}

// freeAgain is when fewer than limit of these times will be within a day, or zero
// if fewer are now. All of them are within the day that has passed.
func freeAgain(times []time.Time, limit int) time.Time {
	if len(times) < limit {
		return time.Time{}
	}
	slices.SortFunc(times, func(a, b time.Time) int { return b.Compare(a) })
	return times[limit-1].Add(chosenDay)
}

// picked says what came of a choice, or "" if that cannot be read.
func picked(t *taskv1.Task) string {
	choice := &planningv1.Choice{}
	switch {
	case !task.Final(t.State):
		return "has not ended"
	case t.State != taskv1.State_STATE_SUCCEEDED:
		return "ended without picking anything"
	case t.Outcome.GetValue().UnmarshalTo(choice) != nil:
		return ""
	case choice.Change == nil:
		return "found nothing to do"
	}
	return "picked something"
}

// leftWaiting counts the changes that were left for a person and, by the records,
// still wait: the last choice was told that their pull request is open, or they
// are newer than that choice, which newer counts. unsure counts the older ones
// left for a person of which that cannot be told, because what the choice was
// told cannot be read.
func leftWaiting(changes []*taskv1.Task, last *taskv1.Task) (count, newer, unsure int) {
	told := &planningv1.ChooseNextRequest{}
	unread := last != nil && last.GetInput().UnmarshalTo(told) != nil ||
		slices.Contains(told.Record.GetOpen(), authority.Hidden)
	for _, t := range changes {
		end := &changev1.Developed{}
		if t.State != taskv1.State_STATE_SUCCEEDED || t.Outcome.GetValue().UnmarshalTo(end) != nil ||
			end.GetPullRequest() == nil || end.GetLanding().GetCommit() != "" {
			continue
		}
		pull := fmt.Sprintf("#%d,", end.GetPullRequest().Number)
		switch {
		case t.SubmittedAt.AsTime().After(last.GetSubmittedAt().AsTime()):
			count++
			newer++
		case slices.ContainsFunc(told.Record.GetOpen(), func(open string) bool { return strings.HasPrefix(open, pull) }):
			count++
		case unread:
			unsure++
		}
	}
	return count, newer, unsure
}
