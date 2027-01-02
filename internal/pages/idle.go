package pages

// When no request is on the map, the world says below "Nothing running." why, so
// that idle never looks like stuck: what ended last, why nothing follows, and what
// Denden chose itself. All are read from what is recorded, and nothing is guessed.

import (
	"context"
	"errors"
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
	// chosenDay is the time of which the changes that Denden started are counted.
	chosenDay = 24 * time.Hour
	// usedUntil is how the table of the plans ends the row of a window that is
	// used up.
	usedUntil = ", used up until then"
	// foundNothing is what came of a choice that succeeded without a change.
	foundNothing = "found nothing to do"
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
	// were left after the last choice, so that it was not told that they waited.
	Waiting int
	Newer   bool
	// Unsaid says that when it may choose again is not told: Denden is or may be
	// stopped, a plan of the writers is used up, or it cannot be read how many of
	// its changes wait.
	Unsaid bool
	// Short says that, by plans.Holds, its own work waits for the model plans.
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
	listed := p.whyNoMore(ctx, why)
	if approval.Daily(denden.Project) > 0 {
		why.Chosen = p.chose(ctx, listed)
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
// cannot be read whether Denden is stopped, no reason is given. listed are the
// readings of the plans, or nil if they were not read.
func (p pages) whyNoMore(ctx context.Context, why *whyNothing) (listed *planv1.ListReadingsResponse) {
	if p.Stopping == nil {
		why.Used, listed, why.PlansUnread = p.usedUp(ctx)
		return listed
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
		why.Used, listed, why.PlansUnread = p.usedUp(ctx)
	}
	return listed
}

// usedUp is the window of a plan that keeps the writers from work, as the table
// of the plans shows it, or nil. The writers draw on Claude's plan, and may be
// routed to Codex's, so neither is said to be used up while a recent reading of
// the other has room. listed are the readings, and unread says that they cannot
// be read.
func (p pages) usedUp(ctx context.Context) (window *show.PlanRow, listed *planv1.ListReadingsResponse, unread bool) {
	response, err := p.Plans.ListReadings(ctx, connect.NewRequest(&planv1.ListReadingsRequest{}))
	if err != nil {
		p.log.ErrorContext(ctx, "the plans' readings could not be read", "code", connect.CodeOf(err))
		return nil, nil, true
	}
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
		return nil, response.Msg, false
	case codexUsed && resets[codex].Before(resets[claude]):
		return &other, response.Msg, false
	}
	return &first, response.Msg, false
}

// ownWork is what the latest records say of what Denden chose.
type ownWork struct {
	now     time.Time
	last    *taskv1.Task // The latest choice, or nil.
	changes []*taskv1.Task
	// started counts the changes of the last 24 hours.
	started int
}

// ownRecords reads the latest choices of next work and the changes that came of them.
func (p pages) ownRecords(ctx context.Context) (own ownWork, err error) {
	listed, err := p.list(ctx, &taskv1.ListRequest{Roots: true, LastChangedFirst: true, Limit: recurringListed, IdPrefix: choicePrefix})
	if err != nil {
		return own, err
	}
	own.now = listed.ReadAt.AsTime()
	for _, t := range listed.Tasks {
		at := t.SubmittedAt.AsTime()
		switch {
		case !strings.HasPrefix(t.Id, choicePrefix):
		case t.Contract == planning.ChooseNext.Name:
			if own.last == nil || at.After(own.last.SubmittedAt.AsTime()) {
				own.last = t
			}
		case t.Contract == develop.DevelopChange.Name && strings.HasSuffix(t.Id, choiceChange):
			own.changes = append(own.changes, t)
			if own.now.Sub(at) < chosenDay {
				own.started++
			}
		}
	}
	return own, nil
}

// chose says what Denden chose itself, or nil if that cannot be read. listed are the
// readings of the plans, by which plans.Holds says what holds the next choice back.
func (p pages) chose(ctx context.Context, listed *planv1.ListReadingsResponse) *chosenPart {
	own, err := p.ownRecords(ctx)
	if err != nil {
		p.log.ErrorContext(ctx, "the choices of next work could not be read", "code", connect.CodeOf(err))
		return nil
	}
	made := &chosenPart{Started: own.started}
	if own.last != nil {
		made.Ago, made.Picked = waited(own.now.Sub(own.last.SubmittedAt.AsTime())), picked(own.last)
	}
	waiting, newer, unsure := leftWaiting(own.changes, own.last)
	switch plans.Holds(listed, plans.Going{Waiting: waiting}) {
	case plans.HeldByWaiting:
		made.Waiting, made.Newer = waiting, newer > 0
	case plans.HeldByPlan:
		made.Short = true
	}
	// Those that cannot be told may be enough to stop it.
	made.Unsaid = made.Waiting == 0 && waiting+unsure >= plans.MaxWaiting
	return made
}

// HeldBack says, by the records, what holds Denden back from choosing, or "" if nothing
// does, it is stopped, or the project does not let it plan. It goes by plans.Holds, as the
// publisher does when it starts, which serves no measurements of its own.
func HeldBack(ctx context.Context, api API) (plans.Held, error) {
	var stopped bool
	var err error
	if api.Stopping != nil {
		stopped, _, err = api.Stopping(ctx)
	}
	if err != nil || stopped || approval.Daily(denden.Project) == 0 {
		return "", err
	}
	p := pages{API: api}
	readings, readingsErr := api.Plans.ListReadings(ctx, connect.NewRequest(&planv1.ListReadingsRequest{}))
	own, ownErr := p.ownRecords(ctx)
	unfinished, unfinishedErr := p.list(ctx, &taskv1.ListRequest{Roots: true, Progress: taskv1.Progress_PROGRESS_UNFINISHED})
	holds, holdsErr := api.Holdings.read(ctx)
	if err := errors.Join(readingsErr, ownErr, unfinishedErr, holdsErr); err != nil {
		return "", err
	}
	var going plans.Going
	for _, t := range unfinished.Tasks {
		_, held := currentHold(holds[t.Id])
		switch {
		case held:
		case t.Contract == planning.ChooseNext.Name:
			going.Choosing = true
		case t.Contract != develop.DevelopChange.Name:
		case strings.HasPrefix(t.Id, choicePrefix):
			going.Own++
		default:
			going.Others++
		}
	}
	going.Waiting, _, _ = leftWaiting(own.changes, own.last)
	if last := own.last; last != nil {
		at := last.SubmittedAt.AsTime()
		// The publisher names a choice after its hour, which may not be the hour in
		// which the choice was stored.
		going.Chosen = last.Id == choicePrefix+own.now.UTC().Format("2006010215")
		// A choice that failed, or cannot be read, does not say that nothing is left.
		going.Nothing = own.now.Sub(at) < chosenDay && picked(last) == foundNothing
	}
	return plans.Holds(readings.Msg, going), nil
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
		return foundNothing
	}
	return "picked something"
}

// leftWaiting counts the changes that were left for a person and, by the records,
// still wait: the last choice was told that their pull request is open, or they
// were left after that choice, which newer counts, because they are newer than it
// or it was told that they were under way. unsure counts the older ones left for
// a person of which that cannot be told, because what the choice was told cannot
// be read.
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
		case wasUnderWay(told.Record.GetUnderWay(), t):
			count++
			newer++
		case unread:
			unsure++
		}
	}
	return count, newer, unsure
}

// wasUnderWay reports whether a choice was told that this change was under way. It
// is told the text of each, whose first line is the title.
func wasUnderWay(underWay []string, t *taskv1.Task) bool {
	asked := &changev1.DevelopChangeRequest{}
	if t.Input.UnmarshalTo(asked) != nil {
		return false
	}
	title, _, _ := strings.Cut(asked.Request.GetText(), "\n")
	return title != "" && slices.ContainsFunc(underWay, func(told string) bool {
		return slices.Contains(strings.Split(told, "\n"), title)
	})
}
