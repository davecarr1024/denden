package pages_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/project"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/task"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	"github.com/davecarr1024/denden/internal/upkeep"
)

// holding is a scheduler with requests that are made up. What is broken fails:
// "history", "hanging history", or "last", the list of the one that ended last.
type holding struct {
	taskv1connect.TaskServiceClient
	tasks   []*taskv1.Task
	history []*taskv1.Transition
	broken  string
}

var errHolding = connect.NewError(connect.CodeUnavailable, errors.New("secret detail"))

func (h holding) List(_ context.Context, r *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	if h.broken == "last" && r.Msg.Progress == taskv1.Progress_PROGRESS_ENDED && r.Msg.Limit == 200 {
		return nil, errHolding
	}
	response := &taskv1.ListResponse{ReadAt: timestamppb.New(noon)}
	for _, one := range h.tasks {
		root := !strings.Contains(one.Id, "/")
		var listed bool
		switch r.Msg.Progress {
		case taskv1.Progress_PROGRESS_UNFINISHED:
			listed = root && !task.Final(one.State)
		case taskv1.Progress_PROGRESS_ENDED:
			listed = root && task.Final(one.State)
		default:
			listed = task.Root(one.Id) == r.Msg.Root
		}
		if listed {
			response.Tasks = append(response.Tasks, one)
		}
	}
	return connect.NewResponse(response), nil
}

func (h holding) History(ctx context.Context, r *connect.Request[taskv1.HistoryRequest]) (*connect.Response[taskv1.HistoryResponse], error) {
	switch h.broken {
	case "hanging history":
		<-ctx.Done()
		return nil, errHolding
	case "history":
		return nil, errHolding
	}
	response := &taskv1.HistoryResponse{}
	for _, change := range h.history {
		if task.Root(change.Task) == r.Msg.Root {
			response.Transitions = append(response.Transitions, change)
		}
	}
	return connect.NewResponse(response), nil
}

// ready adds a task that has been ready for so many minutes.
func (h *holding) ready(one *taskv1.Task, minutes int) {
	one.State = taskv1.State_STATE_READY
	h.tasks = append(h.tasks, one)
	h.history = append(h.history, &taskv1.Transition{Task: one.Id, To: one.State, At: timestamppb.New(noon.Add(-time.Duration(minutes) * time.Minute))})
}

func (h *holding) runs(id string) {
	h.tasks = append(h.tasks, &taskv1.Task{Id: id, State: taskv1.State_STATE_RUNNING, Attempts: []*taskv1.Attempt{{
		Number: 1, State: taskv1.AttemptState_ATTEMPT_STATE_ACTIVE, StartedAt: timestamppb.New(noon), Deadline: timestamppb.New(noon.Add(time.Hour)),
	}}})
}

