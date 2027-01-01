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
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/task"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

// keptLesson is a lesson and when each of its versions was recorded, as how
// long before noon, the latest first.
type keptLesson struct {
	file     string
	recorded []time.Duration
}

func (k keptLesson) lesson() *changev1.Lesson {
	return &changev1.Lesson{
		Repository: "davecarr1024/denden", File: k.file, Tests: []string{"TestFirst", "TestSecond"},
		Task: "taught", Commit: "0123456789abcdef0123456789abcdef01234567",
	}
}

func (k keptLesson) ref() *knowledgev1.Ref {
	return &knowledgev1.Ref{Item: publish.LessonItem(k.lesson()), Version: int32(len(k.recorded))}
}

func anyOf(message proto.Message) *anypb.Any {
	value, _ := anypb.New(message) // It has only text, so it packs.
	return value
}

// lessonShelf is a Knowledge with lessons, and an item that is none.
type lessonShelf struct {
	stored
	lessons                           []keptLesson
	listFails, versionsFail, getsFail bool
	mismatched                        bool
}

func summaryOf(item string, version int, before time.Duration) *knowledgev1.VersionSummary {
	return &knowledgev1.VersionSummary{
		Ref: &knowledgev1.Ref{Item: item, Version: int32(version)}, Type: "denden.change.v1.Lesson",
		RecordedAt: timestamppb.New(noon.Add(-before)),
	}
}

func (s lessonShelf) ListItems(_ context.Context, r *connect.Request[knowledgev1.ListItemsRequest]) (*connect.Response[knowledgev1.ListItemsResponse], error) {
	response := &knowledgev1.ListItemsResponse{ReadAt: timestamppb.New(noon)}
	if r.Msg.Prefix != "lessons/" {
		return connect.NewResponse(response), nil
	}
	if s.listFails {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("secret detail"))
	}
	response.Items = append(response.Items, summaryOf("other", 1, 0))
	for _, k := range s.lessons {
		response.Items = append(response.Items, summaryOf(k.ref().Item, len(k.recorded), k.recorded[0]))
	}
	return connect.NewResponse(response), nil
}

func (s lessonShelf) ListVersions(_ context.Context, r *connect.Request[knowledgev1.ListVersionsRequest]) (*connect.Response[knowledgev1.ListVersionsResponse], error) {
	if s.versionsFail {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("secret detail"))
	}
	response := &knowledgev1.ListVersionsResponse{}
	for _, k := range s.lessons {
		if k.ref().Item == r.Msg.Item {
			for i, before := range k.recorded {
				response.Versions = append(response.Versions, summaryOf(r.Msg.Item, len(k.recorded)-i, before))
			}
		}
	}
	return connect.NewResponse(response), nil
}

func (s lessonShelf) GetVersion(_ context.Context, r *connect.Request[knowledgev1.GetVersionRequest]) (*connect.Response[knowledgev1.GetVersionResponse], error) {
	if s.getsFail {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("secret detail"))
	}
	version := &knowledgev1.Version{Ref: &knowledgev1.Ref{Item: r.Msg.Item, Version: r.Msg.Version}}
	for _, k := range s.lessons {
		if k.ref().Item == r.Msg.Item {
			lesson := k.lesson()
			if s.mismatched {
				lesson.File = "another.go"
			}
			version.Value = anyOf(lesson)
		}
	}
	return connect.NewResponse(&knowledgev1.GetVersionResponse{Version: version}), nil
}

// changeBook is a scheduler that gives each caller its own copy, as a server
// does, and may fail to list what is open or ended, or list very much.
type changeBook struct {
	underWay
	failsOpen, failsEnded, full bool
}

