package pages

// The panel of the map lets whoever may act hold an unfinished request, let it go on,
// or end it.

import (
	"context"

	"github.com/davecarr1024/denden/internal/authority"
)

// steer is what the panel needs to act on a request.
type steer struct {
	ID string
	// Seen numbers the latest hold of it, or is 0.
	Seen int64
	Held bool
}

// offerSteering gives each task of an unfinished request what its panel needs, for
// whoever may act. A reader and whoever did not come in as a person get nothing.
func (p pages) offerSteering(ctx context.Context, r *request) error {
	if _, acts := authority.Person(ctx); !acts || r.Ended || p.Holding == nil {
		return nil
	}
	last, err := p.Holding(ctx, r.ID)
	if err != nil {
		return err
	}
	offered := &steer{ID: r.ID, Seen: last.Number, Held: last.Holds()}
	for _, n := range r.All {
		n.Steer = offered
	}
	return nil
}
