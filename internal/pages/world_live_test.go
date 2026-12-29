package pages_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/task"
)

// clocked is a scheduler whose database clock stands where a test sets it.
type clocked struct {
	taskv1connect.TaskServiceClient
	mu    sync.Mutex
	now   time.Time
	tasks []*taskv1.Task // An owner comes before its children.
}

func (c *clocked) set(now time.Time, tasks ...*taskv1.Task) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now, c.tasks = now, tasks
}

func (c *clocked) List(_ context.Context, r *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	response := &taskv1.ListResponse{ReadAt: timestamppb.New(c.now)}
	for _, t := range c.tasks {
		root := task.Root(t.Id) == t.Id
		var wanted bool
		switch r.Msg.Progress {
		case taskv1.Progress_PROGRESS_UNFINISHED:
			wanted = root && !task.Final(t.State)
		case taskv1.Progress_PROGRESS_ENDED:
			wanted = root && task.Final(t.State) && len(response.Tasks) < int(r.Msg.Limit)
		default:
			wanted = task.Root(t.Id) == r.Msg.Root
		}
		if wanted {
			response.Tasks = append(response.Tasks, t)
		}
	}
	return connect.NewResponse(response), nil
}

// before is a recorded time so long before noon.
func before(d time.Duration) *timestamppb.Timestamp { return timestamppb.New(noon.Add(-d)) }

// attempted is a task whose one attempt ended so long ago, or has not.
func attempted(id string, state taskv1.State, as taskv1.AttemptState, ago time.Duration) *taskv1.Task {
	a := &taskv1.Attempt{Number: 1, Worker: "ann", State: as, Deadline: before(-time.Hour)}
	if as != taskv1.AttemptState_ATTEMPT_STATE_ACTIVE {
		a.EndedAt = before(ago)
	}
	return &taskv1.Task{Id: id, State: state, Attempts: []*taskv1.Attempt{a}}
}

func succeededTask(id string, ago time.Duration) *taskv1.Task {
	return attempted(id, taskv1.State_STATE_SUCCEEDED, taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED, ago)
}

func TestTheWorldDrawsWhatIsLiveByTheDatabaseClock(t *testing.T) {
	t.Parallel()
	const (
		succeeded = taskv1.State_STATE_SUCCEEDED
		failed    = taskv1.State_STATE_FAILED
		cancelled = taskv1.State_STATE_CANCELLED
		handedOff = taskv1.AttemptState_ATTEMPT_STATE_HANDED_OFF
	)
	long := attempted("job", taskv1.State_STATE_RUNNING, taskv1.AttemptState_ATTEMPT_STATE_ACTIVE, 0)
	long.Attempts[0].StartedAt = before(24 * time.Hour)
	silent := attempted("job/silent", taskv1.State_STATE_RUNNING, taskv1.AttemptState_ATTEMPT_STATE_ACTIVE, 0)
	silent.Attempts[0].Deadline = before(0)
	took := attempted("job/took", succeeded, handedOff, time.Hour)
	took.HandedOffTo = "job/just"
	early := attempted("job/early", succeeded, handedOff, time.Second)
	early.HandedOffTo = "job/old"
	lost := attempted("job/lost", cancelled, handedOff, time.Second)
	lost.HandedOffTo = "job/dropped"
	after := attempted("job/after", succeeded, handedOff, time.Second)
	after.HandedOffTo = "job/dropped"
	needs := func(id, cause string) *taskv1.Task {
		return &taskv1.Task{Id: id, State: failed, SubmittedAt: before(time.Hour), Outcome: &taskv1.Outcome{
			Kind: &taskv1.Outcome_Failure{Failure: &taskv1.Failure{Cause: cause}},
		}}
	}
	reused := &taskv1.Task{
		Id: "job/reused", State: succeeded, ReusedView: 1, SubmittedAt: before(time.Hour),
		Bindings: []*taskv1.Binding{{From: "old"}, {From: "just"}},
	}
	tasks := &clocked{}
	tasks.set(noon, long, silent,
		succeededTask("job/just", time.Minute-time.Second),
		succeededTask("job/old", time.Minute),
		attempted("job/stopped", cancelled, taskv1.AttemptState_ATTEMPT_STATE_CANCELLED, time.Second),
		attempted("job/dropped", cancelled, taskv1.AttemptState_ATTEMPT_STATE_POSTPONED, time.Second),
		&taskv1.Task{Id: "job/never", State: cancelled},
		took, early, lost, after,
		needs("job/needs", "job/just"),
		needs("job/needs-too", "job/needs"),
		needs("job/needs-dropped", "job/dropped"),
		reused,
		&taskv1.Task{Id: "job/at-once", State: succeeded, ReusedView: 1, SubmittedAt: before(time.Second)},
		&taskv1.Task{Id: "job/waits", State: taskv1.State_STATE_READY},
	)
	answer, _ := open(tasks, "/world")
	page := answer.Body.String()
	for id, drawn := range map[string]bool{
		"job": true, "job/silent": false, "job/just": true, "job/old": false, "job/stopped": true,
		"job/dropped": false, "job/never": false, "job/took": true, "job/early": true, "job/lost": false,
		"job/after": false, "job/needs": true, "job/needs-too": true, "job/needs-dropped": false,
		"job/reused": true, "job/at-once": true, "job/waits": false,
	} {
		if strings.Contains(page, `data-task="`+id+`"`) != drawn || strings.Contains(page, `data-unseen="`+id+`"`) == drawn {
			t.Errorf("%s: want it drawn to be %v", id, drawn)
		}
	}
}

func TestTheWorldSaysWhenItMayBeIncomplete(t *testing.T) {
	t.Parallel()
	const incomplete, nothing = "may be incomplete", "Nothing running"
	reported := succeededTask("last", time.Hour)
	reported.Attempts[0].UsageReportedAt = before(time.Second)
	for name, c := range map[string]struct {
		last *taskv1.Task
		want string
	}{
		"old":                   {succeededTask("last", time.Minute), nothing},
		"recent":                {succeededTask("last", time.Second), incomplete},
		"changed lately":        {reported, incomplete},
		"without a time of end": {&taskv1.Task{Id: "last", State: taskv1.State_STATE_CANCELLED}, incomplete},
	} {
		var all []*taskv1.Task
		for _, id := range strings.Fields("a b c d e f g h i") {
			all = append(all, succeededTask(id, time.Hour))
		}
		tasks := &clocked{}
		tasks.set(noon, append(all, c.last)...)
		answer, _ := open(tasks, "/world")
		page := answer.Body.String()
		if !strings.Contains(page, c.want) || strings.Contains(page, incomplete) && strings.Contains(page, nothing) {
			t.Errorf("%s: the page does not say %q alone", name, c.want)
		}
	}
}
