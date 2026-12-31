package pages

import (
	"context"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/pace"
	"github.com/davecarr1024/denden/internal/scheduler"
)

// twoRoots lists two unfinished requests.
type twoRoots struct {
	taskv1connect.TaskServiceClient
}

func (twoRoots) List(context.Context, *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	return connect.NewResponse(&taskv1.ListResponse{
		Tasks: []*taskv1.Task{{Id: "new"}, {Id: "old"}}, ReadAt: timestamppb.New(time.Unix(0, 0).Add(100 * time.Hour)),
	}), nil
}

func TestTheLongestHeldRequestIsListedFirst(t *testing.T) {
	held := func(hours int) []scheduler.Holding {
		return []scheduler.Holding{{Number: 1, At: time.Unix(0, 0).Add(time.Duration(hours) * time.Hour)}}
	}
	found, err := longHolds(context.Background(), twoRoots{}, func(context.Context) (map[string][]scheduler.Holding, error) {
		return map[string][]scheduler.Holding{"new": held(50), "old": held(10)}, nil
	})
	if err != nil || len(found) != 2 || found[0].ID != "old" || found[1].For != "50 h 0 min" {
		t.Errorf("listed %+v, %v", found, err)
	}
}

func TestTheWordsForHeldRequests(t *testing.T) {
	r := request{counts: counts{Running: 2}}
	r.markHeld(context.Background(), []scheduler.Holding{{Number: 1, By: "ann", At: time.Unix(0, 0)}})
	if r.Hold == nil || r.Hold.Words != "Held, 2 steps still finishing" {
		t.Errorf("mark = %+v", r.Hold)
	}
	if said := (world{OnHold: 2}).Glance(); !strings.Contains(said, "2 requests are held.") {
		t.Errorf("glance = %q", said)
	}
	two := map[string]*request{"a": {}, "b": {}}
	if got := paceOf(pace.Pace{OnHold: 2}, two, time.Unix(0, 0)).Quiet; got != "Only held requests are open: 2 requests are held." {
		t.Errorf("quiet = %q", got)
	}
}
