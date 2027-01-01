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

func TestHeldTimeIsNotToldAsAWaitForAWorker(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	minute := func(m int) time.Time { return start.Add(time.Duration(m) * time.Minute) }
	change := func(m int, to taskv1.State) *taskv1.Transition {
		return &taskv1.Transition{Task: "job", To: to, At: timestamppb.New(minute(m))}
	}
	root := &node{Task: &taskv1.Task{Id: "job", Contract: "x.Look", State: taskv1.State_STATE_READY}}
	history := []*taskv1.Transition{change(0, taskv1.State_STATE_BLOCKED), change(0, taskv1.State_STATE_READY)}
	told := func(holds ...pace.Span) string {
		r := request{ID: "job", Root: root, All: []*node{root}, ReadAt: minute(40)}
		made := howItWent(r, history, holds)
		var said []string
		for _, step := range made.Steps {
			said = append(said, step.Waited...)
		}
		return strings.Join(said, ", ")
	}
	root.Attempts = []*taskv1.Attempt{{Number: 1, State: taskv1.AttemptState_ATTEMPT_STATE_ACTIVE, StartedAt: timestamppb.New(minute(30))}}
	root.State = taskv1.State_STATE_RUNNING
	history = append(history, change(30, taskv1.State_STATE_RUNNING))

	for want, holds := range map[string][]pace.Span{
		"30m0s for a worker": nil,
		// One that began before the wait, one within it, and one after it.
		"15m0s for a worker, 15m0s on hold": {
			{From: minute(-5), To: minute(5)}, {From: minute(10), To: minute(20)}, {From: minute(35), To: minute(36)},
		},
		"10m0s for a worker, 20m0s on hold": {{From: minute(10)}},
	} {
		if got := told(holds...); got != want {
			t.Errorf("with %v it says %q, want %q", holds, got, want)
		}
	}
}
