package pages

// The plan is also a map of its own, one step farther out than the world: a
// round cell for each row. It is read as Bootstrap reads it.

import (
	"context"
	"net/http"
	"slices"
	"time"
)

// planMap shows the plan as cells, from the two tables that Bootstrap reads.
func (p pages) planMap(ctx context.Context, _ *http.Request) (page, error) {
	ctx, stop := context.WithTimeout(ctx, time.Second)
	defer stop()
	edition := p.documentsOf(ctx, orderPath, outsidePath)
	return page{Title: "The plan", Name: "plan", Content: planFrom(edition[0], edition[1])}, nil
}

// UnderWay says whether any line of the row names something under way.
func (r planRow) UnderWay() bool {
	return slices.ContainsFunc(r.Lines, func(l planLine) bool { return l.Under.First != "" })
}