// sectionOf is what the overview says first, or "" if it leaves that out.
func sectionOf(t *testing.T, api pages.API) string {
	t.Helper()
	answer := httptest.NewRecorder()
	pages.Handler(api, "denden", "", (&servertest.Logs{}).Logger()).ServeHTTP(answer, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/overview", nil))
	body := answer.Body.String()
	if answer.Code != http.StatusOK || strings.Contains(body, "secret") || !strings.Contains(body, `<dl class="stats">`) {
		t.Fatalf("status = %d, want the rest of the page as usual and no detail:\n%s", answer.Code, body)
	}
	before, _, _ := strings.Cut(body, `<dl class="stats">`)
	_, section, _ := strings.Cut(before, `<section id="pace"`)
	return section
}

func expectSection(t *testing.T, section string, want ...string) {
	t.Helper()
	rest := section
	for _, one := range want {
		var found bool
		if _, rest, found = strings.Cut(rest, one); !found {
			t.Errorf("the section does not say %q in its place:\n%s", one, section)
			return
		}
	}
}

func TestTheOverviewSaysThatDendenIsStopped(t *testing.T) {
	t.Parallel()
	api := around(holding{})
	api.Stopping = func(context.Context) (bool, time.Time, error) { return true, noon.Add(30 * time.Second), nil }
	expectSection(t, sectionOf(t, api), `<a href="/stop">Denden is stopped</a>, since <time datetime="2026-12-27T12:00:00Z">`)
}

func TestTheOverviewSaysThatNothingIsAsked(t *testing.T) {
	t.Parallel()
	done := holding{
		tasks:   []*taskv1.Task{{Id: "old", Contract: develop.WriteChange.Name, State: taskv1.State_STATE_SUCCEEDED}},
		history: []*taskv1.Transition{{Task: "old", To: taskv1.State_STATE_SUCCEEDED, At: timestamppb.New(noon)}},
	}
	api := around(done)
	api.Stopping = func(context.Context) (bool, time.Time, error) { return false, noon, nil }
	expectSection(t, sectionOf(t, api), "Nothing is asked of Denden. The last request ended <time datetime=\"2026-12-27T12:00:00Z\">",
		`<a href="/world?id=old">Writing the change</a>`)

	done.history = nil
	expectSection(t, sectionOf(t, around(done)), "The last request ended at a time that is not recorded")

	section := sectionOf(t, around(holding{}))
	expectSection(t, section, "Nothing is asked of Denden.</p>")
}

func TestDendensOwnUpkeepIsNoRequest(t *testing.T) {
	t.Parallel()
	h := holding{}
	h.runs("reads")
	h.tasks[0].Contract = project.ReconcileDocuments.Name
	h.tasks = append(h.tasks,
		&taskv1.Task{Id: "records", Contract: project.RecordHelp.Name, State: taskv1.State_STATE_SUCCEEDED},
		&taskv1.Task{Id: "lessons", Contract: publish.KeepLessons.Name, State: taskv1.State_STATE_SUCCEEDED},
		&taskv1.Task{Id: "aligned", Contract: upkeep.ReviewAlignment.Name, State: taskv1.State_STATE_SUCCEEDED},
		&taskv1.Task{Id: "pieces", Contract: upkeep.CheckPieces.Name, State: taskv1.State_STATE_SUCCEEDED},
		&taskv1.Task{Id: "old", Contract: develop.WriteChange.Name, State: taskv1.State_STATE_SUCCEEDED, SubmittedAt: timestamppb.New(noon.Add(-30 * time.Hour))})
	h.history = []*taskv1.Transition{
		{Task: "lessons", To: taskv1.State_STATE_SUCCEEDED, At: timestamppb.New(noon)},
		{Task: "records", To: taskv1.State_STATE_SUCCEEDED, At: timestamppb.New(noon)},
		{Task: "aligned", To: taskv1.State_STATE_SUCCEEDED, At: timestamppb.New(noon)},
		{Task: "pieces", To: taskv1.State_STATE_SUCCEEDED, At: timestamppb.New(noon)},
		{Task: "old", To: taskv1.State_STATE_SUCCEEDED, At: timestamppb.New(noon.Add(-time.Hour))},
	}
	want := `Nothing is asked of Denden. The last request ended <time datetime="2026-12-27T11:00:00Z">`
	expectSection(t, sectionOf(t, around(h)), want, `/world?id=old"`)
	section := bootstrapOf(t, around(h))()
	expectSection(t, section, want, "No cause cost ten minutes", "<p>Nothing was asked for 1 h 0 min of these 24 hours.</p>", "Ask for something.")
}

func TestTheOverviewSaysWhatHoldsWorkBack(t *testing.T) {
	t.Parallel()
	h := holding{}
	text, err := anypb.New(&changev1.DevelopChangeRequest{Request: &changev1.ChangeRequest{Text: "<b>bold</b>"}})
	if err != nil {
		t.Fatal(err)
	}
	h.ready(&taskv1.Task{Id: "marked", Contract: develop.WriteChange.Name, Input: text}, 40)
	for i := range 5 {
		h.ready(&taskv1.Task{Id: fmt.Sprintf("write-%d", i), Contract: develop.WriteChange.Name}, 30)
	}
	h.ready(&taskv1.Task{Id: "ask", Human: true}, 125)
	h.ready(&taskv1.Task{Id: "plan", MonthlyHeldMicrodollars: 1, NotBefore: timestamppb.New(noon.Add(time.Hour))}, 0)
	h.ready(&taskv1.Task{Id: "plan-later", MonthlyHeldMicrodollars: 1, NotBefore: timestamppb.New(noon.Add(2 * time.Hour))}, 0)
	h.ready(&taskv1.Task{Id: "publish", Contract: publish.PublishChange.Name}, 3)
	h.runs("busy")
	expectSection(t, sectionOf(t, around(h)),
		`class="cause first"><p>6 requests wait for a free writer, the longest for 40 min</p>`,
		`<a href="/world?id=marked">&lt;b&gt;bold&lt;/b&gt;</a>`, `<li class="why">and 1 more</li>`,
		`class="cause"><p>2 requests wait for a plan&#39;s limit or money, the longest for under 1 min, the first can go on at <time datetime="2026-12-27T13:00:00Z">`,
		`<p>1 request waits for you, for 2 h 5 min</p>`,
		`<p>1 request waits for another free worker, for 3 min</p>`)
}

func TestTheOverviewSaysThatNothingHoldsWorkBack(t *testing.T) {
	t.Parallel()
	h := holding{}
	h.ready(&taskv1.Task{Id: "new", Contract: develop.WriteChange.Name}, 0)
	expectSection(t, sectionOf(t, around(h)), "No request is at work right now, and none has a wait to name.")
	h.runs("one")
	expectSection(t, sectionOf(t, around(h)), "Nothing holds work back. 1 request is at work.")
	h.runs("two")
	expectSection(t, sectionOf(t, around(h)), "Nothing holds work back. 2 requests are at work.")
}

func TestTheOverviewSaysWhenItDoesNotKnowWhatHoldsWorkBack(t *testing.T) {
	t.Parallel()
	open := holding{}
	open.ready(&taskv1.Task{Id: "job"}, 5)
	ended := holding{tasks: []*taskv1.Task{{Id: "old", State: taskv1.State_STATE_SUCCEEDED}}}
	for name, test := range map[string]struct {
		tasks  holding
		broken string
		stop   error
	}{
		"a history fails":        {tasks: open, broken: "history"},
		"a history hangs":        {tasks: open, broken: "hanging history"},
		"the stop fails":         {tasks: open, stop: errHolding},
		"the last one fails":     {tasks: ended, broken: "last"},
		"the last history fails": {tasks: ended, broken: "history"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			test.tasks.broken = test.broken
			api := around(test.tasks)
			api.Stopping = func(context.Context) (bool, time.Time, error) { return false, noon, test.stop }
			section := sectionOf(t, api)
			expectSection(t, section, "What holds work back is not known now.")
			if strings.Contains(section, "Nothing") {
				t.Errorf("it says more than it knows:\n%s", section)
			}
		})
	}
}

func TestTheOverviewLeavesTheSectionOutWhileDenIsUpdating(t *testing.T) {
	t.Parallel()
	api := around(holding{})
	api.Updating = func(context.Context) (bool, time.Time, error) { return true, noon, nil }
	if section := sectionOf(t, api); section != "" {
		t.Errorf("the section is shown:\n%s", section)
	}
}
