package pages

// Above the goal, the page Bootstrap says how close Denden is to developing
// itself without a development agent. All of it is read from the record of who
// helped, as Knowledge holds it.

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/project"
)

const (
	// helpWait is how long reading the record may hold up the rest of the page.
	// The roadmap is read after it, and a reader does not wait long for both.
	helpWait = time.Second
	// helpReads is how many versions of the record one page reads at most.
	helpReads = 100
	// helpWeek is how many days the numbers are counted over, today included, and
	// helpGraph how many the picture draws at most, up to the latest recorded
	// landing. Both are days in UTC.
	helpWeek  = 7
	helpGraph = 14
	helpDay   = 24 * time.Hour
	// helpHeight is that of a row of the picture, in pixels.
	helpHeight = 60
)

// How a step of a change stands in its row of the picture. Of all that the
// record says of the step, the greatest counts.
const (
	// stepAlone was done without a development session.
	stepAlone uint8 = iota
	stepUnknown
	// stepOther was done with a session, or by a person where the row asks for
	// Denden.
	stepOther
	stepStates
)

var (
	stepClasses = [stepStates]string{"alone", "unknown", "other"}
	rowNames    = [heldKinds]string{heldWorded: "Worded", heldWrote: "Written", heldLanded: "Landed"}
	rowWords    = [heldKinds]string{heldWorded: "worded without a session", heldWrote: "written by Denden", heldLanded: "landed by Denden"}
)

// What can keep a change from counting as without a development agent.
const (
	heldWorded = iota
	heldWrote
	heldLanded
	heldKinds
)

var heldWords = [heldKinds]string{
	heldWorded: "Request not traced to a person without agent help",
	heldWrote:  "Not every commit is known to be Denden's",
	heldLanded: "Not landed by Denden, as far as recorded",
}

// helpCache keeps the versions of the record that were read. A version never
// changes.
type helpCache struct {
	busy     chan struct{}
	latest   int32
	day      time.Time
	board    helpBoard
	versions map[int32]*helpKept
	// requests are the landings of the versions read, by the name of the request
	// that the record names. Only mu guards them, not busy, so that asking about
	// one never waits for a reading of the record.
	mu       sync.Mutex
	requests map[string]laterLanding
	// filling says that a reading of the record runs that no page waits for.
	filling atomic.Bool
}

// laterLanding is what the record says of where a pull request landed.
type laterLanding struct {
	number     int32
	commit, by string
	at         time.Time
}

// landedBy says who landed a change, if the record does.
var landedBy = map[reviewv1.HelpActor]string{
	reviewv1.HelpActor_HELP_ACTOR_DENDEN:            ", by Denden",
	reviewv1.HelpActor_HELP_ACTOR_DEVELOPMENT_AGENT: ", by a development agent",
	reviewv1.HelpActor_HELP_ACTOR_PERSON:            ", by a person",
}