func (b changeBook) List(ctx context.Context, r *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	counting := r.Msg.Limit == 1000
	if counting && b.failsEnded || b.failsOpen && r.Msg.Progress == taskv1.Progress_PROGRESS_UNFINISHED {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("secret detail"))
	}
	response, err := b.underWay.List(ctx, r)
	if err != nil {
		return nil, err
	}
	copied := proto.CloneOf(response.Msg)
	for i := 0; counting && b.full && i < 1000; i++ {
		copied.Tasks = append(copied.Tasks, &taskv1.Task{Id: fmt.Sprintf("other-%d", i), Contract: "another"})
	}
	return connect.NewResponse(copied), nil
}

func (b changeBook) History(_ context.Context, r *connect.Request[taskv1.HistoryRequest]) (*connect.Response[taskv1.HistoryResponse], error) {
	if b.failsHistory {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("secret detail"))
	}
	response := &taskv1.HistoryResponse{}
	for _, change := range b.history {
		if task.Root(change.Task) == r.Msg.Root {
			response.Transitions = append(response.Transitions, proto.CloneOf(change))
		}
	}
	return connect.NewResponse(response), nil
}

// pastChange is a request for a change. It was asked and ended so long before
// noon.
type pastChange struct {
	id           string
	state        taskv1.State
	asked, ended time.Duration
	repair, pull bool
	// conflict adds a round that repairs a conflict with main.
	conflict bool
	given    *knowledgev1.Ref
	diff     string
}

func (b *changeBook) add(t *testing.T, c pastChange) {
	t.Helper()
	root := &taskv1.Task{
		Id: c.id, Contract: develop.DevelopChange.Name, State: c.state, Attempts: []*taskv1.Attempt{{}},
		SubmittedAt: timestamppb.New(noon.Add(-c.asked)),
		Input:       packed(t, &changev1.DevelopChangeRequest{Request: &changev1.ChangeRequest{Text: "Words of " + c.id}}),
	}
	if c.state == taskv1.State_STATE_SUCCEEDED {
		developed := &changev1.Developed{}
		if c.pull {
			developed.End = &changev1.Developed_PullRequest{PullRequest: &changev1.PullRequest{Number: 1}}
		}
		if c.diff != "" {
			developed.Landing = &changev1.Landing{Commit: "0123456789abcdef0123456789abcdef01234567"}
		}
		root.Outcome = &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: packed(t, developed)}}
	}
	var lessons []*changev1.GivenLesson
	if c.given != nil {
		lessons = []*changev1.GivenLesson{{Ref: c.given}}
	}
	// A task that runs or ran has an attempt, those below the request too.
	b.tasks = append(b.tasks, root, &taskv1.Task{
		Id: c.id + "/write", Contract: develop.WriteChange.Name, State: c.state, Attempts: []*taskv1.Attempt{{}},
		Input: packed(t, &changev1.WriteChangeRequest{Lessons: lessons}),
	})
	if c.repair {
		b.tasks = append(b.tasks, &taskv1.Task{
			Id: c.id + "/fix", Contract: develop.FixChange.Name, State: c.state, Attempts: []*taskv1.Attempt{{}},
			Input: packed(t, &changev1.FixChangeRequest{Checked: &changev1.Checked{Result: changev1.Checked_RESULT_FAILED}, Lessons: lessons}),
		})
	}
	if c.conflict {
		marked := &changev1.Patch{Diff: "diff --git a/x.go b/x.go\n--- a/x.go\n+++ b/x.go\n@@ -0,0 +1,3 @@\n+<<<<<<< main\n+=======\n+>>>>>>> change\n"}
		verdict := &changev1.Checked{
			Result: changev1.Checked_RESULT_FAILED,
			Log:    "Main changed the same lines as this change, in x.go. Keep both changes, and remove every conflict marker.",
		}
		b.tasks = append(b.tasks, &taskv1.Task{
			Id: c.id + "/conflict", Contract: develop.FixChange.Name, State: c.state, Attempts: []*taskv1.Attempt{{}},
			Input: packed(t, &changev1.FixChangeRequest{Patch: marked, Checked: verdict, Lessons: lessons}),
		})
	}
	if c.diff != "" {
		patch := &changev1.Patch{Request: &changev1.ChangeRequest{Repository: &changev1.Repository{Name: "davecarr1024/denden"}}, Diff: c.diff}
		b.tasks = append(b.tasks, &taskv1.Task{
			Id: c.id + "/publish", Contract: publish.PublishChange.Name, State: c.state, Attempts: []*taskv1.Attempt{{}},
			CompleteInput: packed(t, &changev1.PublishChangeRequest{Patch: patch}),
		})
	}
	if task.Final(c.state) {
		b.history = append(b.history, &taskv1.Transition{Task: c.id, To: c.state, At: timestamppb.New(noon.Add(-c.ended))})
	}
}

