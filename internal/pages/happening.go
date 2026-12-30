package pages

// Below how close Denden is to being bootstrapped, the page of changes says
// what is happening now. It reads requests as the world does, and says of them
// what the world and the list of changes say. It only leads to the details.

import (
	"cmp"
	"context"
	"slices"
	"time"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/develop"
)

const (
	// openShown is how many open requests have a line.
	openShown = 7
	// endedWithin is how long an ended request keeps its line.
	endedWithin = 24 * time.Hour
)

type happeningBoard struct {
	// OpenProblem and EndedProblem say why a part cannot be shown.
	OpenProblem, EndedProblem string
	// Working says that something of an open request runs.
	Working bool
	Open    []happeningLine
	// More counts the open requests that have no line.
	More  int
	Ended []happeningLine
	// Short says that the requests that ended last do not reach back far enough,
	// and Undated that when some of them ended cannot be told.
	Short, Undated bool
}

type happeningLine struct {
	ID, Name, URL string
	// Twin says that another line has the name.
	Twin bool
	// Asks is what an open request asks, if it waits for the owner. Running says
	// that something of it runs, and Awaited what it waits for otherwise.
	Asks        string
	Running     bool
	Awaited     *node
	AlsoAwaited int
	// Came says what came of an ended request.
	Came string
	at   time.Time
}

// happening reads the open requests and those that ended last. A part that
// cannot be read says so. The rows are those of the list of changes below.
func (p pages) happening(ctx context.Context, rows []changeRow) happeningBoard {
	listed := map[string]bool{}
	for _, row := range rows {
		listed[row.Task.Id] = true
	}
	lineOf := func(r request) happeningLine {
		url := link(r.ID)
		if listed[r.ID] {
			url = "#change-" + r.ID
		}
		return happeningLine{ID: r.ID, Name: r.name(), URL: url}
	}

	board := happeningBoard{}
	open, _, openErr := p.trees(ctx, &taskv1.ListRequest{Roots: true, Progress: taskv1.Progress_PROGRESS_UNFINISHED})
	// Asked last, so that it has every request that ended meanwhile.
	done, _, doneErr := p.trees(ctx, &taskv1.ListRequest{Roots: true, Progress: taskv1.Progress_PROGRESS_ENDED, LastChangedFirst: true, Limit: recentRequests})

	ended := map[string]bool{}
	if doneErr != nil {
		board.EndedProblem = "Denden cannot read what ended lately."
	} else {
		full := len(done) == recentRequests
		done = slices.DeleteFunc(done, func(r request) bool { return r.Root == nil || !r.Ended })
		for i := range done {
			r := &done[i]
			ended[r.ID] = true
			dated := p.timeEnds(ctx, r)
			at, _ := r.end()
			board.Undated = board.Undated || !dated || at.IsZero()
			if at.IsZero() || r.ReadAt.Sub(at) >= endedWithin {
				continue
			}
			line := lineOf(*r)
			line.Came, line.at = cameOf(r.Root, r.ReadAt), at
			board.Ended = append(board.Ended, line)
		}
		slices.SortStableFunc(board.Ended, func(a, b happeningLine) int { return b.at.Compare(a.at) })
		board.Short = full && fallsShort(done, endedWithin)
	}

	if openErr != nil {
		board.OpenProblem = "Denden cannot read what is open now."
	} else {
		open = slices.DeleteFunc(open, func(r request) bool { return r.Root == nil || r.Ended || ended[r.ID] })
		slices.SortStableFunc(open, func(a, b request) int { return cmp.Compare(turnOf(a), turnOf(b)) })
		for i := range open {
			r := &open[i]
			board.Working = board.Working || r.Running > 0
			if i >= openShown {
				board.More++
				continue
			}
			line := lineOf(*r)
			if len(r.Asks) > 0 {
				line.Asks = r.Asks[0].Waits()
			}
			r.findAwaited()
			line.Running, line.Awaited, line.AlsoAwaited = r.Running > 0, r.Awaited, r.AlsoAwaited
			board.Open = append(board.Open, line)
		}
	}

	names := map[string]int{}
	for _, lines := range [][]happeningLine{board.Open, board.Ended} {
		for _, line := range lines {
			names[line.Name]++
		}
	}
	for _, lines := range [][]happeningLine{board.Open, board.Ended} {
		for i := range lines {
			lines[i].Twin = names[lines[i].Name] > 1
		}
	}
	return board
}

// turnOf puts what waits for the owner first, and then what runs.
func turnOf(r request) int {
	switch {
	case r.Asking > 0:
		return 0
	case r.Running > 0:
		return 1
	}
	return 2
}

// cameOf says what came of an ended request, from what the list of changes reads.
func cameOf(root *node, readAt time.Time) string {
	const unchanged = "ended well without a change"
	if root.State != taskv1.State_STATE_SUCCEEDED {
		return "ended without a result, " + root.Sign.Words + ": " + cmp.Or(root.Sign.Why, "the reason is not recorded")
	}
	if root.Task.Contract != develop.DevelopChange.Name {
		return unchanged
	}
	change := changeOf(root.Task, readAt)
	switch {
	case change.developed == nil:
		return "ended well, and what came of it cannot be read"
	case change.Landed != "":
		return "landed"
	case change.Pull != nil:
		return "left for a person to land"
	case change.Stopped != "":
		return "ended without a result: " + change.Stopped
	}
	return unchanged
}
