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

func TestTheWorldFadesARequestAsAWhole(t *testing.T) {
	t.Parallel()
	// The parts ended long before the request did, or have not ended.
	waits := &taskv1.Task{Id: "job/next", State: taskv1.State_STATE_BLOCKED, Bindings: []*taskv1.Binding{{Field: "sources", From: "part"}}}
	for name, test := range map[string]struct {
		root  *taskv1.Task
		shown int
		ages  int
	}{
		"it goes on":      {running("job"), 3, 0},
		"it just ended":   {done("job", 20*time.Second), 3, 4}, // The request and each task.
		"it ended before": {done("job", time.Minute), 0, 0},
	} {
		world := &clocked{}
		world.set(noon, test.root, done("job/part", time.Hour), waits)
		answer, _ := open(world, "/world")
		body := answer.Body.String()
		if got := len(onMap(body)); got != test.shown {
			t.Errorf("%s: %d tasks are shown, want %d:\n%s", name, got, test.shown, body)
		}
		if got := strings.Count(body, `data-age="20"`); got != test.ages || test.ages == 0 && strings.Contains(body, "data-age") {
			t.Errorf("%s: %d things have the age, want %d:\n%s", name, got, test.ages, body)
		}
	}
}

func TestTheWorldSaysWhatARequestWaitsFor(t *testing.T) {
	t.Parallel()
	blocked := &taskv1.Task{Id: "job/b", State: taskv1.State_STATE_BLOCKED, Bindings: []*taskv1.Binding{{Field: "sources", From: "a"}}}
	ready := &taskv1.Task{Id: "job/a", State: taskv1.State_STATE_READY}
	question := &taskv1.Task{Id: "job/ask", State: taskv1.State_STATE_READY, Human: true, CompleteInput: &anypb.Any{}}
	passed := &taskv1.Task{Id: "job", State: taskv1.State_STATE_HANDED_OFF, HandedOffTo: "job/b"}
	for name, test := range map[string]struct {
		tasks []*taskv1.Task
		want  []string
	}{
		"a worker":            {[]*taskv1.Task{passed, ready, blocked}, []string{`job/a</span>, ready:`}},
		"a question is first": {[]*taskv1.Task{passed, ready, blocked, question}, []string{`job/ask</span>, waits for you:`, "(1 more task waits too)"}},
		"something runs":      {[]*taskv1.Task{running("job"), ready}, nil},
	} {
		world := &clocked{}
		world.set(noon, test.tasks...)
		answer, _ := open(world, "/world")
		body := answer.Body.String()
		if got := strings.Contains(body, "nothing runs"); got != (test.want != nil) {
			t.Errorf("%s: says that nothing runs: %v:\n%s", name, got, body)
		}
		for _, want := range test.want {
			if !strings.Contains(body, want) {
				t.Errorf("%s: want %q:\n%s", name, want, body)
			}
		}
	}
}

func TestTheWorldDrawsOnlySoManyTasksOfARequest(t *testing.T) {
	t.Parallel()
	tasks := []*taskv1.Task{running("job")}
	for i := range 41 {
		tasks = append(tasks, done(fmt.Sprint("job/part-", i), time.Second))
	}
	// Both were submitted last.
	tasks = append(tasks, running("job/at-work"),
		&taskv1.Task{Id: "job/ask", State: taskv1.State_STATE_READY, Human: true, CompleteInput: &anypb.Any{}})
	world := &clocked{}
	world.set(noon, tasks...)
	answer, _ := open(world, "/world")
	body := answer.Body.String()
	shown := onMap(body)
	if len(shown) != 40 || !slices.Contains(shown, "job/ask") || !slices.Contains(shown, "job/at-work") {
		t.Errorf("the map shows %q", shown)
	}
	if !strings.Contains(body, "4 other tasks not drawn") {
		t.Errorf("the name does not say what is left out:\n%s", body)
	}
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
	handed := done("handed", time.Hour)
	handed.HandedOffTo, handed.Attempts[0].State = "handed/next", taskv1.AttemptState_ATTEMPT_STATE_HANDED_OFF
	passed := running("passed")
	passed.State, passed.HandedOffTo = taskv1.State_STATE_HANDED_OFF, "passed/next"
	passed.Attempts[0].State, passed.Attempts[0].EndedAt = taskv1.AttemptState_ATTEMPT_STATE_HANDED_OFF, ago(0)
	silent := running("silent")
	silent.Attempts[0].Deadline = ago(time.Second)
	stopped := done("stopped", 0)
	stopped.State, stopped.Attempts[0].State = taskv1.State_STATE_CANCELLED, taskv1.AttemptState_ATTEMPT_STATE_CANCELLED
	// It was cancelled while it waited for another try.
	waited := done("waited", 0)
	waited.State, waited.Attempts[0].State = taskv1.State_STATE_CANCELLED, taskv1.AttemptState_ATTEMPT_STATE_EXPIRED
	// later is a request that handed its work to a task with siblings, and
	// ended when that one did.
	later := func(id string, end *taskv1.Task) []*taskv1.Task {
		end.Id, end.SubmittedAt = id+"/end", ago(time.Hour)
		return []*taskv1.Task{
			{Id: id, State: end.State, HandedOffTo: end.Id},
			done(id+"/old", time.Hour), done(id+"/new", time.Second), end,
		}
	}

	world := &clocked{}
	world.set(noon, slices.Concat([]*taskv1.Task{
		running("job"),
		done("old", time.Hour), done("new", time.Second), stopped, waited,
		handed, done("handed/next", time.Second),
		passed, running("passed/next"), silent,
		{Id: "reused", State: taskv1.State_STATE_SUCCEEDED, ReusedView: 1, SubmittedAt: ago(time.Second)},
		// A question waits.
		{Id: "ask", State: taskv1.State_STATE_READY, Human: true, CompleteInput: &anypb.Any{}},
	},
		later("reused-old", &taskv1.Task{State: taskv1.State_STATE_SUCCEEDED, ReusedView: 1, Bindings: binding("old")}),
		later("reused-later", &taskv1.Task{State: taskv1.State_STATE_SUCCEEDED, ReusedView: 1, Bindings: binding("old", "new")}),
		// The one that failed ended it, and not the other one.
		later("needs", &taskv1.Task{State: taskv1.State_STATE_FAILED, Outcome: failure("needs/old"), Bindings: binding("old", "new")}),
	)...)
	answer, _ := open(recorded{clocked: world}, "/world")
	want := []string{"ask", "handed", "handed/next", "job", "new", "passed", "passed/next", "reused",
		"reused-later", "reused-later/end", "reused-later/new", "reused-later/old", "silent", "stopped"}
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