func lessonAPI(book changeBook, shelf lessonShelf) pages.API {
	api := around(book)
	shelf.stored = stored{call: func() error { return nil }}
	api.Knowledge = shelf
	return api
}

// lessonsOn reads Bootstrap and returns its part about the lessons, as somebody
// with that login reads it.
func lessonsOn(t *testing.T, handler http.Handler, login string) string {
	t.Helper()
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/bootstrap", http.NoBody)
	if login != "" {
		request.Header.Set("Tailscale-User-Login", login)
	}
	answer := httptest.NewRecorder()
	handler.ServeHTTP(answer, request)
	body := answer.Body.String()
	_, after, found := strings.Cut(body, `<section id="lessons">`)
	section, _, _ := strings.Cut(after, "</section>")
	if answer.Code != http.StatusOK || !found || strings.Contains(body, "secret") || !strings.Contains(body, `<h1 id="list">`) {
		t.Fatalf("status = %d, want the whole page and no detail:\n%s", answer.Code, body)
	}
	return section
}

func lessonPages(api pages.API) http.Handler {
	return pages.Handler(api, "denden", "", (&servertest.Logs{}).Logger())
}

// entryOf is what the list says of a lesson.
func entryOf(t *testing.T, section string, k keptLesson) string {
	t.Helper()
	_, after, found := strings.Cut(section, `<li data-item="`+k.ref().Item+`">`)
	entry, _, _ := strings.Cut(after, "</li>")
	if !found {
		t.Fatalf("no entry of %s:\n%s", k.file, section)
	}
	return entry
}

const partly = "these figures are partial"

func TestBootstrapListsTheLessonsAndCountsTheRequestsAroundTheFirst(t *testing.T) {
	t.Parallel()
	succeeded, failed, cancelled := taskv1.State_STATE_SUCCEEDED, taskv1.State_STATE_FAILED, taskv1.State_STATE_CANCELLED
	lesson := keptLesson{file: "internal/x/x.go", recorded: []time.Duration{50 * time.Hour, 100 * time.Hour}}
	book := changeBook{}
	book.add(t, pastChange{id: "open-one", state: taskv1.State_STATE_RUNNING, asked: 2 * time.Hour, given: lesson.ref()})
	book.add(t, pastChange{id: "dropped", state: cancelled, asked: 40 * time.Hour, ended: time.Hour, repair: true, given: lesson.ref()})
	for i := range 30 {
		one := pastChange{
			id: fmt.Sprintf("a-%02d", i), state: succeeded, pull: i < 27, repair: i < 9,
			asked: time.Duration(i+50) * time.Hour, ended: time.Duration(i+1) * time.Hour,
		}
		if i < 2 {
			one.given = lesson.ref()
		}
		if i == 29 {
			one.state = failed
		}
		book.add(t, one)
	}
	book.add(t, pastChange{id: "b-dropped", state: cancelled, asked: 110 * time.Hour, ended: 101 * time.Hour, repair: true})
	// The last of these ended before the 30 that count.
	for i := range 31 {
		book.add(t, pastChange{
			id: fmt.Sprintf("b-%02d", i), state: succeeded, repair: i == 0, pull: i != 1 && i != 30,
			asked: time.Duration(i+102) * time.Hour, ended: time.Duration(i+101) * time.Hour,
		})
	}
	handler := lessonPages(lessonAPI(book, lessonShelf{lessons: []keptLesson{lesson}}))

	// One view does not read so many, and the next reads on.
	shows(t, lessonsOn(t, handler, ""), partly)
	section := lessonsOn(t, handler, "")
	lacks(t, section, partly, "Too few")
	shows(t, section, "<h2>Lessons from repairs: 1 kept</h2>",
		"of the last 30 requests for a change that ended: 1 of 30 needed a repair round after a failed check, and 1 of 30 ended without a pull request.",
		"Since the first lesson, of 30 requests: 9 of 30 needed a repair round after a failed check, and 3 of 30 ended without a pull request.",
		"2 of the 30 requests since the first lesson got one.",
		"One request is about 3 points at 30. Look again at 60.", "at least 10 points lower", "Other changes to Den")
	shows(t, section, "Lessons given to a request that was read: 1 of 1.")
	shows(t, entryOf(t, section, lesson),
		"<summary>Changing internal/x/x.go broke TestFirst, TestSecond: learned 2 times. Given to 4 requests.</summary>",
		"commit 0123456789ab of", "task taught</a>", "Learned last <time", "Still given",
		">Words of open-one</a>", ">Words of dropped</a>", ">Words of a-00</a>", ">Words of a-01</a>")
	lacks(t, entryOf(t, section, lesson), "Words of a-02")
}

