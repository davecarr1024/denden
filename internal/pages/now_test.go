package pages_test

import (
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
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/publish"
	reviewing "github.com/davecarr1024/denden/internal/review"
	"github.com/davecarr1024/denden/internal/testkit/browser"
)

// filtering is a scheduler that lists as the real one does. Its roots are in the
// order of their latest change.
type filtering struct {
	taskv1connect.TaskServiceClient
	tasks   []*taskv1.Task
	history map[string][]*taskv1.Transition
	broken  map[string]bool
	calls   *[]string
}

func newFiltering() filtering {
	return filtering{history: map[string][]*taskv1.Transition{}, broken: map[string]bool{}, calls: &[]string{}}
}

func (f filtering) call(what string) error {
	*f.calls = append(*f.calls, what)
	if f.broken[what] {
		return connect.NewError(connect.CodeUnavailable, errors.New("secret detail"))
	}
	return nil
}

func (f filtering) List(_ context.Context, r *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	what, keep := "all", func(t *taskv1.Task) bool { return !strings.Contains(t.Id, "/") }
	switch {
	case r.Msg.Root != "":
		what, keep = "tree "+r.Msg.Root, func(t *taskv1.Task) bool {
			root, _, _ := strings.Cut(t.Id, "/")
			return root == r.Msg.Root
		}
	case r.Msg.WaitingForPerson:
		what, keep = "waiting", func(t *taskv1.Task) bool { return t.Human && t.State == taskv1.State_STATE_READY }
	case r.Msg.State == taskv1.State_STATE_RUNNING:
		what, keep = "running", func(t *taskv1.Task) bool { return t.State == taskv1.State_STATE_RUNNING }
	case r.Msg.Progress == taskv1.Progress_PROGRESS_UNFINISHED:
		what = "open"
		keep = func(t *taskv1.Task) bool {
			return !strings.Contains(t.Id, "/") && t.State != taskv1.State_STATE_SUCCEEDED &&
				t.State != taskv1.State_STATE_FAILED && t.State != taskv1.State_STATE_CANCELLED
		}
	}
	response := &taskv1.ListResponse{ReadAt: timestamppb.New(noon)}
	for _, t := range f.tasks {
		if keep(t) {
			response.Tasks = append(response.Tasks, t)
		}
	}
	return connect.NewResponse(response), f.call(what)
}

func (f filtering) History(_ context.Context, r *connect.Request[taskv1.HistoryRequest]) (*connect.Response[taskv1.HistoryResponse], error) {
	return connect.NewResponse(&taskv1.HistoryResponse{Transitions: f.history[r.Msg.Root]}), f.call("history " + r.Msg.Root)
}

// proposing adds a request for a proposal that handed off to one task.
func (f *filtering) proposing(t *testing.T, id, wish string, step *taskv1.Task) {
	t.Helper()
	step.Id = id + "/step"
	f.tasks = append(f.tasks, &taskv1.Task{
		Id: id, Contract: propose.Propose.Name, State: taskv1.State_STATE_HANDED_OFF, Attempts: []*taskv1.Attempt{{}},
		Input: packed(t, &proposalv1.ProposeRequest{Wish: wish}),
	}, step)
}

// over adds a request that ended so long before noon.
func (f *filtering) over(root *taskv1.Task, before time.Duration) {
	f.tasks = append(f.tasks, root)
	f.history[root.Id] = []*taskv1.Transition{{Task: root.Id, To: root.State, At: timestamppb.New(noon.Add(-before))}}
}

func asksYou() *taskv1.Task {
	return &taskv1.Task{Contract: decision.Decide.Name, Human: true, State: taskv1.State_STATE_READY}
}

func atWork() *taskv1.Task {
	return &taskv1.Task{Contract: develop.WriteChange.Name, State: taskv1.State_STATE_RUNNING,
		Attempts: []*taskv1.Attempt{{Worker: "ann", Deadline: timestamppb.New(noon.Add(time.Minute))}}}
}

func checking() *taskv1.Task {
	return &taskv1.Task{Contract: publish.CheckChange.Name, State: taskv1.State_STATE_READY,
		NotBefore: timestamppb.New(noon.Add(time.Minute)), WaitingFor: "GitHub"}
}

