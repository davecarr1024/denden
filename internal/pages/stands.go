package pages

// A request that waits for the owner, or is in trouble, stands out on the map by
// its whole cell.

import (
	"context"

	"github.com/davecarr1024/denden/internal/task"
)

// cellMark is why a request stands out on the map.
type cellMark struct {
	// Waits says that it waits for the owner, which its cell says before all else.
	Waits bool
	// Cases are the titles of the open cases that name a task of it. It is in
	// trouble if there are any.
	Cases []string
}

// openCases reads the report behind the page Trouble, and gives the titles of its
// open cases by the request whose task each names. It returns false if what is
// wrong is not known: the report cannot be read, or is out of date.
func (p pages) openCases(ctx context.Context) (map[string][]string, bool) {
	report, err := p.noticed(ctx)
	if err != nil {
		// The error itself may hold an address.
		p.log.ErrorContext(ctx, "what is wrong could not be read")
		return nil, false
	}
	if report.Stale {
		return nil, false
	}
	cases := map[string][]string{}
	for _, c := range report.Cases {
		// One that names no task is filed under no request.
		root := task.Root(c.Task)
		cases[root] = append(cases[root], c.Title)
	}
	return cases, true
}

// standOut marks a request and each of its tasks, if it waits for the owner or
// has open cases.
func (r *request) standOut(cases []string) {
	waits := !r.Ended && r.Asking > 0
	if !waits && len(cases) == 0 {
		return
	}
	r.Mark = &cellMark{Waits: waits, Cases: cases}
	for _, n := range r.All {
		n.Mark = r.Mark
	}
}
