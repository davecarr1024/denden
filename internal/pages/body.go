package pages

// The world draws the project itself as a body in its middle, with a branch for
// each row of the order. It is read as the map of the plan is.

import (
	"context"
	"slices"
	"time"
)

// projectBody gives the rows of the order, and gives each request on the map the
// branch that it was chosen from. Without the order there are none, and the
// world is as it is without a plan. All of it takes at most a second, and what
// cannot be read in that time is left out and is no error of the page. unstated
// says that what is under way on the rows is not known.
func (p pages) projectBody(ctx context.Context, regions []request) (rows []planRow, unstated bool) {
	if p.Knowledge == nil { // Pages can be served without it.
		return nil, false
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	edition := p.documentsOf(ctx, orderPath, outsidePath)
	board := planFrom(edition[0], edition[1])
	if !slices.ContainsFunc(board.Sources, func(s planSource) bool { return s.Path == orderPath }) {
		return nil, false
	}
	rows = board.Rows[:len(board.Rows)-board.Added]
	for i := range regions {
		if regions[i].Live {
			// A choice that cannot be read costs only its own request the stem.
			at, err := p.chosenFor(ctx, board, regions[i].Root.Task)
			if err == nil && at >= 0 && at < len(rows) {
				regions[i].Branch = at + 1
			}
		}
	}
	return rows, !board.Stands
}
