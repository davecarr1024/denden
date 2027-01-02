package pages

// The world draws the project itself as a body in its middle, with a branch for
// each row of the order. It is read as the plan of Bootstrap is. Its center and
// each row open in the panel of the map.

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/davecarr1024/denden/internal/authority"
)

// planCenter is what the center of the project says of the plan, beside its
// goal and the requests.
type planCenter struct {
	// Problems say which of the two tables cannot be shown, and why.
	Problems []string
	Sources  []planSource
	// Only are the rows that only the table of where each piece stands has. Without
	// the order, these are all of its rows.
	Only []planRow
	// Roadmap says that the document of the goal was read, and Unread that this
	// reading read no document at all.
	Roadmap, Unread bool
}

// projectBody gives the world the center of the plan, the rows of the order and
// the goal, and gives each request on the map the branch that it was chosen
// from. There is no body for a reader, or while the plan was never read. Without
// the order there are no branches. All of it takes at most a second, and what
// cannot be read in that time is left out and is no error of the page.
func (p pages) projectBody(ctx context.Context, content *world) {
	// Pages can be served without Knowledge.
	if p.Knowledge == nil || authority.Reader(ctx) {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	board, edition, rows := p.placedPlan(ctx, content)
	// Once the plan was read, a reading that fails keeps the center, which says why.
	p.documents.mu.Lock()
	_, once := p.documents.last[orderPath]
	p.documents.mu.Unlock()
	if !once {
		return
	}
	center := &planCenter{Problems: board.Problems, Sources: board.Sources, Unread: edition[0].Version == 0}
	if edition[0].Problem == "" {
		// The goal stands in the same document as the order.
		goal, _ := sectionOf(strings.Split(edition[0].Text, "\n"), "The Goal", false)
		center.Roadmap, content.Goal = true, entriesOf(goal)
	}
	center.Only = board.Rows[len(rows):]
	content.Plan, content.Body, content.Unstated = center, rows, !board.Stands
}

// placedPlan reads the plan and places the live requests of content on it, for
// the world and for the page Project. It returns the plan, the documents of its
// edition and the rows of the order.
func (p pages) placedPlan(ctx context.Context, content *world) (planBoard, []projectDocument, []planRow) {
	edition := p.documentsOf(ctx, orderPath, outsidePath)
	board := planFrom(edition[0], edition[1])
	ordered := slices.ContainsFunc(board.Sources, func(s planSource) bool { return s.Path == orderPath })
	rows := board.Rows[:0]
	if ordered {
		rows = board.Rows[:len(board.Rows)-board.Added]
	}
	for i := range content.Regions {
		if region := &content.Regions[i]; region.Live {
			// A choice that cannot be read costs only its own request the stem, and
			// nothing is said of its place.
			at, err := p.chosenFor(ctx, board, region.Root.Task)
			switch {
			case err != nil:
			case at >= 0 && at < len(rows):
				region.Branch = at + 1
			// Without both tables, words that are quoted from one match no row.
			case at < 0 && ordered && (board.Stands || !strings.HasPrefix(region.ID, choicePrefix)):
				region.Unplaced = true
			}
			if !region.Ended {
				content.countPlace(region, board.Rows, at)
			}
		}
	}
	return board, edition, rows
}

// countPlace counts a request that is not over, and names it on its row, which
// is at this place among all rows, or -1. A row that the world draws no branch
// for is a recorded place all the same.
func (w *world) countPlace(region *request, rows []planRow, at int) {
	w.Open++
	switch {
	case region.Unplaced:
		w.Unplaced++
	case at < 0:
		w.Unknown++
	default:
		// Its root, or else the first of its tasks that the map draws.
		drawn := slices.IndexFunc(region.All, func(n *node) bool { return n.Visible })
		rows[at].Now = append(rows[at].Now, planRequest{ID: region.All[drawn].Id, Name: region.Name})
	}
}
