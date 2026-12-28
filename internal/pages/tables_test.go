package pages_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/pages"
)

// long is a scheduler with many tasks, which keeps to the limit of a request.
type long struct {
	taskv1connect.TaskServiceClient
	tasks []*taskv1.Task
	fails bool // Whether one request cannot be read by itself.
}

func (l long) List(_ context.Context, r *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	tasks := l.tasks
	if r.Msg.Root != "" && l.fails {
		return nil, connect.NewError(connect.CodeUnavailable, context.Canceled)
	}
	if limit := int(r.Msg.Limit); limit > 0 {
		tasks = tasks[:min(limit, len(tasks))]
	}
	return connect.NewResponse(&taskv1.ListResponse{ReadAt: timestamppb.New(noon), Tasks: tasks}), nil
}

// tree is a request with this many tasks, the root included.
func tree(root string, size int) []*taskv1.Task {
	tasks := []*taskv1.Task{{Id: root, State: taskv1.State_STATE_READY}}
	for i := range size - 1 {
		tasks = append(tasks, &taskv1.Task{Id: fmt.Sprintf("%s/%d", root, i), State: taskv1.State_STATE_READY})
	}
	return tasks
}

func TestATableShowsOnlyWholeRequests(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		tasks []*taskv1.Task
		rows  int
		more  bool
	}{
		"none":                     {nil, 0, false},
		"as many as fit":           {append(tree("new", 150), tree("old", 50)...), 200, false},
		"the last one is cut":      {append(tree("new", 150), tree("old", 51)...), 150, true},
		"one that is far too long": {tree("new", 300), 300, true},
	} {
		answer, _ := open(long{tasks: test.tasks}, "/tasks")
		body := answer.Body.String()
		if rows := strings.Count(body, "data-task="); rows != test.rows || strings.Contains(body, "Only the latest") != test.more {
			t.Errorf("%s: %d rows, want %d, and older ones left out: %t", name, rows, test.rows, test.more)
		}
	}
	if answer, _ := open(long{tasks: tree("new", 300), fails: true}, "/tasks"); answer.Code != http.StatusServiceUnavailable {
		t.Errorf("a request that cannot be read gave %d, want 503", answer.Code)
	}
}

func TestExecutionTellsWhoWorksFromWhoWentSilent(t *testing.T) {
	t.Parallel()
	attempt := func(worker string, state taskv1.AttemptState, started, deadline time.Duration) *taskv1.Attempt {
		return &taskv1.Attempt{
			Number: 1, Worker: worker, State: state,
			StartedAt: timestamppb.New(noon.Add(started * time.Minute)), Deadline: timestamppb.New(noon.Add(deadline * time.Minute)),
		}
	}
	active, expired := taskv1.AttemptState_ATTEMPT_STATE_ACTIVE, taskv1.AttemptState_ATTEMPT_STATE_EXPIRED
	const sign = `<td class="%s"><i class="lamp" aria-hidden="true"></i><span class="sign">%s</span>`
	running := taskv1.State_STATE_RUNNING
	answer, _ := open(long{tasks: []*taskv1.Task{
		{Id: "held", State: running, Attempts: []*taskv1.Attempt{attempt("bob", expired, -9, -8), attempt("ann", active, -1, 1)}},
		{Id: "lost", State: running, Attempts: []*taskv1.Attempt{attempt("bob", active, -5, 0)}},
		{Id: "rest", State: running, Attempts: []*taskv1.Attempt{
			attempt("eve", taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED, -11, 0), attempt("eve", taskv1.AttemptState_ATTEMPT_STATE_HANDED_OFF, -12, 0),
			attempt("eve", taskv1.AttemptState_ATTEMPT_STATE_FAILED, -13, 0), attempt("eve", taskv1.AttemptState_ATTEMPT_STATE_CANCELLED, -14, 0),
			attempt("eve", taskv1.AttemptState_ATTEMPT_STATE_POSTPONED, -15, 0),
		}},
	}}, "/execution")
	body := strings.Join(strings.Fields(answer.Body.String()), " ")
	workers, runs, _ := strings.Cut(body, `<table id="runs">`)
	for _, want := range []string{
		`<td>ann</td><td><a href="/task?id=held">held</a></td><td>1</td>`,
		`<td>bob</td><td><span class="none">nothing</span></td><td>2</td><td><time datetime="2026-12-27T11:55:00Z">`,
	} {
		if !strings.Contains(workers, want) {
			t.Errorf("the workers do not show %s:\n%s", want, workers)
		}
	}
	rest := runs
	for _, want := range [][]any{ // The latest first.
		{"lit", "running"}, {"dim", "worker went silent"}, {"failed", "expired"},
		{"succeeded", "succeeded"}, {"passed", "handed off"}, {"failed", "failed"}, {"cancelled", "cancelled"}, {"dim", "postponed"},
	} {
		want := fmt.Sprintf(sign, want...)
		_, after, found := strings.Cut(rest, want)
		if !found {
			t.Fatalf("the attempts do not show %s in its place:\n%s", want, runs)
		}
		rest = after
	}
}

func TestManyViewsAreCutShort(t *testing.T) {
	t.Parallel()
	for views, want := range map[int]string{200: "<dd>200</dd>", 201: "<dd>201</dd>"} {
		api := around(&flaky{})
		api.Views = stored{call: func() error { return nil }, views: views}
		get := func(path string) string {
			answer := httptest.NewRecorder()
			pages.Handler(api, "denden", "", nil).ServeHTTP(answer, httptest.NewRequest(http.MethodGet, path, nil))
			return answer.Body.String()
		}
		if body := get("/"); !strings.Contains(body, want) {
			t.Errorf("with %d views, the overview does not show %s:\n%s", views, want, body)
		}
		body := get("/views")
		if rows := strings.Count(body, "data-view="); rows != 200 || strings.Contains(body, "Only the latest 200 of 201 are shown.") != (views > 200) {
			t.Errorf("with %d views, the table has %d rows, want 200 and the rest mentioned", views, rows)
		}
	}
}
