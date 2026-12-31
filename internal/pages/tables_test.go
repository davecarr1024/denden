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
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/develop"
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
	const sign = `<td class="%s told" data-label="State"><i class="lamp" aria-hidden="true"></i><span class="sign">%s</span>`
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
	workers, runs, _ := strings.Cut(body, `<table id="runs"`)
	for _, want := range []string{
		`<td class="lead" data-label="Worker">ann</td><td data-label="Works on"><a href="/task?id=held">held</a></td><td data-label="Attempts">1</td>`,
		`<td class="lead" data-label="Worker">bob</td><td data-label="Works on"><span class="none">nothing</span></td><td data-label="Attempts">2</td><td data-label="Latest started"><time datetime="2026-12-27T11:55:00Z">`,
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

// packed is a stored message.
func packed(t *testing.T, message proto.Message) *anypb.Any {
	t.Helper()
	value, err := anypb.New(message)
	if err != nil {
		t.Fatal(err)
	}
	return value
}

// asking is a stored request for a change.
func asking(t *testing.T, id, text string, state taskv1.State) *taskv1.Task {
	t.Helper()
	return &taskv1.Task{
		Id: id, Contract: develop.DevelopChange.Name, ContractVersion: develop.DevelopChange.Version, State: state,
		Input:       packed(t, &changev1.DevelopChangeRequest{Request: &changev1.ChangeRequest{Text: text}}),
		SubmittedAt: timestamppb.New(noon),
	}
}

// developed is a request for a change that succeeded with this value.
func developed(t *testing.T, id, text string, value *changev1.Developed) *taskv1.Task {
	t.Helper()
	done := asking(t, id, text, taskv1.State_STATE_SUCCEEDED)
	done.Outcome = &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: packed(t, value)}}
	return done
}

func pulled(number int32, url string) *changev1.Developed_PullRequest {
	return &changev1.Developed_PullRequest{PullRequest: &changev1.PullRequest{Number: number, Url: url}}
}

func stopped(why changev1.Developed_Stopped) *changev1.Developed_Stopped_ {
	return &changev1.Developed_Stopped_{Stopped: why}
}