// name keeps a landing under the requests that the record names for it.
func (c *helpCache) name(change *reviewv1.LandedChange) {
	if change.Commit == "" {
		return
	}
	landed := laterLanding{number: change.Number, commit: change.Commit, at: change.LandedAt.AsTime()}
	for _, help := range change.Helps {
		if help.Kind == reviewv1.HelpKind_HELP_KIND_LANDED {
			landed.by = landedBy[help.Actor]
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, help := range change.Helps {
		if help.Kind == reviewv1.HelpKind_HELP_KIND_WORDED_REQUEST && help.Task != "" {
			c.requests[help.Task] = landed
		}
	}
}

func (c *helpCache) named(request string) (laterLanding, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	landed, ok := c.requests[request]
	return landed, ok
}

// later is a second sentence for a request that ended with a pull request left
// for a person to land, if the record knows that it landed. It goes by what is
// kept of the record. If that does not name the request, the record is read on
// for a later page, and this one does not wait.
func (p pages) later(ctx context.Context, r request) string {
	developed := &changev1.Developed{}
	if authority.Reader(ctx) || !r.Ended || r.Root.Outcome.GetValue().UnmarshalTo(developed) != nil ||
		developed.GetPullRequest() == nil || developed.GetLanding().GetCommit() != "" {
		return ""
	}
	landed, ok := p.help.named(r.ID)
	if !ok {
		p.readAhead(ctx, r.ReadAt)
		return ""
	}
	if landed.number != developed.GetPullRequest().GetNumber() {
		return ""
	}
	return fmt.Sprintf(" Later the change landed as %.12s%s.", landed.commit, landed.by)
}

// readAhead reads the record as Bootstrap does, unless that already runs for
// another page.
func (p pages) readAhead(ctx context.Context, now time.Time) {
	if !p.help.filling.CompareAndSwap(false, true) {
		return
	}
	// The page is answered, and its context ends, before this does. The reading
	// has its own limit.
	ctx = context.WithoutCancel(ctx)
	go func() {
		defer p.help.filling.Store(false)
		p.helped(ctx, now)
	}()
}

// helpKept is what is kept of a version of the record.
type helpKept struct {
	through  string
	landings []helpLanding
}

// helpLanding is a recorded landing, judged once, when its version was read.
type helpLanding struct {
	at      time.Time
	without bool
	// steps is kept of every landing, for the picture.
	steps [heldKinds]uint8
	// detail is dropped once no week of a reading can count the landing.
	detail *helpDetail
}

type helpDetail struct {
	number int32
	held   [heldKinds]bool
	shown  bool
	// requests were worded, and answered are the proposals that were answered,
	// by a person.
	requests, answered []string
}

func judged(change *reviewv1.LandedChange) helpLanding {
	held, shown, steps := heldBy(change)
	detail := &helpDetail{number: change.Number, held: held, shown: shown}
	for _, help := range change.Helps {
		if help.Actor != reviewv1.HelpActor_HELP_ACTOR_PERSON {
			continue
		}
		switch help.Kind {
		case reviewv1.HelpKind_HELP_KIND_WORDED_REQUEST:
			detail.requests = append(detail.requests, help.Task)
		case reviewv1.HelpKind_HELP_KIND_ANSWERED_PROPOSAL:
			detail.answered = append(detail.answered, help.Task)
		}
	}
	return helpLanding{at: change.LandedAt.AsTime(), without: held == [heldKinds]bool{}, steps: steps, detail: detail}
}

// helpBoard is what the record says.
type helpBoard struct {
	// Problem says why there is nothing to show.
	Problem string
	// Partial says that older versions of the record are not read yet.
	Partial bool
	// Through is the commit of main that the record reaches, shortened.
	Through string
	Updated *timestamppb.Timestamp
	// Since is the day of the first landed change that was read, or "" without
	// one.
	Since string
	// Week counts the changes of the last days, and UnknownOnly those of the
	// others that count so only because something is unknown.
	Week        helpTally
	UnknownOnly int
	Reasons     []helpReason
	// Requests were worded by a person, and Answered are the proposals that a
	// person answered.
	Requests, Answered int
	// Stretch is how many days it is since a change landed that needed an agent,
	// and Longest the longest such time. Needed says that there was such a change.
	Stretch, Longest int
	Needed           bool
	// Rows are the picture, over the days from First to Last, and Most is the
	// most changes that landed on one of them.
	Rows        []helpRow
	First, Last string
	Most        int
	Repository  string
}

// helpTally counts landed changes, and those without a development agent.
type helpTally struct {
	Without, Total int
}

// Share is in percent, rounded down.
func (t helpTally) Share() int { return 100 * t.Without / max(t.Total, 1) }

// Others is how many needed an agent.
func (t helpTally) Others() int { return t.Total - t.Without }

func (t *helpTally) add(without bool) {
	t.Total++
	if without {
		t.Without++
	}
}

// helpRow is a row of the picture. Week counts the changes of the last days,
// and those whose step was done without a session.
type helpRow struct {
	Name, Words string
	Week        helpTally
	Columns     []helpColumn
}

// helpColumn is a day of a row. Left is where its place begins in the row.
type helpColumn struct {
	Day, Left             string
	Alone, Unknown, Other int
	Parts                 []helpPart
}

// helpPart is a part of the bar of a day, in pixels from the top of the row.
type helpPart struct {
	Class     string
	Y, Height int
}

type helpReason struct {
	Words string
	Pulls []int32
}

// helped reads the record. A failure is something to say on the page.
func (p pages) helped(ctx context.Context, now time.Time) helpBoard {
	if authority.Reader(ctx) { // Nothing is kept for them, nor from what they get, which lacks its texts.
		return helpBoard{Problem: "Only who may act here sees the record of who helped."}
	}
	ctx, cancel := context.WithTimeout(ctx, helpWait)
	defer cancel()
	unreadable := helpBoard{Problem: "Denden cannot read the record of who helped now."}
	listed, err := p.Knowledge.ListItems(ctx, connect.NewRequest(&knowledgev1.ListItemsRequest{Prefix: project.Help, Limit: 1}))
	if err != nil {
		return unreadable
	}
	items := listed.Msg.Items
	if len(items) == 0 || items[0].GetRef().GetItem() != project.Help {
		return helpBoard{Problem: "There is no record of who helped yet."}
	}
	latest := items[0].Ref.Version
	select {
	case p.help.busy <- struct{}{}:
		defer func() { <-p.help.busy }()
	case <-ctx.Done():
		return unreadable
	}
	day := now.UTC().Truncate(helpDay)
	if p.help.latest == latest && p.help.day.Equal(day) && !p.help.board.Partial {
		return p.help.board
	}
	versions, ok := p.helpVersions(ctx, latest)
	if !ok || len(versions) == 0 {
		return unreadable
	}
	// A day more than the week, for a reading from before midnight that comes late.
	old := day.Add(-helpWeek * helpDay)
	var landings []helpLanding
	for _, version := range versions {
		for i := range version.landings {
			if version.landings[i].at.Before(old) {
				version.landings[i].detail = nil
			}
		}
		landings = append(landings, version.landings...)
	}
	board := boardOf(landings, now)
	board.Partial = len(versions) < int(latest)
	board.Through = fmt.Sprintf("%.12s", versions[0].through)
	board.Updated = items[0].RecordedAt
	board.Repository = project.Repository
	p.help.latest, p.help.day, p.help.board = latest, day, board
	return board
}

// helpVersions returns the versions of the record from the latest one down,
// reading at most helpReads that are not kept. The next page reads on.
func (p pages) helpVersions(ctx context.Context, latest int32) ([]*helpKept, bool) {
	var all []*helpKept
	reads := 0
	for version := latest; version > 0; version-- {
		kept := p.help.versions[version]
		if kept == nil {
			if reads == helpReads {
				break
			}
			reads++
			got, err := p.Knowledge.GetVersion(ctx, connect.NewRequest(&knowledgev1.GetVersionRequest{Item: project.Help, Version: version}))
			if err != nil {
				if ctx.Err() == context.DeadlineExceeded || connect.CodeOf(err) == connect.CodeDeadlineExceeded {
					break
				}
				return nil, false
			}
			records := &reviewv1.HelpRecords{}
			if got.Msg.GetVersion().GetValue().UnmarshalTo(records) != nil ||
				slices.ContainsFunc(records.Changes, func(c *reviewv1.LandedChange) bool { return !c.LandedAt.IsValid() }) {
				return nil, false
			}
			kept = &helpKept{through: records.Through}
			for _, change := range records.Changes {
				kept.landings = append(kept.landings, judged(change))
				p.help.name(change)
			}
			p.help.versions[version] = kept
		}
		all = append(all, kept)
	}
	return all, true
}

// heldBy says what keeps a change from counting as without a development agent,
// and whether the record shows any of it, rather than only not knowing. It is
// strict: Denden has to have written every commit and landed the change, and a
// person has to have worded the request. Who answered a proposal does not count.
// It also says how each step stands by itself, for the picture, where a request
// that Denden alone worded was worded without a session.
//
// Two things that no help says outright are known from the rest. Denden lands
// only with a task of its own, which the record would have found, so a landing
// by an actor not known was not Denden's. And a change for which the record
// names no request, and whose every commit a development agent wrote, was made
// by a session of its own accord, which worded it.
func heldBy(change *reviewv1.LandedChange) (held [heldKinds]bool, shown bool, steps [heldKinds]uint8) {
	var person, named, notAgents bool
	var said [heldKinds]bool
	for _, help := range change.Helps {
		var kind int
		switch help.Kind {
		case reviewv1.HelpKind_HELP_KIND_WORDED_REQUEST:
			kind = heldWorded
		case reviewv1.HelpKind_HELP_KIND_WROTE_COMMIT:
			kind = heldWrote
		case reviewv1.HelpKind_HELP_KIND_LANDED:
			kind = heldLanded
		default:
			continue
		}
		said[kind] = true
		human := help.Actor == reviewv1.HelpActor_HELP_ACTOR_PERSON
		person = person || human && kind == heldWorded
		unknown := help.Actor == reviewv1.HelpActor_HELP_ACTOR_UNKNOWN
		named = named || kind == heldWorded && (!unknown || help.Task != "")
		notAgents = notAgents || kind == heldWrote && help.Actor != reviewv1.HelpActor_HELP_ACTOR_DEVELOPMENT_AGENT
		switch {
		case help.Actor == reviewv1.HelpActor_HELP_ACTOR_DENDEN, human && kind == heldWorded:
		case human, help.Actor == reviewv1.HelpActor_HELP_ACTOR_DEVELOPMENT_AGENT, unknown && kind == heldLanded:
			steps[kind] = stepOther
		default:
			steps[kind] = max(steps[kind], stepUnknown)
		}
	}
	if said[heldWorded] && !named && said[heldWrote] && !notAgents {
		steps[heldWorded] = stepOther
	}
	for kind := range steps {
		// What the record does not say at all is unknown too.
		if !said[kind] {
			steps[kind] = stepUnknown
		}
		held[kind] = steps[kind] != stepAlone
		shown = shown || steps[kind] == stepOther
	}
	// Denden words the steps of a proposal that someone else asked for.
	held[heldWorded] = held[heldWorded] || !person
	return held, shown, steps
}

func boardOf(changes []helpLanding, now time.Time) helpBoard {
	board := helpBoard{}
	today := now.UTC().Truncate(helpDay)
	// Nothing after the day of the reading counts.
	changes = slices.DeleteFunc(changes, func(c helpLanding) bool { return !c.at.Before(today.Add(helpDay)) })
	if len(changes) == 0 {
		return board
	}
	slices.SortStableFunc(changes, func(a, b helpLanding) int { return a.at.Compare(b.at) })
	week := today.Add(-(helpWeek - 1) * helpDay).Format(time.DateOnly)
	since := changes[0].at.UTC()
	board.Since = since.Format(time.DateOnly)
	days := map[string]*[heldKinds][stepStates]int{}
	var alone [heldKinds]int
	pulls := [heldKinds][]int32{}
	requests, answered := map[string]bool{}, map[string]bool{}
	mark := since
	var longest time.Duration
	for _, change := range changes {
		at, without := change.at.UTC(), change.without
		if !without {
			longest = max(longest, at.Sub(mark))
			mark, board.Needed = at, true
		}
		date := at.Format(time.DateOnly)
		if days[date] == nil {
			days[date] = &[heldKinds][stepStates]int{}
		}
		for kind, step := range change.steps {
			days[date][kind][step]++
		}
		detail := change.detail
		if date < week || detail == nil {
			continue
		}
		board.Week.add(without)
		for kind, step := range change.steps {
			if step == stepAlone {
				alone[kind]++
			}
		}
		if !without && !detail.shown {
			board.UnknownOnly++
		}
		for kind, is := range detail.held {
			if is {
				pulls[kind] = append(pulls[kind], detail.number)
			}
		}
		for _, id := range detail.requests {
			requests[id] = true
		}
		for _, id := range detail.answered {
			answered[id] = true
		}
	}
	last := changes[len(changes)-1].at.UTC()
	current := last.Sub(mark)
	board.Stretch, board.Longest = int(current/helpDay), int(max(longest, current)/helpDay)
	board.Requests, board.Answered = len(requests), len(answered)
	for kind, numbers := range pulls {
		if len(numbers) > 0 {
			board.Reasons = append(board.Reasons, helpReason{Words: heldWords[kind], Pulls: numbers})
		}
	}
	slices.SortStableFunc(board.Reasons, func(a, b helpReason) int { return cmp.Compare(len(b.Pulls), len(a.Pulls)) })
	board.draw(days, last.Truncate(helpDay), alone)
	return board
}

// draw makes the rows of the picture, over the days up to the latest recorded
// landing, the latest at the right.
func (b *helpBoard) draw(days map[string]*[heldKinds][stepStates]int, last time.Time, alone [heldKinds]int) {
	var dates []string
	for i := helpGraph - 1; i >= 0; i-- {
		if date := last.Add(-time.Duration(i) * helpDay).Format(time.DateOnly); date >= b.Since {
			dates = append(dates, date)
		}
	}
	b.First, b.Last = dates[0], dates[len(dates)-1]
	for _, date := range dates {
		if day := days[date]; day != nil {
			// Every row has each change of the day.
			b.Most = max(b.Most, day[0][stepAlone]+day[0][stepUnknown]+day[0][stepOther])
		}
	}
	for kind := range heldKinds {
		row := helpRow{Name: rowNames[kind], Words: rowWords[kind], Week: helpTally{Without: alone[kind], Total: b.Week.Total}}
		for i, date := range dates {
			// A record of few days has its bars as wide as one of many.
			column := helpColumn{Day: date, Left: fmt.Sprintf("%.3f%%", float64(helpGraph-len(dates)+i)*100/helpGraph)}
			if day := days[date]; day != nil {
				column.Alone, column.Unknown, column.Other = day[kind][stepAlone], day[kind][stepUnknown], day[kind][stepOther]
				below, top := 0, helpHeight
				for step, n := range day[kind] {
					if n == 0 {
						continue
					}
					below += n
					y := helpHeight - (helpHeight*below+b.Most-1)/b.Most
					above := 0 // The parts still to come on top of this one.
					for _, more := range day[kind][step+1:] {
						above += min(more, 1)
					}
					// So that a single change can be seen among many, a part has
					// a pixel at least, and leaves one for each part above it.
					y = max(min(y, top-1), above)
					column.Parts = append(column.Parts, helpPart{Class: stepClasses[step], Y: y, Height: top - y})
					top = y
				}
			}
			row.Columns = append(row.Columns, column)
		}
		b.Rows = append(b.Rows, row)
	}
}