func TestBootstrapDoesNotCountAConflictWithMainAsAFailedCheck(t *testing.T) {
	t.Parallel()
	lesson := keptLesson{file: "internal/x/x.go", recorded: []time.Duration{time.Hour}}
	succeeded := taskv1.State_STATE_SUCCEEDED
	book := changeBook{}
	book.add(t, pastChange{id: "conflicted", state: succeeded, pull: true, conflict: true, asked: 9 * time.Hour, ended: 8 * time.Hour, given: lesson.ref()})
	// Only the repair of the conflict was given the lesson.
	book.tasks[1].Input = packed(t, &changev1.WriteChangeRequest{})
	book.add(t, pastChange{id: "both", state: succeeded, pull: true, repair: true, conflict: true, asked: 7 * time.Hour, ended: 6 * time.Hour})

	section := lessonsOn(t, lessonPages(lessonAPI(book, lessonShelf{lessons: []keptLesson{lesson}})), "")
	shows(t, section, "of the last 2 requests for a change that ended: 1 of 2 needed a repair round after a failed check")
	shows(t, entryOf(t, section, lesson), ">Words of conflicted</a>")
}

// movedWorld has a lesson that was not learned for long, and files that a
// landed change took away, one of which a later one brought back.
func movedWorld(t *testing.T) (changeBook, []keptLesson) {
	t.Helper()
	recent := []time.Duration{10 * time.Hour}
	lessons := []keptLesson{
		{file: "internal/o/o.go", recorded: []time.Duration{91 * 24 * time.Hour}},
		{file: "internal/r/r.go", recorded: recent},
		{file: "internal/n/n.go", recorded: recent},
		{file: "internal/b/b.go", recorded: recent},
	}
	deleted := func(name string) string {
		return "diff --git a/" + name + " b/" + name + "\ndeleted file mode 100644\n--- a/" + name + "\n+++ /dev/null\n@@ -1 +0,0 @@\n-x\n"
	}
	book := changeBook{}
	book.add(t, pastChange{id: "dropped", state: taskv1.State_STATE_CANCELLED, asked: 4 * time.Hour, ended: 3 * time.Hour, repair: true})
	book.add(t, pastChange{
		id: "adder", state: taskv1.State_STATE_SUCCEEDED, pull: true, asked: 6 * time.Hour, ended: 5 * time.Hour, given: lessons[3].ref(),
		diff: "diff --git a/internal/b/b.go b/internal/b/b.go\nnew file mode 100644\n@@ -0,0 +1 @@\n+x\n",
	})
	book.add(t, pastChange{
		id: "mover", state: taskv1.State_STATE_SUCCEEDED, pull: true, asked: 8 * time.Hour, ended: 7 * time.Hour,
		diff: deleted("internal/r/r.go") + deleted("internal/b/b.go") +
			"diff --git a/internal/n/n.go b/internal/n/m.go\nsimilarity index 100%\nrename from internal/n/n.go\nrename to internal/n/m.go\n",
	})
	return book, lessons
}