func nowSection(t *testing.T, f filtering) string {
	t.Helper()
	answer, _ := open(f, "/changes")
	_, after, found := strings.Cut(answer.Body.String(), `<section id="now">`)
	part, _, ends := strings.Cut(after, "</section>")
	if answer.Code != http.StatusOK || !found || !ends || strings.Contains(answer.Body.String(), "secret") {
		t.Fatalf("status = %d, want what is happening:\n%s", answer.Code, answer.Body)
	}
	return part
}

func inOrder(t *testing.T, part string, wants ...string) {
	t.Helper()
	at := 0
	for _, want := range wants {
		i := strings.Index(part[at:], want)
		if i < 0 {
			t.Fatalf("%q is not there, or not in its place:\n%s", want, part)
		}
		at += i + len(want)
	}
}

func TestTheChangesSayWhereEachOpenRequestStands(t *testing.T) {
	t.Parallel()
	f := newFiltering()
	f.proposing(t, "check", "Same name", checking())
	f.proposing(t, "held", "Same name", &taskv1.Task{Contract: develop.WriteChange.Name, State: taskv1.State_STATE_READY, MonthlyHeldMicrodollars: 1})
	f.tasks = append(f.tasks, asking(t, "run", "Write it", taskv1.State_STATE_HANDED_OFF))
	f.tasks[len(f.tasks)-1].Attempts = []*taskv1.Attempt{{}}
	step := atWork()
	step.Id = "run/write"
	f.tasks = append(f.tasks, step)
	f.proposing(t, "ask", "Ask me", asksYou())

	part := nowSection(t, f)
	inOrder(t, part,
		`<a href="/task?id=ask">Ask me</a>: <span class="sign asks">waits for you</span> Waiting for your decision`,
		`<a href="#change-run">Write it</a>: <span class="sign lit">running</span> Writing the change</li>`,
		`Same name <span class="sr">check</span></a>: <span class="sign dim">postponed</span> Waiting for GitHub&#39;s check`,
		"because of GitHub",
		`Same name <span class="sr">held</span></a>: <span class="sign dim">held up</span>`,
		"held by the monthly budget",
	)
	if strings.Contains(part, "Nothing runs") || strings.Contains(part, "Open requests with no line") {
		t.Errorf("something runs, and all have a line:\n%s", part)
	}
	// The list below read the tree of the change, which is not read again.
	if n := len(slices.DeleteFunc(slices.Clone(*f.calls), func(c string) bool { return c != "tree run" })); n != 1 {
		t.Errorf("the tree was read %d times: %q", n, *f.calls)
	}
}

func TestOnlySevenOpenRequestsHaveALine(t *testing.T) {
	t.Parallel()
	f := newFiltering()
	for i := range 7 {
		f.proposing(t, fmt.Sprintf("wait-%d", i), fmt.Sprintf("Wait %d", i), checking())
	}
	f.proposing(t, "run", "Runs", atWork())
	f.proposing(t, "ask", "Asks", asksYou())
	part := nowSection(t, f)
	inOrder(t, part, ">Asks</a>", ">Runs</a>", ">Wait 0</a>", ">Wait 4</a>", "Open requests with no line here: 2 more.")
	trees := slices.DeleteFunc(slices.Clone(*f.calls), func(c string) bool { return !strings.HasPrefix(c, "tree ") })
	if strings.Count(part, "<li>") != 7 || len(trees) != 7 || strings.Contains(part, "Nothing runs") {
		t.Errorf("want 7 lines and as many trees, not %q:\n%s", trees, part)
	}
	for _, broken := range []string{"waiting", "running"} {
		f.broken = map[string]bool{broken: true}
		shows(t, nowSection(t, f), "Denden cannot read the open requests now.", "Nothing ended.")
	}
}

