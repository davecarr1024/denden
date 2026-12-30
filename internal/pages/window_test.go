package pages_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
)

// clocked is a scheduler whose tasks and clock a test sets. Its roots are the
// tasks without a slash.
type clocked struct {
	taskv1connect.TaskServiceClient
	mu    sync.Mutex
	now   time.Time
	tasks []*taskv1.Task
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
		root, _, below := strings.Cut(t.Id, "/")
		ended := t.State == taskv1.State_STATE_SUCCEEDED || t.State == taskv1.State_STATE_FAILED || t.State == taskv1.State_STATE_CANCELLED
		wanted := root == r.Msg.Root
		if r.Msg.Root == "" {
			wanted = !below && ended == (r.Msg.Progress == taskv1.Progress_PROGRESS_ENDED)
		}
		if wanted {
			response.Tasks = append(response.Tasks, t)
		}
	}
	return connect.NewResponse(response), nil
}

// running is a task whose lease holds long after noon.
func running(id string) *taskv1.Task {
	return &taskv1.Task{Id: id, State: taskv1.State_STATE_RUNNING, Attempts: []*taskv1.Attempt{{
		Number: 1, Worker: "ann", State: taskv1.AttemptState_ATTEMPT_STATE_ACTIVE,
		StartedAt: timestamppb.New(noon.Add(-time.Hour)), Deadline: timestamppb.New(noon.Add(time.Hour)),
	}}}
}

// done is a task whose one attempt ended it, so long before noon.
func done(id string, ago time.Duration) *taskv1.Task {
	return &taskv1.Task{Id: id, State: taskv1.State_STATE_SUCCEEDED, Attempts: []*taskv1.Attempt{{
		Number: 1, Worker: "ann", State: taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED, EndedAt: timestamppb.New(noon.Add(-ago)),
	}}}
}

// onMap lists the tasks that the world shows, in order.
func onMap(body string) []string {
	var shown []string
	for _, part := range strings.Split(body, `<div class="point `)[1:] {
		_, rest, _ := strings.Cut(part, `data-task="`)
		id, _, _ := strings.Cut(rest, `"`)
		shown = append(shown, id)
	}
	slices.Sort(shown)
	return shown
}

func TestTheWorldKeepsAFinishedTaskForAMinute(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		task  *taskv1.Task
		shown bool
		age   string
	}{
		"just before the end": {done("job", time.Minute-time.Millisecond), true, `data-age="59"`},
		"at the end":          {done("job", time.Minute), false, ""},
		"long ago":            {done("job", time.Hour), false, ""},
		"long at work":        {running("job"), true, ""},
	} {
		world := &clocked{}
		world.set(noon, test.task)
		for range 2 { // A repeated reading, or a reload, says the same.
			answer, _ := open(world, "/world")
			body := answer.Body.String()
			if got := len(onMap(body)) == 1; got != test.shown {
				t.Errorf("%s: shown is %v, want %v:\n%s", name, got, test.shown, body)
			}
			if got := strings.Contains(body, "Nothing running."); got == test.shown {
				t.Errorf("%s: saying that nothing runs is %v", name, got)
			}
			if !strings.Contains(body, test.age) || test.age == "" && strings.Contains(body, "data-age") {
				t.Errorf("%s: want the age %q:\n%s", name, test.age, body)
			}
		}
	}
}

func TestTheWorldTakesAFinishFromWhatEndedATask(t *testing.T) {
	t.Parallel()
	ago := func(d time.Duration) *timestamppb.Timestamp { return timestamppb.New(noon.Add(-d)) }
	failure := func(cause string) *taskv1.Outcome {
		return &taskv1.Outcome{Kind: &taskv1.Outcome_Failure{Failure: &taskv1.Failure{Cause: cause}}}
	}
	binding := func(from ...string) (all []*taskv1.Binding) {
		for _, f := range from {
			all = append(all, &taskv1.Binding{Field: "sources", From: f})
		}
		return all
	}
	handed := done("job/handed", time.Hour)
	handed.HandedOffTo, handed.Attempts[0].State = "job/handed/next", taskv1.AttemptState_ATTEMPT_STATE_HANDED_OFF
	passed := running("job/passed")
	passed.State, passed.HandedOffTo = taskv1.State_STATE_HANDED_OFF, "job/passed/next"
	passed.Attempts[0].State, passed.Attempts[0].EndedAt = taskv1.AttemptState_ATTEMPT_STATE_HANDED_OFF, ago(0)
	silent := running("job/silent")
	silent.Attempts[0].Deadline = ago(time.Second)
	stopped := done("job/stopped", 0)
	stopped.State, stopped.Attempts[0].State = taskv1.State_STATE_CANCELLED, taskv1.AttemptState_ATTEMPT_STATE_CANCELLED
	// It was cancelled while it waited for another try.
	waited := done("job/waited", 0)
	waited.State, waited.Attempts[0].State = taskv1.State_STATE_CANCELLED, taskv1.AttemptState_ATTEMPT_STATE_EXPIRED

	world := &clocked{}
	world.set(noon,
		running("job"),
		done("job/old", time.Hour), done("job/new", time.Second), stopped, waited,
		handed, done("job/handed/next", time.Second),
		passed, running("job/passed/next"), silent,
		&taskv1.Task{Id: "job/reused", State: taskv1.State_STATE_SUCCEEDED, ReusedView: 1, SubmittedAt: ago(time.Second)},
		&taskv1.Task{Id: "job/reused-old", State: taskv1.State_STATE_SUCCEEDED, ReusedView: 1, SubmittedAt: ago(time.Hour), Bindings: binding("old")},
		&taskv1.Task{Id: "job/reused-later", State: taskv1.State_STATE_SUCCEEDED, ReusedView: 1, SubmittedAt: ago(time.Hour), Bindings: binding("old", "new")},
		// The one that failed ended it, and not the other one.
		&taskv1.Task{Id: "job/needs", State: taskv1.State_STATE_FAILED, Outcome: failure("job/old"), SubmittedAt: ago(time.Hour), Bindings: binding("old", "new")},
		// A question waits, and one input of it is hidden.
		&taskv1.Task{Id: "job/ask", State: taskv1.State_STATE_READY, Human: true, CompleteInput: &anypb.Any{}},
	)
	answer, _ := open(world, "/world")
	want := []string{"job", "job/ask", "job/handed", "job/handed/next", "job/new", "job/passed/next", "job/reused", "job/reused-later", "job/stopped"}
	if got := onMap(answer.Body.String()); !slices.Equal(got, want) {
		t.Errorf("the map shows %q, want %q", got, want)
	}
}

func TestTheWorldSaysWhenItMayBeIncomplete(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		ended int
		last  time.Duration
		want  bool
	}{
		"a full list within the minute":   {10, time.Second, true},
		"a full list that reaches back":   {10, time.Minute, false},
		"a short list within the minute":  {9, time.Second, false},
		"a full list whose last has none": {10, -1, true},
	} {
		var tasks []*taskv1.Task
		for i := range test.ended {
			tasks = append(tasks, done(fmt.Sprint("job-", i), time.Second))
		}
		last := tasks[len(tasks)-1]
		if test.last < 0 {
			last.Attempts[0].EndedAt = nil
		} else {
			last.Attempts[0].EndedAt = timestamppb.New(noon.Add(-test.last))
		}
		world := &clocked{}
		world.set(noon, tasks...)
		answer, _ := open(world, "/world")
		if got := strings.Contains(answer.Body.String(), "may be incomplete"); got != test.want {
			t.Errorf("%s: says that it may be incomplete: %v, want %v", name, got, test.want)
		}
	}
}
