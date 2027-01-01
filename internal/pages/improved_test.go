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

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/project"
	"github.com/davecarr1024/denden/internal/publish"
)

// landings is a scheduler that holds changes and the reconciliation of the
// documents on a shelf, and counts how often it is read.
type landings struct {
	underWay
	shelf            *shelf
	lists, histories *int
}

func (l landings) Get(ctx context.Context, r *connect.Request[taskv1.GetRequest]) (*connect.Response[taskv1.GetResponse], error) {
	return checked{shelf: l.shelf}.Get(ctx, r)
}

func (l landings) List(ctx context.Context, r *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	*l.lists++
	return l.underWay.List(ctx, r)
}

func (l landings) History(ctx context.Context, r *connect.Request[taskv1.HistoryRequest]) (*connect.Response[taskv1.HistoryResponse], error) {
	*l.histories++
	return l.underWay.History(ctx, r)
}

// askedOf is a request for a change of a repository, which ended with a pull
// request. The commit is empty if Denden did not land it.
func askedOf(t *testing.T, repository, id, commit string, pull int32) *taskv1.Task {
	t.Helper()
	landing := &changev1.Landing{Commit: commit}
	if commit == "" {
		landing.Reasons = []string{"a person has to land it"}
	}
	root := developed(t, id, "wish", &changev1.Developed{
		Checked: &changev1.Checked{Result: changev1.Checked_RESULT_PASSED}, End: pulled(pull, ""), Landing: landing,
	})
	root.Input = packed(t, &changev1.DevelopChangeRequest{Request: &changev1.ChangeRequest{
		Text: "the wish of " + id, Repository: &changev1.Repository{Name: repository},
	}})
	return root
}

// withLanding gives a request the task that asked to land it under a title, and
// records when that ended.
func withLanding(t *testing.T, s *underWay, root *taskv1.Task, title, commit string, pull int32, at time.Time) {
	t.Helper()
	root.Attempts = []*taskv1.Attempt{{}}
	land := &taskv1.Task{
		Id: root.Id + "/land", Contract: publish.LandChange.Name, State: taskv1.State_STATE_SUCCEEDED,
		Input: packed(t, &changev1.LandChangeRequest{
			Patch: &changev1.Patch{Title: title}, PullRequest: &changev1.PullRequest{Number: pull}, Approved: "the-owner",
		}),
		Outcome: &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: packed(t, &changev1.Landing{Commit: commit})}},
	}
	s.tasks = append(s.tasks, root, land)
	s.history = append(s.history, &taskv1.Transition{Task: land.Id, To: taskv1.State_STATE_SUCCEEDED, At: timestamppb.New(at)})
}

// improvedPart reads the page of changes, and returns what it says improved.
func improvedPart(t *testing.T, scheduler landings) string {
	t.Helper()
	api := around(scheduler)
	api.Knowledge = scheduler.shelf
	answer := httptest.NewRecorder()
	pages.Handler(api, "denden", "", nil).ServeHTTP(answer, httptest.NewRequest(http.MethodGet, "/bootstrap", nil))
	_, after, found := strings.Cut(answer.Body.String(), `<section id="improved">`)
	part, list, ends := strings.Cut(after, "</section>")
	if answer.Code != http.StatusOK || !found || !ends || !strings.Contains(list, `<h1 id="list">Changes</h1>`) {
		t.Fatalf("status = %d, want what improved above the list:\n%s", answer.Code, answer.Body)
	}
	return part
}

func TestWhatImprovedIsGroupedByDay(t *testing.T) {
	t.Parallel()
	midnight := noon.Add(-12 * time.Hour) // 2026-12-27T00:00:00Z
	s := underWay{}
	add := func(id, title, commit string, pull int32, at time.Time) {
		withLanding(t, &s, askedOf(t, project.Repository, id, commit, pull), title, commit, pull, at)
	}
	// The order is that of the list: only the first ten ended ones are measured.
	add("again", "Reported later", "c1", 1, noon.Add(-time.Hour))
	add("after", "Midnight <b>&\u202e", "c1", 1, midnight)
	add("before", strings.Repeat("é", 101)+"\nsecond line", "c2", 2, midnight.Add(-time.Second))
	add("hand", "Handed over", "", 4, noon)
	withLanding(t, &s, askedOf(t, "someone/else", "elsewhere", "c9", 9), "Another project", "c9", 9, noon)
	for i := range 5 {
		add(fmt.Sprintf("more%d", i), "More", "m", int32(20+i), midnight.Add(-48*time.Hour))
	}
	s.tasks = append(s.tasks, askedOf(t, project.Repository, "old", "0123456789abcdef", 10), askedOf(t, project.Repository, "none", "", 0))
	part := improvedPart(t, landings{underWay: s, shelf: roadmapOf(t, ""), lists: new(int), histories: new(int)})

	item := func(id, result, how string) string {
		return fmt.Sprintf(`<li><a href="/task?id=%s">%s</a>, %s</li>`, id, result, how)
	}
	const landed, left = "landed by Denden", "left for a person to land"
	shows(t, part,
		"<h3>2026-12-27 UTC</h3>\n<ul>"+item("after", "Midnight &lt;b&gt;&amp;[U&#43;202E]", landed)+"</ul>",
		"<h3>2026-12-26 UTC</h3>\n<ul>"+item("before", strings.Repeat("é", 100)+"…", landed)+"</ul>",
		"<h3>Without a day</h3>\n<ul>"+item("hand", "Handed over", left)+item("old", "the wish of old", landed)+"</ul>",
		"not a verified deployment",
	)
	if strings.Index(part, "2026-12-27") > strings.Index(part, "2026-12-26") {
		t.Errorf("the newest day is not first:\n%s", part)
	}
	if n := strings.Count(part, "<li>"); n != 9 || strings.Contains(part, "Another project") {
		t.Errorf("%d changes, want 9 of this project, each once:\n%s", n, part)
	}
}