func TestTheChangesSayWhatEndedLately(t *testing.T) {
	t.Parallel()
	succeeded := taskv1.State_STATE_SUCCEEDED
	ended := func(id, contract string, value *anypb.Any) *taskv1.Task {
		return &taskv1.Task{Id: id, Contract: contract, State: succeeded,
			Outcome: &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: value}}}
	}
	decided := func(approved bool) *anypb.Any {
		return packed(t, &proposalv1.Decided{Approved: approved, Proposal: &proposalv1.Proposal{Steps: []*proposalv1.Step{{}, {}}}})
	}
	other := packed(t, &structpb.Struct{})
	failed := asking(t, "failed", "Failed", taskv1.State_STATE_FAILED)
	failed.Outcome = &taskv1.Outcome{Kind: &taskv1.Outcome_Failure{Failure: &taskv1.Failure{Explanation: "the check never passed"}}}

	for name, test := range map[string]struct {
		root *taskv1.Task
		want string
	}{
		"landed": {developed(t, "a", "A", &changev1.Developed{Landing: &changev1.Landing{Commit: "0123456789abcdef"}}), "landed as 0123456789ab"},
		"left":   {developed(t, "a", "A", &changev1.Developed{End: pulled(7, "")}), "left for a person to land: pull request #7"},
		"stopped": {developed(t, "a", "A", &changev1.Developed{End: stopped(changev1.Developed_STOPPED_ROUND_LIMIT)}),
			"ended without a result: the last round that was allowed still failed the check"},
		"nothing opened":   {developed(t, "a", "A", &changev1.Developed{}), "ended without a result: no pull request was opened"},
		"a landing":        {ended("a", publish.LandChange.Name, packed(t, &changev1.Landing{Commit: "abc"})), "landed as abc"},
		"no landing":       {ended("a", publish.LandChange.Name, packed(t, &changev1.Landing{})), "left for a person to land"},
		"yes":              {ended("a", propose.Propose.Name, decided(true)), "the proposal was answered with yes, with 2 steps"},
		"no":               {ended("a", propose.Propose.Name, decided(false)), "ended well without a change: the proposal was not approved"},
		"review":           {ended("a", reviewing.ReviewChange.Name, other), "ended well without a change: the review gave its findings"},
		"unreadable":       {ended("a", develop.DevelopChange.Name, other), "ended well, and what it came to cannot be read"},
		"another":          {ended("a", "another", other), "ended well without a change</li>"},
		"failed":           {failed, "ended without a result, failed: the check never passed"},
		"without a reason": {asking(t, "a", "A", taskv1.State_STATE_CANCELLED), "ended without a result, cancelled: no reason was recorded"},
	} {
		f := newFiltering()
		f.over(test.root, time.Hour)
		part := nowSection(t, f)
		if !strings.Contains(part, test.want) || strings.Contains(part, "does not reach back") {
			t.Errorf("%s: want %q and a whole reading:\n%s", name, test.want, part)
		}
	}
}

func TestTheChangesKeepToTheLastDay(t *testing.T) {
	t.Parallel()
	// Not changes, whose histories the list below reads for itself.
	done := func(id string) *taskv1.Task {
		root := asking(t, id, id, taskv1.State_STATE_CANCELLED)
		root.Contract = "another"
		return root
	}
	f := newFiltering()
	f.over(done("earlier"), 2*time.Hour)
	worked := done("latest")
	worked.Attempts = []*taskv1.Attempt{{}}
	f.over(worked, time.Hour)
	// It ended before the day, and only something below it changed since.
	f.over(done("late"), 30*time.Hour)
	f.history["late"] = append(f.history["late"], &taskv1.Transition{Task: "late/x", At: timestamppb.New(noon)})
	f.over(done("old"), 25*time.Hour)
	f.over(done("older"), 26*time.Hour)
	part := nowSection(t, f)
	inOrder(t, part, ">latest</a>", ">earlier</a>")
	if strings.Count(part, "<li>") != 2 || strings.Contains(part, "does not reach back") || slices.Contains(*f.calls, "history older") {
		t.Errorf("want the two of the last day, and no more read:\n%s\n%q", part, *f.calls)
	}

	f = newFiltering()
	f.tasks = append(f.tasks, done("undated"))
	shows(t, nowSection(t, f), "None among those that were read.", "does not reach back 24 hours")

	f = newFiltering()
	for i := range 11 {
		f.over(done(fmt.Sprintf("job-%02d", i)), time.Duration(i)*time.Minute)
	}
	part = nowSection(t, f)
	shows(t, part, "does not reach back 24 hours")
	if n := strings.Count(part, "<li>"); n != 10 || slices.Contains(*f.calls, "history job-10") {
		t.Errorf("%d lines, want 10:\n%s", n, part)
	}
}

