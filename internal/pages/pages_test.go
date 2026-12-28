package pages_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

// flaky is a scheduler with one unfinished and one ended task. It fails at one
// of the calls it gets, counted from 1.
type flaky struct {
	taskv1connect.TaskServiceClient
	failAt, calls int
	// forgets makes it list no tasks for a tree.
	forgets bool
}

func (f *flaky) call() error {
	f.calls++
	if f.calls == f.failAt {
		return connect.NewError(connect.CodeUnavailable, errors.New("secret detail"))
	}
	return nil
}

func (f *flaky) List(_ context.Context, r *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	id := r.Msg.Root
	switch r.Msg.Progress {
	case taskv1.Progress_PROGRESS_UNFINISHED:
		id = "open"
	case taskv1.Progress_PROGRESS_ENDED:
		id = "done"
	}
	response := &taskv1.ListResponse{Tasks: []*taskv1.Task{{Id: id, State: taskv1.State_STATE_READY}}}
	if f.forgets && r.Msg.Root != "" {
		response.Tasks = nil
	}
	return connect.NewResponse(response), f.call()
}

func (f *flaky) History(context.Context, *connect.Request[taskv1.HistoryRequest]) (*connect.Response[taskv1.HistoryResponse], error) {
	return connect.NewResponse(&taskv1.HistoryResponse{}), f.call()
}

func open(tasks taskv1connect.TaskServiceClient, path string) (*httptest.ResponseRecorder, *servertest.Logs) {
	logs, answer := &servertest.Logs{}, httptest.NewRecorder()
	pages.Handler(tasks, "denden", "Den", logs.Logger()).ServeHTTP(answer, httptest.NewRequest(http.MethodGet, path, nil))
	return answer, logs
}

func TestAPageSaysThatDendenCannotBeRead(t *testing.T) {
	t.Parallel()
	for path, calls := range map[string]int{"/": 4, "/task?id=open": 2, "/world": 4, "/world?id=other": 5} {
		for failAt := range calls + 1 {
			answer, _ := open(&flaky{failAt: failAt}, path)
			want := http.StatusServiceUnavailable
			if failAt == 0 {
				want = http.StatusOK
			}
			if !strings.Contains(answer.Body.String(), " · Den</title>") {
				t.Errorf("%s with failing call %d lost the name of the server", path, failAt)
			}
			if answer.Code != want || strings.Contains(answer.Body.String(), "secret") {
				t.Errorf("%s with failing call %d = %d %s, want %d and no detail", path, failAt, answer.Code, answer.Body, want)
			}
		}
	}
}

func TestAPageThatCannotBeWrittenIsLogged(t *testing.T) {
	t.Parallel()
	answer, logs := open(&flaky{forgets: true}, "/")
	if answer.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", answer.Code)
	}
	logs.Wait(t, "a page could not be written", nil)
}

func TestPagesStayAmongThemselves(t *testing.T) {
	t.Parallel()
	for _, path := range []string{"/", "/task?id=open", "/world", "/static/live.js", "/static/world.js", "/static/world.css", "/static/denden.css"} {
		answer, _ := open(&flaky{}, path)
		policy := answer.Header().Get("Content-Security-Policy")
		for _, rule := range []string{"default-src 'none'", "frame-ancestors 'none'", "form-action 'none'", "script-src 'self'"} {
			if !strings.Contains(policy, rule) {
				t.Errorf("%s has the policy %q, want %s", path, policy, rule)
			}
		}
		if answer.Code != http.StatusOK || answer.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s = %d %v, want 200 and nosniff", path, answer.Code, answer.Header())
		}
	}
	answer := httptest.NewRecorder()
	pages.Handler(&flaky{}, "denden", "", nil).ServeHTTP(answer, httptest.NewRequest(http.MethodPost, "/", nil))
	if answer.Code != http.StatusMethodNotAllowed {
		t.Errorf("a POST gave %d, want it refused", answer.Code)
	}
}

func TestTheWorldRefusesWhatIsNotThere(t *testing.T) {
	t.Parallel()
	for _, path := range []string{"/world?id=/x", "/world?id=open/missing", "/world?id=other/missing"} {
		if answer, _ := open(&flaky{}, path); answer.Code != http.StatusNotFound {
			t.Errorf("%s = %d, want 404", path, answer.Code)
		}
	}
}

// changing is a scheduler whose tasks change while a page reads them.
type changing struct {
	taskv1connect.TaskServiceClient
	unfinished, ended, tree []*taskv1.Task
	history                 []*taskv1.Transition
	last                    taskv1.State // Of every tree, if tree is not set.
}

var noon = time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)