func TestBootstrapSaysWhichLessonsAreNoLongerGivenAndThatTooFewCanSayNothing(t *testing.T) {
	t.Parallel()
	book, lessons := movedWorld(t)
	section := lessonsOn(t, lessonPages(lessonAPI(book, lessonShelf{lessons: lessons})), "")
	// The cancelled request is not one of them.
	shows(t, section, "Since the first lesson: Too few to say. 2 of the 30 requests needed have ended.",
		"0 of 0 needed a repair round")
	lacks(t, section, partly)
	for i, want := range []string{"not learned again for 90 days", "its file is gone", "its file is gone", "Still given"} {
		shows(t, entryOf(t, section, lessons[i]), want)
	}
	shows(t, entryOf(t, section, lessons[1]), "learned 1 time. No longer given: its file is gone.</summary>")
	lacks(t, entryOf(t, section, lessons[1]), "Given to", "No request", "Still given")
}

func TestBootstrapTellsEachLessonInOneSentenceAndSaysOnceHowManyWereGiven(t *testing.T) {
	t.Parallel()
	recent := []time.Duration{10 * time.Hour}
	none := keptLesson{file: "internal/none.go", recorded: recent}
	one := keptLesson{file: "internal/one.go", recorded: recent}
	two := keptLesson{file: "internal/two.go", recorded: recent}
	old := keptLesson{file: "internal/old.go", recorded: []time.Duration{91 * 24 * time.Hour}}
	book := changeBook{}
	for i, given := range []keptLesson{one, two, two, old} {
		book.add(t, pastChange{
			id: fmt.Sprintf("r-%d", i), state: taskv1.State_STATE_SUCCEEDED, pull: true,
			asked: 3 * time.Hour, ended: 2 * time.Hour, given: given.ref(),
		})
	}
	shelf := lessonShelf{lessons: []keptLesson{none, one, two, old}}

	section := lessonsOn(t, lessonPages(lessonAPI(book, shelf)), "")
	shows(t, section, "Lessons given to a request that was read: 3 of 4.")
	lacks(t, section, "No request that was read")
	const broke = " broke TestFirst, TestSecond: learned 1 time."
	for _, test := range []struct {
		lesson keptLesson
		line   string
	}{
		{none, ""},
		{one, " Given to 1 request."},
		{two, " Given to 2 requests."},
		{old, " Given to 1 request. No longer given: not learned again for 90 days."},
	} {
		shows(t, entryOf(t, section, test.lesson), "<summary>Changing "+test.lesson.file+broke+test.line+"</summary>")
	}
	lacks(t, entryOf(t, section, none), "Given to")

	shelf.getsFail = true
	section = lessonsOn(t, lessonPages(lessonAPI(book, shelf)), "")
	shows(t, entryOf(t, section, one),
		"<summary>A lesson that cannot be read now: learned 1 time. Given to 1 request.</summary>",
		">"+one.ref().Item+"</a>")
	// Whether its file is gone cannot be checked.
	lacks(t, entryOf(t, section, none), "Still given")
}