func TestTheChangesShowWhatCameOfEachRequest(t *testing.T) {
	t.Parallel()
	findings := func(ranks ...reviewv1.Rank) (found []*reviewv1.Finding) {
		for _, rank := range ranks {
			found = append(found, &reviewv1.Finding{Rank: rank})
		}
		return found
	}
	should, minor := reviewv1.Rank_RANK_SHOULD_FIX, reviewv1.Rank_RANK_MINOR
	failed := asking(t, "broke", "Break", taskv1.State_STATE_FAILED)
	failed.Outcome = &taskv1.Outcome{Kind: &taskv1.Outcome_Failure{Failure: &taskv1.Failure{Explanation: "no <luck>\x1b"}}}
	gone := &anypb.Any{TypeUrl: "type.googleapis.com/denden.change.v0.Gone", Value: []byte{1}}
	unread := &taskv1.Task{
		Id: "unread", Contract: develop.DevelopChange.Name, State: taskv1.State_STATE_SUCCEEDED, Input: gone,
		Outcome: &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: gone}},
	}
	running := asking(t, "runs", "\n  \n", taskv1.State_STATE_RUNNING)
	running.Attempts = []*taskv1.Attempt{{Worker: "ann", Deadline: timestamppb.New(noon.Add(time.Minute))}}
	long101 := strings.Repeat("é", 101)

	answer, _ := open(long{tasks: []*taskv1.Task{
		developed(t, "landed", "\n  Land this  \nand not this line", &changev1.Developed{
			Rounds: 2, End: pulled(7, "https://github.com/a/b/pull/7"),
			Landing:  &changev1.Landing{Commit: "0123456789abcdef"},
			Reviewed: &changev1.Reviewed{},
		}),
		developed(t, "open", long101, &changev1.Developed{
			Rounds: 3, End: pulled(8, "https://github.com/a/b/pull/8"),
			Landing: &changev1.Landing{Reasons: []string{"a guarded file", "main moved"}},
			Reviewed: &changev1.Reviewed{
				Findings: findings(minor, should, minor, minor, reviewv1.Rank_RANK_BLOCKING, reviewv1.Rank_RANK_UNSPECIFIED),
				Skipped:  "no quota\r\n\r\n \t\n\t too large \n",
			},
		}),
		developed(t, "mended", "Land late", &changev1.Developed{
			Rounds: 2, End: pulled(11, "https://github.com/a/b/pull/11"),
			Landing:      &changev1.Landing{Commit: "0123456789abcdef"},
			RepairFailed: "no luck",
		}),
		developed(t, "elsewhere", "Land elsewhere", &changev1.Developed{
			End: pulled(12, "javascript:alert(2)"), Landing: &changev1.Landing{Commit: "0123456789abcdef"},
		}),
		developed(t, "bare", "Land alone", &changev1.Developed{Landing: &changev1.Landing{Commit: "0123456789abcdef"}}),
		developed(t, "repair", "Mend", &changev1.Developed{
			Rounds: 2, End: pulled(10, "https://github.com/a/b/pull/10"),
			Landing:      &changev1.Landing{Reasons: []string{"held"}},
			RepairFailed: "no <fix>\x1b",
		}),
		developed(t, "unseen", "Look", &changev1.Developed{Reviewed: &changev1.Reviewed{Skipped: "no <review>\x1b"}}),
		developed(t, "limit", "Stop", &changev1.Developed{Rounds: 4, End: stopped(changev1.Developed_STOPPED_ROUND_LIMIT)}),
		developed(t, "same", "Stay", &changev1.Developed{End: stopped(changev1.Developed_STOPPED_NOTHING_CHANGED)}),
		developed(t, "newer", "New", &changev1.Developed{End: stopped(99)}),
		developed(t, "hostile", "<script>\x1b\u202e", &changev1.Developed{End: pulled(9, "javascript:alert(1)")}),
		failed, unread, running,
		{Id: "other", Contract: "denden.drift.v1.DriftService.CheckDrift", State: taskv1.State_STATE_READY},
	}}, "/changes")

	body := answer.Body.String()
	if answer.Code != http.StatusOK {
		t.Fatalf("status = %d:\n%s", answer.Code, body)
	}
	rows := map[string]string{}
	for _, row := range strings.Split(body, `<tr data-task="`)[1:] {
		id, rest, _ := strings.Cut(row, `"`)
		rows[id], _, _ = strings.Cut(rest, "</tr>")
	}
	if len(rows) != 14 || rows["other"] != "" {
		t.Fatalf("%d rows, want the 14 requests for a change:\n%s", len(rows), body)
	}
	// A cell that holds something has its name, and an empty one has none.
	cell := func(text string) string { return "<td>" + text + "</td>" }
	named := func(name, text string) string { return `<td data-label="` + name + `">` + text + "</td>" }
	came := func(text string) string { return `<td class="told" data-label="What came of it">` + text + "</td>" }
	rounds := func(text string) string { return named("Rounds", text) }
	found := func(text string) string { return named("Reviewers' findings", text) }
	for id, wants := range map[string][]string{
		"landed": {
			`<a href="/task?id=landed">Land this</a>`, `<span class="sign succeeded">succeeded</span>`,
			came(`landed as 0123456789ab, pull request <a href="https://github.com/a/b/pull/7">#7</a>`),
			rounds("2"), found("none"), `datetime="2026-12-27T12:00:00Z"`,
		},
		"mended": {
			came(`landed as 0123456789ab, pull request <a href="https://github.com/a/b/pull/11">#11</a><br>a repair failed: no luck`),
			rounds("at least 2"),
		},
		"elsewhere": {came("landed as 0123456789ab, pull request #12")},
		"bare":      {came("landed as 0123456789ab")},
		"open": {
			">" + strings.Repeat("é", 100) + "…</a>",
			came(`pull request <a href="https://github.com/a/b/pull/8">#8</a><br>a guarded file<br>main moved`), rounds("3"),
			found("1 blocking, 1 should fix, 3 minor, 1 of an unknown rank; review skipped: no quota; review skipped: too large"),
		},
		"repair": {
			came(`pull request <a href="https://github.com/a/b/pull/10">#10</a><br>held<br>a repair failed: no &lt;fix&gt;[U&#43;001B]`),
			rounds("at least 2"),
		},
		"unseen":  {found("review skipped: no &lt;review&gt;[U&#43;001B]")},
		"limit":   {came("stopped: the last round that was allowed still failed the check"), rounds("4"), found("not reviewed")},
		"same":    {came("stopped: the fix of a failed check changed nothing")},
		"newer":   {came("stopped: for a reason that this program does not know")},
		"hostile": {"&lt;script&gt;[U&#43;001B][U&#43;202E]</a>", came("pull request #9")},
		"broke":   {`<span class="sign failed">failed</span>`, came("no &lt;luck&gt;[U&#43;001B]")},
		"unread":  {">unread</a>", `<span class="sign succeeded">succeeded</span>`, cell("") + cell("") + cell("") + cell("")},
		"runs":    {">runs</a>", `<span class="sign lit">running</span>`, cell("") + cell("") + cell("")},
	} {
		for _, want := range wants {
			if !strings.Contains(rows[id], want) {
				t.Errorf("%s does not show %s:\n%s", id, want, rows[id])
			}
		}
	}
	for _, unwanted := range []string{"<script>\x1b", "javascript:", "and not this line", "Only the latest"} {
		if strings.Contains(body, unwanted) {
			t.Errorf("the page shows %q:\n%s", unwanted, body)
		}
	}
}

func TestTheChangesSayWhatTheyLeaveOut(t *testing.T) {
	t.Parallel()
	for size, more := range map[int]bool{200: false, 201: true} {
		answer, _ := open(long{tasks: tree("other", size)}, "/changes")
		body := answer.Body.String()
		none := "None yet."
		if more {
			none = "None among the latest requests."
		}
		if !strings.Contains(body, none) || strings.Contains(body, "Only the latest") != more {
			t.Errorf("with %d requests, want none shown and older ones left out: %t:\n%s", size, more, body)
		}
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
		if body := get("/overview"); !strings.Contains(body, want) {
			t.Errorf("with %d views, the overview does not show %s:\n%s", views, want, body)
		}
		body := get("/views")
		if rows := strings.Count(body, "data-view="); rows != 200 || strings.Contains(body, "Only the latest 200 of 201 are shown.") != (views > 200) {
			t.Errorf("with %d views, the table has %d rows, want 200 and the rest mentioned", views, rows)
		}
	}
}
