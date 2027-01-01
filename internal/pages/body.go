package pages

// The world draws the project itself as a body in its middle, with a branch for
// each row of the order. It is read as the map of the plan is. Its goal and each
// row open in the panel of the map.

import (
	"context"
	"slices"
	"strings"
	"time"
)

// projectBody gives the world the rows of the order and the goal, and gives each
// request on the map the branch that it was chosen from. Without the order there
// are none, and the world is as it is without a plan. All of it takes at most a
// second, and what cannot be read in that time is left out and is no error of
// the page.
func (p pages) projectBody(ctx context.Context, content *world) {
	if p.Knowledge == nil { // Pages can be served without it.
		return
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	edition := p.documentsOf(ctx, orderPath, outsidePath)
	board := planFrom(edition[0], edition[1])
	if !slices.ContainsFunc(board.Sources, func(s planSource) bool { return s.Path == orderPath }) {
		return
	}
	// The goal stands in the same document as the order.
	goal, _ := sectionOf(strings.Split(edition[0].Text, "\n"), "The Goal", false)
	content.Goal = entriesOf(goal)
	rows := board.Rows[:len(board.Rows)-board.Added]
	for i := range content.Regions {
		if region := &content.Regions[i]; region.Live {
			// A choice that cannot be read costs only its own request the stem, and
			// nothing is said of its place.
			at, err := p.chosenFor(ctx, board, region.Root.Task)
			switch {
			case err != nil:
			case at >= 0 && at < len(rows):
				region.Branch = at + 1
			// Without the second table, words that are quoted from it match no row.
			case at < 0 && (board.Stands || !strings.HasPrefix(region.ID, choicePrefix)):
				region.Unplaced = true
			}
			if !region.Ended {
				// A row that only the second table has is no branch, and is a
				// recorded place all the same.
				content.countPlace(region, rows, at >= len(rows))
			}
		}
	}
	content.Body, content.Unstated = rows, !board.Stands
}

// countPlace counts a request that is not over, and names it on its row.
// elsewhere says that its row is one that the world does not draw.
func (w *world) countPlace(region *request, rows []planRow, elsewhere bool) {
	w.Open++
	switch {
	case region.Branch > 0:
		// Its root, or else the first of its tasks that the map draws.
		drawn := slices.IndexFunc(region.All, func(n *node) bool { return n.Visible })
		row := &rows[region.Branch-1]
		row.Now = append(row.Now, planRequest{ID: region.All[drawn].Id, Name: region.Name})
	case region.Unplaced:
		w.Unplaced++
	case !elsewhere:
		w.Unknown++
	}
}