func TestAReaderOfBootstrapGetsTheCountsOfTheLessonsWithoutTexts(t *testing.T) {
	t.Parallel()
	book, lessons := movedWorld(t)
	api := lessonAPI(book, lessonShelf{lessons: lessons})
	api.Tasks = authority.ReadTasks{TaskServiceClient: api.Tasks}
	api.Knowledge = authority.ReadKnowledge{KnowledgeServiceClient: api.Knowledge}
	handler := authority.Entrance(authority.Only([]string{"ann"}))(lessonPages(api))

	section := lessonsOn(t, handler, "eve")
	shows(t, section, "4 kept", "Too few to say. 2 of the 30", "1 of the 2 requests since the first lesson got one.",
		"Only who may act here sees what a lesson says")
	shows(t, section, "Lessons given to a request that was read: 1 of 4.")
	shows(t, entryOf(t, section, lessons[3]), "<summary>"+lessons[3].ref().Item+": learned 1 time. Given to 1 request.</summary>",
		">"+lessons[3].ref().Item+"</a>", "Still given", ">adder</a>")
	shows(t, entryOf(t, section, lessons[0]), "not learned again for 90 days")
	lacks(t, section, "internal/", "TestFirst", "0123456789ab", "Words of", "taught", partly)
	// What is read for a reader is not what one who may act gets.
	shows(t, entryOf(t, lessonsOn(t, handler, "ann"), lessons[1]), "Changing internal/r/r.go broke", "its file is gone")
}

func TestBootstrapSaysWhatItCannotReadOfTheLessons(t *testing.T) {
	t.Parallel()
	const unread, noRequests = "When the first lesson was kept is not known now", "The requests cannot be read now"
	twice := []keptLesson{{file: "internal/x/x.go", recorded: []time.Duration{time.Hour, 9 * time.Hour}}}
	succeeded := taskv1.State_STATE_SUCCEEDED
	for name, test := range map[string]struct {
		book  func(*changeBook)
		shelf lessonShelf
		want  []string
		// uncounted says that no request can be read.
		uncounted bool
	}{
		"no lesson":                  {shelf: lessonShelf{}, want: []string{"none kept yet", "No lesson is kept yet"}},
		"Knowledge is away":          {shelf: lessonShelf{lessons: twice, listFails: true}, want: []string{"cannot be read now", "Denden cannot read its lessons now."}},
		"the versions are not read":  {shelf: lessonShelf{lessons: twice, versionsFail: true}, want: []string{unread, partly}},
		"a lesson is not read":       {shelf: lessonShelf{lessons: twice, getsFail: true}, want: []string{partly, ">" + twice[0].ref().Item + "</a>"}},
		"a lesson is of another":     {shelf: lessonShelf{lessons: twice, mismatched: true}, want: []string{partly}},
		"ended ones are not listed":  {book: func(b *changeBook) { b.failsEnded = true }, shelf: lessonShelf{lessons: twice}, want: []string{noRequests}, uncounted: true},
		"open ones are not listed":   {book: func(b *changeBook) { b.failsOpen = true }, shelf: lessonShelf{lessons: twice}, want: []string{partly}},
		"a tree is not read":         {book: func(b *changeBook) { b.failTree = true }, shelf: lessonShelf{lessons: twice}, want: []string{partly}, uncounted: true},
		"a history is not read":      {book: func(b *changeBook) { b.failsHistory = true }, shelf: lessonShelf{lessons: twice}, want: []string{partly}},
		"an end is not recorded":     {book: func(b *changeBook) { b.history = nil }, shelf: lessonShelf{lessons: twice}, want: []string{partly}},
		"a result cannot be read":    {book: func(b *changeBook) { b.tasks[0].Outcome = nil }, shelf: lessonShelf{lessons: twice}, want: []string{partly}},
		"more may be than is listed": {book: func(b *changeBook) { b.full = true }, shelf: lessonShelf{lessons: twice}, want: []string{partly}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			book := changeBook{}
			book.add(t, pastChange{id: "done", state: succeeded, pull: true, asked: 3 * time.Hour, ended: 2 * time.Hour})
			book.add(t, pastChange{id: "open", state: taskv1.State_STATE_RUNNING, asked: time.Hour})
			if test.book != nil {
				test.book(&book)
			}
			section := lessonsOn(t, lessonPages(lessonAPI(book, test.shelf)), "")
			shows(t, section, test.want...)
			// Without any request that was read, who got a lesson is not counted.
			if test.uncounted {
				lacks(t, section, "Lessons given to")
			}
		})
	}
}
