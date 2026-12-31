package pages_test

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	planv1 "github.com/davecarr1024/denden/gen/denden/plan/v1"
	"github.com/davecarr1024/denden/gen/denden/plan/v1/planv1connect"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	viewv1 "github.com/davecarr1024/denden/gen/denden/view/v1"
	"github.com/davecarr1024/denden/gen/denden/view/v1/viewv1connect"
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
	id := cmp.Or(r.Msg.Root, "open")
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

// stored is a store with one item and one view. A failing call of its tasks,
// if they are flaky, may be one of its own.
type stored struct {
	knowledgev1connect.KnowledgeServiceClient
	viewv1connect.ViewServiceClient
	planv1connect.PlanServiceClient
	call  func() error
	views int
}

func around(tasks taskv1connect.TaskServiceClient) pages.API {
	s := stored{call: func() error { return nil }, views: 1}
	if f, ok := tasks.(*flaky); ok {
		s.call = f.call
	}
	return pages.API{Tasks: tasks, Knowledge: s, Views: s, Plans: s}
}

func (s stored) ListItems(context.Context, *connect.Request[knowledgev1.ListItemsRequest]) (*connect.Response[knowledgev1.ListItemsResponse], error) {
	return connect.NewResponse(&knowledgev1.ListItemsResponse{Total: 1, Items: []*knowledgev1.VersionSummary{{Ref: &knowledgev1.Ref{Item: "x", Version: 1}}}}), s.call()
}

func (s stored) ListReadings(context.Context, *connect.Request[planv1.ListReadingsRequest]) (*connect.Response[planv1.ListReadingsResponse], error) {
	return connect.NewResponse(&planv1.ListReadingsResponse{}), s.call()
}

func (s stored) GetVersion(context.Context, *connect.Request[knowledgev1.GetVersionRequest]) (*connect.Response[knowledgev1.GetVersionResponse], error) {
	return connect.NewResponse(&knowledgev1.GetVersionResponse{Version: &knowledgev1.Version{Ref: &knowledgev1.Ref{Item: "x", Version: 1}}}), s.call()
}

func (s stored) ListVersions(context.Context, *connect.Request[knowledgev1.ListVersionsRequest]) (*connect.Response[knowledgev1.ListVersionsResponse], error) {
	return connect.NewResponse(&knowledgev1.ListVersionsResponse{}), s.call()
}

func (s stored) ListViews(_ context.Context, r *connect.Request[viewv1.ListViewsRequest]) (*connect.Response[viewv1.ListViewsResponse], error) {
	response := &viewv1.ListViewsResponse{Total: int64(s.views)}
	for i := range min(s.views, int(r.Msg.Limit)) {
		response.Views = append(response.Views, &viewv1.ViewSummary{Id: int64(s.views - i)})
	}
	return connect.NewResponse(response), s.call()
}

func (s stored) GetView(context.Context, *connect.Request[viewv1.GetViewRequest]) (*connect.Response[viewv1.GetViewResponse], error) {
	return connect.NewResponse(&viewv1.GetViewResponse{View: &viewv1.View{}}), s.call()
}

func open(tasks taskv1connect.TaskServiceClient, path string) (*httptest.ResponseRecorder, *servertest.Logs) {
	logs, answer := &servertest.Logs{}, httptest.NewRecorder()
	pages.Handler(around(tasks), "denden", "Den", logs.Logger()).ServeHTTP(answer, httptest.NewRequest(http.MethodGet, path, nil))
	return answer, logs
}