func TestOnlyTheRecordedLandingSuppliesTheTitle(t *testing.T) {
	t.Parallel()
	s := underWay{}
	root := askedOf(t, project.Repository, "job", "c", 4)
	withLanding(t, &s, root, "Landed title", "c", 4, noon)
	for i, commit := range []string{"c", "other", "c"} {
		var extra underWay
		withLanding(t, &extra, root, "Wrong title", commit, 4, noon.Add(time.Hour))
		land := extra.tasks[1]
		land.Id += strings.Repeat("x", i+1)
		extra.history[0].Task = land.Id
		if i == 2 {
			land.State = taskv1.State_STATE_FAILED
		}
		s.tasks = append(s.tasks, land)
		s.history = append(s.history, extra.history...)
	}
	part := improvedPart(t, landings{underWay: s, shelf: roadmapOf(t, ""), lists: new(int), histories: new(int)})
	shows(t, part, "Landed title</a>, landed by Denden")
	if strings.Count(part, "<li>") != 1 || strings.Contains(part, "Wrong title") {
		t.Fatal(part)
	}
}

func TestWhatImprovedReadsNoMoreThanTheListDoes(t *testing.T) {
	t.Parallel()
	s := underWay{}
	for i := range 30 {
		id, commit := fmt.Sprintf("job%d", i), fmt.Sprintf("c%d", i)
		withLanding(t, &s, askedOf(t, project.Repository, id, commit, int32(i+1)), "Title", commit, int32(i+1), noon)
	}
	scheduler := landings{underWay: s, shelf: roadmapOf(t, ""), lists: new(int), histories: new(int)}
	part := improvedPart(t, scheduler)
	if n := strings.Count(part, "<li>"); n != 30 {
		t.Errorf("%d changes, want 30:\n%s", n, part)
	}
	// One list of the requests, then a tree and a history for each measured one,
	// one list of the open ones, and two of those that ended, one for what holds
	// work back and a longer one for what cost time, which read no more of them
	// here.
	if *scheduler.lists != 14 || *scheduler.histories != 10 || scheduler.shelf.gets != 3 {
		t.Errorf("%d lists, %d histories, and %d documents, want 14, 10, and 3", *scheduler.lists, *scheduler.histories, scheduler.shelf.gets)
	}
}

func TestOlderChangesThanThoseReadAreSaidToBeMissing(t *testing.T) {
	t.Parallel()
	for size, older := range map[int]bool{200: false, 201: true} {
		tasks := make([]*taskv1.Task, size)
		for i := range tasks {
			tasks[i] = askedOf(t, project.Repository, fmt.Sprintf("job%d", i), "c", int32(i+1))
		}
		answer, _ := open(long{tasks: tasks}, "/changes")
		_, after, found := strings.Cut(answer.Body.String(), `<section id="improved">`)
		part, _, ends := strings.Cut(after, "</section>")
		if !found || !ends {
			t.Fatalf("status = %d, want what improved:\n%s", answer.Code, answer.Body)
		}
		// The line stands below the fold, so it is seen while that is closed.
		_, below, _ := strings.Cut(part, "</details>")
		if strings.Contains(below, "Older changes are not listed.") != older {
			t.Errorf("with %d requests, want older ones said to be missing: %t\n%s", size, older, below)
		}
	}
}

func TestNothingImprovedIsSaidSo(t *testing.T) {
	t.Parallel()
	s := underWay{tasks: []*taskv1.Task{askedOf(t, project.Repository, "open", "", 0)}}
	part := improvedPart(t, landings{underWay: s, shelf: roadmapOf(t, ""), lists: new(int), histories: new(int)})
	shows(t, part, "No change among the latest requests ended with a pull request.")
}

// What the owner was not asked about is listed, also if it is not among the requests read in detail.
func TestWhatAModelClearedIsListed(t *testing.T) {
	t.Parallel()
	s := underWay{}
	for i, cleared := range []string{"codex: It only <moves> a button.", "", "claude-code: It renames a folder."} {
		id := fmt.Sprintf("ask-%d", i)
		root := askedOf(t, project.Repository, id, "c0ffee", int32(i+1))
		root.Outcome = &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: packed(t, &changev1.Developed{
			End: pulled(int32(i+1), "https://github.com/o/r/pull/1"), Landing: &changev1.Landing{Commit: "c0ffee", Cleared: cleared},
		})}}
		s.tasks = append(s.tasks, root)
	}
	answer := httptest.NewRecorder()
	scheduler := landings{underWay: s, shelf: roadmapOf(t, ""), lists: new(int), histories: new(int)}
	api := around(scheduler)
	api.Knowledge = scheduler.shelf
	pages.Handler(api, "denden", "", nil).ServeHTTP(answer, httptest.NewRequest(http.MethodGet, "/changes", nil))
	_, part, _ := strings.Cut(answer.Body.String(), `<section id="cleared">`)
	part, _, _ = strings.Cut(part, "</section>")
	for _, want := range []string{"Landed without asking you: 2 changes", "the wish of ask-0", "codex: It only &lt;moves&gt; a button.", "the wish of ask-2", "claude-code: It renames a folder.", `<a href="https://github.com/o/r/pull/1">`} {
		if !strings.Contains(part, want) {
			t.Errorf("the page does not say %q: %s", want, part)
		}
	}
	if strings.Contains(part, "the wish of ask-1") {
		t.Errorf("the page lists what a rule approved: %s", part)
	}
}