func TestWhatCannotBeReadTakesAwayOnlyItsOwnLine(t *testing.T) {
	t.Parallel()
	f := newFiltering()
	f.proposing(t, "lost", "Lost", checking())
	f.proposing(t, "kept", "Kept", checking())
	f.over(asking(t, "undated", "Undated", taskv1.State_STATE_CANCELLED), time.Hour)
	f.broken["tree lost"], f.broken["history undated"] = true, true
	part := nowSection(t, f)
	shows(t, part,
		">Lost</a>: Denden cannot read where this request stands.",
		">Kept</a>: <span",
		"no reason was recorded. Denden cannot read when it ended.",
	)
	// What cannot be read may be running.
	if strings.Contains(part, "Nothing runs") {
		t.Errorf("nothing is known to be idle:\n%s", part)
	}
	f.broken = map[string]bool{"open": true}
	shows(t, nowSection(t, f), "Denden cannot read the open requests now.", ">Undated</a>")
}

func TestThatNothingRunsIsSaidOnce(t *testing.T) {
	t.Parallel()
	f := newFiltering()
	shows(t, nowSection(t, f), "<p>Nothing runs, and no request is open.</p>", "Nothing ended.")
	f.proposing(t, "one", "One", checking())
	f.proposing(t, "two", "Two", asksYou())
	part := nowSection(t, f)
	shows(t, part, "<p>Nothing runs.</p>")
	if n := strings.Count(strings.ToLower(part), "nothing runs"); n != 1 {
		t.Errorf("said %d times:\n%s", n, part)
	}
}

func TestALineLeadsToItsDetails(t *testing.T) {
	t.Parallel()
	f := newFiltering()
	f.tasks = append(f.tasks, asking(t, "change", "A change", taskv1.State_STATE_READY))
	f.proposing(t, "wish", "A wish", checking())
	server := httptest.NewServer(pages.Handler(around(f), "denden", "", nil))
	t.Cleanup(server.Close)

	for _, screen := range []string{"mouse", "finger"} {
		tab := browser.Open(t, server.URL+"/changes")
		press := tab.Click
		if screen == "finger" {
			tab.Phone(390, 844)
			press = tab.Tap
		} else {
			tab.Resize(1280, 800)
		}
		follow := func(selector string) {
			browser.Eval[bool](tab, fmt.Sprintf(`(document.querySelector(%q).scrollIntoView({block: "center"}), true)`, selector))
			press(tab.Middle(selector))
		}
		follow(`#now-open a[href="#change-change"]`)
		tab.Wait(`location.hash === "#change-change" && document.querySelector("#change-change").getBoundingClientRect().top < innerHeight`)
		follow(`#now-open a[href="/task?id=wish"]`)
		tab.Arrives("/task")
	}
}

func TestTheBoardCountsNothingAfterTheDayOfItsReading(t *testing.T) {
	t.Parallel()
	midnight := noon.Add(12 * time.Hour)
	knowledge := &ledger{versions: []*anypb.Any{helpVersion(t,
		alone(1, daysAgo(6), "wish-a"),
		alone(2, midnight.Add(time.Second), "wish-b"),
	)}}
	today := noon
	api := around(dated{today: &today})
	api.Knowledge = knowledge
	handler := pages.Handler(api, "denden", "", nil)
	read := func(at time.Time) string {
		today = at
		answer := httptest.NewRecorder()
		handler.ServeHTTP(answer, httptest.NewRequest(http.MethodGet, "/changes", nil))
		return answer.Body.String()
	}
	shows(t, read(midnight.Add(2*time.Second)), "1 of 1 (100%)", "requests that a person worded: 1.")
	// An older reading that comes later still has its own seven days.
	body := read(midnight.Add(-time.Second))
	shows(t, body, "1 of 1 (100%)", "requests that a person worded: 1.", "<li>2026-12-21: 1 of 1")
	if strings.Contains(body, "<li>2026-12-28") {
		t.Errorf("a day after the reading is drawn:\n%s", body)
	}
}

// dated is a scheduler with no task, read at a time that can be set.
type dated struct {
	taskv1connect.TaskServiceClient
	today *time.Time
}

func (d dated) List(context.Context, *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	return connect.NewResponse(&taskv1.ListResponse{ReadAt: timestamppb.New(*d.today)}), nil
}

func TestNoGraphIsShownWithoutALandingInItsDays(t *testing.T) {
	t.Parallel()
	body := ledgerPage(t, &ledger{versions: []*anypb.Any{helpVersion(t, alone(1, daysAgo(40), "wish-a"))}})()
	shows(t, body, "No landing recorded for the last 7 days.")
	if strings.Contains(body, "By day, in UTC") || strings.Contains(body, "<svg width=") {
		t.Errorf("a graph with no landing:\n%s", body)
	}
}
