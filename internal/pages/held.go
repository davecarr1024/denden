package pages

// A held request says so on the map, waits for nothing, and after a day is listed
// on For you.

import (
	"context"
	"fmt"
	"slices"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/pace"
	"github.com/davecarr1024/denden/internal/scheduler"
)

// longHeld is how long a request is held before For you lists it.
const longHeld = 24 * time.Hour

// ReadHoldings reads the holds of requests, as scheduler.Service.Holdings does.
type ReadHoldings func(context.Context) (map[string][]scheduler.Holding, error)

// read returns them, and none if there is no way to read them.
func (read ReadHoldings) read(ctx context.Context) (map[string][]scheduler.Holding, error) {
	if read == nil {
		return nil, nil
	}
	return read(ctx)
}

// currentHold is the hold that holds a request, if one does.
func currentHold(holds []scheduler.Holding) (scheduler.Holding, bool) {
	i := slices.IndexFunc(holds, scheduler.Holding.Holds)
	if i < 0 {
		return scheduler.Holding{}, false
	}
	return holds[i], true
}

// holdSpans are the times for which a request was held.
func holdSpans(holds []scheduler.Holding) []pace.Span {
	var spans []pace.Span
	for _, h := range holds {
		one := pace.Span{From: h.At}
		if h.LiftedAt != nil {
			one.To = *h.LiftedAt
		}
		spans = append(spans, one)
	}
	return spans
}

// heldMark is what the map says of a held request.
type heldMark struct {
	// Words stand on its cluster.
	Words string
	// By is who held it, and Since when.
	By    string
	Since *timestamppb.Timestamp
}

// markHeld marks a request that goes on and is held, and each of its tasks. It
// waits for nothing, so the map names nothing that it waits for.
func (r *request) markHeld(ctx context.Context, holds []scheduler.Holding) {
	hold, ok := currentHold(holds)
	if !ok || r.Ended {
		return
	}
	mark := &heldMark{Words: "Held", By: hold.By, Since: timestamppb.New(hold.At)}
	switch {
	case r.Running == 1:
		mark.Words = "Held, one step still finishing"
	case r.Running > 1:
		mark.Words = fmt.Sprintf("Held, %d steps still finishing", r.Running)
	}
	if authority.Reader(ctx) {
		mark.By = authority.Hidden
	}
	r.Hold, r.Awaited, r.AlsoAwaited = mark, nil, 0
	for _, n := range r.All {
		n.Hold = mark
	}
}

// heldRequest is a request that For you lists because it has been held for long.
type heldRequest struct {
	ID, Start, For string
	since          time.Time
}

// longHolds are the unfinished requests that have been held for longHeld or more,
// the longest first.
func longHolds(ctx context.Context, tasks taskv1connect.TaskServiceClient, read ReadHoldings) ([]heldRequest, error) {
	holds, err := read.read(ctx)
	if err != nil || len(holds) == 0 {
		return nil, err
	}
	listed, err := tasks.List(ctx, connect.NewRequest(&taskv1.ListRequest{Roots: true, Progress: taskv1.Progress_PROGRESS_UNFINISHED}))
	if err != nil {
		return nil, err
	}
	now := listed.Msg.ReadAt.AsTime()
	var found []heldRequest
	for _, root := range listed.Msg.Tasks {
		if hold, ok := currentHold(holds[root.Id]); ok && now.Sub(hold.At) >= longHeld {
			found = append(found, heldRequest{ID: root.Id, Start: startOf(root), For: waited(now.Sub(hold.At)), since: hold.At})
		}
	}
	slices.SortStableFunc(found, func(a, b heldRequest) int { return a.since.Compare(b.since) })
	return found, nil
}
