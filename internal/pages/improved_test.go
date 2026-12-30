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
	pages.Handler(api, "denden", "", nil).ServeHTTP(answer, httptest.NewRequest(http.MethodGet, "/changes", nil))
	_, after, found := strings.Cut(answer.Body.String(), `<section id="improved">`)
	part, list, ends := strings.Cut(after, "</section>")
	if answer.Code != http.StatusOK || !found || !ends || !strings.Contains(list, `<h1 id="list">Changes</h1>`) {
		t.Fatalf("status = %d, want what improved above the list:\n%s", answer.Code, answer.Body)
	}
	return part
}

const byHandTable = `## Moving Development Onto Denden

   | Asked for | Task | Pull request | Rounds | Steps by hand after the request |
   | --- | --- | --- | --- | --- |
   | a | ` + "`helped`" + ` | #3 | 1 | Landing, merged with others |
   | b | ` + "`hand`" + ` | #4 | 1 | Review and landing |
   | c | ` + "`bare`" + ` | #5 | 1 | Landing |
   | d | ` + "`none`" + ` | #7 | 1 | None |
   | e | ` + "`open`" + ` | #8 | 1 | None |
   | f | ` + "`wrongpr`" + ` | #99 | 1 | Landing |
   | g | ` + "`unpublished`" + ` | none | | Landing |
   | short |
`

func TestWhatImprovedIsGroupedByDayAndSaysWhoOnlyOnEvidence(t *testing.T) {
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
	add("beforeagain", "Reported later too", "c2", 2, noon)
	add("helped", "Helped", "c3", 3, midnight.Add(10*time.Hour))
	add("hand", "Landed by hand", "", 4, noon)
	add("none", "Merged by itself", "c7", 7, midnight.Add(-10*time.Hour))
	add("open", "Still open", "", 8, noon)
	withLanding(t, &s, askedOf(t, "someone/else", "elsewhere", "c9", 9), "Another project", "c9", 9, noon)
	add("helpedtwin", "Helped, reported later", "c3", 3, noon)
	s.tasks = append(s.tasks,
		askedOf(t, project.Repository, "bare", "", 5),
		askedOf(t, project.Repository, "wrongpr", "", 6),
		askedOf(t, project.Repository, "old", "0123456789abcdef", 10),
	)
	part := improvedPart(t, landings{underWay: s, shelf: roadmapOf(t, byHandTable), lists: new(int), histories: new(int)})

	item := func(id, result, who string) string {
		return fmt.Sprintf(`<li><a href="/task?id=%s">%s</a> — %s</li>`, id, result, who)
	}
	const unknown, help = "who did it: unknown", "Denden with help"
	shows(t, part,
		"<h3>2026-12-27 UTC</h3>\n<ul>"+item("helped", "Helped", help)+
			item("after", "Midnight &lt;b&gt;&amp;[U&#43;202E]", unknown)+"</ul>",
		"<h3>2026-12-26 UTC</h3>\n<ul>"+item("before", strings.Repeat("é", 100)+"…", unknown)+
			item("none", "Merged by itself", unknown)+"</ul>",
		"<h3>Confirmed on main, landing day not read</h3>\n<ul>"+item("hand", "Landed by hand", help)+
			item("bare", "Pull request #5 landed", help)+item("old", "Landed as 0123456789ab", unknown)+"</ul>",
		"work of sessions alone, may be missing", "not a verified deployment",
	)
	if strings.Index(part, "2026-12-27") > strings.Index(part, "2026-12-26") {
		t.Errorf("the newest day is not first:\n%s", part)
	}
	if n := strings.Count(part, "<li>"); n != 7 {
		t.Errorf("%d changes, want 7, each once:\n%s", n, part)
	}
	for _, not := range []string{"the wish", "Still open", "Another project", "wrongpr", "Denden alone", "a session"} {
		if strings.Contains(part, not) {
			t.Errorf("want nothing of %q:\n%s", not, part)
		}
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
	// One list of the requests, then a tree and a history for each measured one.
	if *scheduler.lists != 11 || *scheduler.histories != 10 || scheduler.shelf.gets != 1 {
		t.Errorf("%d lists, %d histories, and %d documents, want 11, 10, and 1", *scheduler.lists, *scheduler.histories, scheduler.shelf.gets)
	}
}

func TestNothingImprovedIsSaidSo(t *testing.T) {
	t.Parallel()
	s := underWay{tasks: []*taskv1.Task{askedOf(t, project.Repository, "open", "", 1)}}
	part := improvedPart(t, landings{underWay: s, shelf: roadmapOf(t, ""), lists: new(int), histories: new(int)})
	shows(t, part, "No change in this reading is confirmed on main.")
}
