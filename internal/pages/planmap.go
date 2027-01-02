package pages

// The plan had a page of its own, whose rows are now the branches of the project
// on the world.

import (
	"net/http"
	"slices"

	"github.com/davecarr1024/denden/internal/authority"
)

// oldPlan leads the address of that page on to the world, with the panel of the
// center open for who may see the plan.
func oldPlan(w http.ResponseWriter, r *http.Request) {
	to := "/world#plan:0"
	if authority.Reader(r.Context()) {
		to = "/world"
	}
	http.Redirect(w, r, to, http.StatusFound)
}

// UnderWay says whether any line of the row names something under way.
func (r planRow) UnderWay() bool {
	return slices.ContainsFunc(r.Lines, func(l planLine) bool { return l.Under.First != "" })
}
