package pages

// Above the goal, the page of changes says how close Denden is to developing
// itself without a development agent. All of it is read from the record of who
// helped, as Knowledge holds it.

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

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
	// helpWeek is how many days the numbers are counted over, and helpGraph how
	// many the graph draws at most. Both are days in UTC, today included.
	helpWeek  = 7
	helpGraph = 28
	helpDay   = 24 * time.Hour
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
	heldLanded: "Landing not known to be Denden's",
}

// helpCache keeps the versions of the record that were read. A version never
// changes.
type helpCache struct {
	busy     chan struct{}
	latest   int32
	day      time.Time
	board    helpBoard
	versions map[int32]*helpKept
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
	held, shown := heldBy(change)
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
	return helpLanding{at: change.LandedAt.AsTime(), without: held == [heldKinds]bool{}, detail: detail}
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
	Days             []helpBar
	Repository       string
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

// helpBar is a day of the graph. Filled and Rest are the widths of its two
// parts, in percent of the day with the most changes.
type helpBar struct {
	Day string
	helpTally
	Filled, Rest int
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
func heldBy(change *reviewv1.LandedChange) (held [heldKinds]bool, shown bool) {
	var person, wrote, landed bool
	for _, help := range change.Helps {
		agent := help.Actor == reviewv1.HelpActor_HELP_ACTOR_DEVELOPMENT_AGENT
		denden := help.Actor == reviewv1.HelpActor_HELP_ACTOR_DENDEN
		human := help.Actor == reviewv1.HelpActor_HELP_ACTOR_PERSON
		switch help.Kind {
		case reviewv1.HelpKind_HELP_KIND_WORDED_REQUEST:
			person = person || human
			// Denden words the steps of a proposal that someone else asked for.
			if !human && !denden {
				held[heldWorded], shown = true, shown || agent
			}
		case reviewv1.HelpKind_HELP_KIND_WROTE_COMMIT:
			wrote = true
			if !denden {
				held[heldWrote], shown = true, shown || agent || human
			}
		case reviewv1.HelpKind_HELP_KIND_LANDED:
			landed = true
			if !denden {
				held[heldLanded], shown = true, shown || agent || human
			}
		}
	}
	// What the record does not say at all is unknown too.
	held[heldWorded] = held[heldWorded] || !person
	held[heldWrote] = held[heldWrote] || !wrote
	held[heldLanded] = held[heldLanded] || !landed
	return held, shown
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
	days := map[string]*helpTally{}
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
			days[date] = &helpTally{}
		}
		days[date].add(without)
		detail := change.detail
		if date < week || detail == nil {
			continue
		}
		board.Week.add(without)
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
	most := 1
	first := today.Add(-(helpGraph - 1) * helpDay).Format(time.DateOnly)
	for date := last.Truncate(helpDay); ; date = date.Add(-helpDay) {
		bar := helpBar{Day: date.Format(time.DateOnly)}
		if bar.Day < first || bar.Day < board.Since {
			break
		}
		if tally := days[bar.Day]; tally != nil {
			bar.helpTally = *tally
		}
		most = max(most, bar.Total)
		board.Days = append(board.Days, bar)
	}
	for i := range board.Days {
		bar := &board.Days[i]
		bar.Filled, bar.Rest = 100*bar.Without/most, 100*bar.Others()/most
	}
	return board
}