func TestAPageSaysThatDendenCannotBeRead(t *testing.T) {
	t.Parallel()
	for path, calls := range map[string]int{
		"/overview": 7, "/task?id=open": 2, "/tasks": 1, "/execution": 1, "/knowledge": 1, "/views": 1, "/item?name=x": 2, "/view?id=1": 1,
		"/world": 4, "/world?id=other": 5, "/changes": 1, "/for-you": 3, "/bootstrap": 2,
	} {
		for failAt := range calls + 1 {
			answer, _ := open(&flaky{failAt: failAt}, path)
			want := http.StatusServiceUnavailable
			// The overview shows the rest without its two counts, its calls 5 and 6,
			// and For you without the project documents, its call 3.
			if failAt == 0 || path == "/overview" && (failAt == 5 || failAt == 6) || path == "/for-you" && failAt == 3 {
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
	answer, logs := open(&flaky{forgets: true}, "/overview")
	if answer.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", answer.Code)
	}
	logs.Wait(t, "a page could not be written", nil)
}

func TestPagesStayAmongThemselves(t *testing.T) {
	t.Parallel()
	for _, path := range []string{
		"/overview", "/for-you", "/world", "/changes", "/tasks", "/execution", "/knowledge", "/views", "/task?id=open",
		"/static/live.js", "/static/page.js", "/static/world.js", "/static/world.css", "/static/denden.css",
	} {
		answer, _ := open(&flaky{}, path)
		policy := answer.Header().Get("Content-Security-Policy")
		for _, rule := range []string{"default-src 'none'", "frame-ancestors 'none'", "script-src 'self'"} {
			if !strings.Contains(policy, rule) {
				t.Errorf("%s has the policy %q, want %s", path, policy, rule)
			}
		}
		if answer.Code != http.StatusOK || answer.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s = %d %v, want 200 and nosniff", path, answer.Code, answer.Header())
		}
	}
	// Every page may send its forms only here. The policy does not depend on the method.
	for _, path := range []string{"/overview", "/decision?id=open", "/for-you", "/world", "/task?id=open"} {
		answer := httptest.NewRecorder()
		pages.Handler(around(&flaky{}), "denden", "", nil).ServeHTTP(answer, httptest.NewRequest(http.MethodPost, path, nil))
		if !strings.Contains(answer.Header().Get("Content-Security-Policy"), "form-action 'self';") {
			t.Errorf("%s does not keep its forms here", path)
		}
	}
	answer := httptest.NewRecorder()
	pages.Handler(around(&flaky{}), "denden", "", nil).ServeHTTP(answer, httptest.NewRequest(http.MethodPost, "/", nil))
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
		}, "/overview")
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
	for _, path := range []string{"/task", "/task?id=", "/task?id=/child", "/item?name=x&version=new", "/view", "/view?id=x"} {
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

func TestATaskPageSaysHowLongEachAttemptTook(t *testing.T) {
	t.Parallel()
	start := timestamppb.New(noon)
	after := func(d time.Duration) *timestamppb.Timestamp { return timestamppb.New(noon.Add(d)) }
	attempts := []*taskv1.Attempt{
		{Number: 1, StartedAt: start, EndedAt: after(5*time.Minute + 12*time.Second)},
		{Number: 2, StartedAt: start, EndedAt: after(200 * time.Millisecond)},
		{Number: 3, StartedAt: start}, // It still runs.
		{Number: 4, StartedAt: start, EndedAt: after(-time.Minute)},
		{Number: 5, EndedAt: start}, // It has no start.
		{Number: 6, StartedAt: start, EndedAt: after(500 * time.Millisecond)},
	}
	answer, _ := open(changing{tree: []*taskv1.Task{{Id: "job", State: taskv1.State_STATE_RUNNING, Attempts: attempts}}}, "/task?id=job")
	body := answer.Body.String()
	if want := "<th>Ended</th><th>Took</th>"; !strings.Contains(body, want) {
		t.Errorf("the page does not say %q:\n%s", want, body)
	}
	rowOf := func(number int) string {
		_, row, _ := strings.Cut(body, fmt.Sprintf(`<tr data-attempt="%d">`, number))
		row, _, _ = strings.Cut(row, "</tr>")
		return row
	}
	for i, want := range []string{"5m12s", "under 1s", "", "", "", "1s"} {
		cell := "<td></td>"
		if want != "" {
			cell = `<td data-label="Took">` + want + "</td>"
		}
		if row := rowOf(i + 1); !strings.HasSuffix(row, cell) {
			t.Errorf("attempt %d took %q, want %q", i+1, row, want)
		}
	}
	// The cells under Started, Ended and Took of the attempt without a start.
	ended := `<time datetime="2026-12-27T12:00:00Z">2026-12-27T12:00:00Z</time>`
	if row, want := rowOf(5), `<td></td><td data-label="Ended">`+ended+"</td><td></td>"; !strings.HasSuffix(row, want) {
		t.Errorf("the attempt without a start shows %q, want it to end in %q", row, want)
	}
}

func TestSpendingShowsEvenWithoutACap(t *testing.T) {
	t.Parallel()
	spent := &taskv1.Task{Id: "job", Contract: "from.another.version.Study", State: taskv1.State_STATE_SUCCEEDED,
		Attempts: []*taskv1.Attempt{{Build: "0123456789abcdef", Usage: &taskv1.Usage{Microdollars: 30_000}, Models: []string{"<claude>\x1b"}}}}
	answer, _ := open(changing{tree: []*taskv1.Task{spent}}, "/task?id=job")
	if want := "$0.0300 of $0.0000 counted against the cap"; !strings.Contains(answer.Body.String(), want) {
		t.Errorf("the page does not say %q:\n%s", want, answer.Body)
	}
	if want := "Cost: $0.0300"; !strings.Contains(answer.Body.String(), want) {
		t.Errorf("the page does not say %q:\n%s", want, answer.Body)
	}
	if want := `<td data-label="Commit">0123456789ab</td><td data-label="Models">&lt;claude&gt;[U&#43;001B]</td>`; !strings.Contains(answer.Body.String(), want) {
		t.Errorf("the page does not say %q:\n%s", want, answer.Body)
	}
}