func (c changing) List(_ context.Context, r *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	tasks := c.tree
	if tasks == nil {
		tasks = []*taskv1.Task{{Id: r.Msg.Root, State: c.last}}
	}
	switch r.Msg.Progress {
	case taskv1.Progress_PROGRESS_UNFINISHED:
		tasks = c.unfinished
	case taskv1.Progress_PROGRESS_ENDED:
		tasks = c.ended
	}
	return connect.NewResponse(&taskv1.ListResponse{ReadAt: timestamppb.New(noon), Tasks: tasks}), nil
}

func (c changing) History(context.Context, *connect.Request[taskv1.HistoryRequest]) (*connect.Response[taskv1.HistoryResponse], error) {
	return connect.NewResponse(&taskv1.HistoryResponse{Transitions: c.history}), nil
}

func change(to taskv1.State, minute time.Duration) *taskv1.Transition {
	return &taskv1.Transition{Task: "job", To: to, At: timestamppb.New(noon.Add(minute * time.Minute))}
}

func TestARequestThatEndsMeanwhileIsShownOnceInOrder(t *testing.T) {
	t.Parallel()
	ready, done := taskv1.State_STATE_READY, taskv1.State_STATE_SUCCEEDED
	tasks := func(state taskv1.State, ids ...string) (tasks []*taskv1.Task) {
		for _, id := range ids {
			tasks = append(tasks, &taskv1.Task{Id: id, State: state})
		}
		return tasks
	}
	for name, last := range map[string]taskv1.State{"after its tree was read": ready, "before": done} {
		answer, _ := open(changing{
			unfinished: tasks(ready, "first", "second"), ended: tasks(done, "second", "first", "old"), last: last,
		}, "/")
		before, after, _ := strings.Cut(answer.Body.String(), `<section id="done">`)
		var order []string
		for _, part := range strings.Split(after, `data-task="`)[1:] {
			id, _, _ := strings.Cut(part, `"`)
			order = append(order, id)
		}
		if strings.Contains(before, "data-task") || !slices.Equal(order, []string{"second", "first", "old"}) {
			t.Errorf("%s: ended are %q, want each once and in order:\n%s", name, order, answer.Body)
		}
	}
}

func TestAPageForNoTaskIsNotFound(t *testing.T) {
	t.Parallel()
	for _, path := range []string{"/task", "/task?id=", "/task?id=/child"} {
		if answer, _ := open(&flaky{}, path); answer.Code != http.StatusNotFound {
			t.Errorf("%s = %d, want 404", path, answer.Code)
		}
	}
}

func TestATaskPageSaysSinceWhenNoWorkerTookIt(t *testing.T) {
	t.Parallel()
	ready := &taskv1.Task{Id: "job", State: taskv1.State_STATE_READY}
	paused := &taskv1.Task{Id: "job", State: taskv1.State_STATE_READY, NotBefore: timestamppb.New(noon.Add(-2 * time.Minute)), WaitingFor: "a pause"}
	history := []*taskv1.Transition{
		change(taskv1.State_STATE_BLOCKED, 30), // The clock was set back after this.
		change(taskv1.State_STATE_BLOCKED, -30), change(taskv1.State_STATE_READY, -20), change(taskv1.State_STATE_RUNNING, -10),
		change(taskv1.State_STATE_READY, -5), change(taskv1.State_STATE_RUNNING, 1),
	}
	for name, test := range map[string]struct {
		task *taskv1.Task
		want string
	}{
		"ready":         {ready, "since <time datetime=\"2026-12-27T11:55:00Z\">"},
		"after a pause": {paused, "since <time datetime=\"2026-12-27T11:58:00Z\">"},
	} {
		answer, _ := open(changing{tree: []*taskv1.Task{test.task}, history: history}, "/task?id=job")
		body := answer.Body.String()
		if !strings.Contains(body, "the reason is not known, "+test.want) {
			t.Errorf("%s: the page does not say %q:\n%s", name, test.want, body)
		}
		if strings.Contains(body, "12:01:00") || !strings.Contains(body, "11:50:00") {
			t.Errorf("%s: want only the history from before the task was read:\n%s", name, body)
		}
	}
}

func TestSpendingShowsEvenWithoutACap(t *testing.T) {
	t.Parallel()
	spent := &taskv1.Task{Id: "job", Contract: "from.another.version.Study", State: taskv1.State_STATE_SUCCEEDED,
		Attempts: []*taskv1.Attempt{{Usage: &taskv1.Usage{Microdollars: 30_000}}}}
	answer, _ := open(changing{tree: []*taskv1.Task{spent}}, "/task?id=job")
	if want := "$0.0300 spent or set aside of $0.0000"; !strings.Contains(answer.Body.String(), want) {
		t.Errorf("the page does not say %q:\n%s", want, answer.Body)
	}
	if want := "Cost: $0.0300"; !strings.Contains(answer.Body.String(), want) {
		t.Errorf("the page does not say %q:\n%s", want, answer.Body)
	}
}
