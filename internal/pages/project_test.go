package pages_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	upkeepv1 "github.com/davecarr1024/denden/gen/denden/upkeep/v1"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/scheduler"
	"github.com/davecarr1024/denden/internal/upkeep"
)

// piecedRoadmap has a row without pieces and one with a piece of each name.
func piecedRoadmap(words string) string {
	text := "## The Goal\n\nDenden develops itself. And more follows.\n\n### What Stays Firm\n\n- Checks stay on.\n\n" +
		planOrderHead + "| 1. Plain | It waits. | Try. |\n| 2. [Gaps](#gaps) | No gaps. | Try. |\n\n" +
		"<a name=\"gaps\"></a>\n### Gaps\n\n```\n## Not a heading\n```\n\n"
	for _, name := range []string{"none", "partly", "done", "holds", "broken", "unsure", "new"} {
		kind, line := "development goal", "Done when: "
		if name == "holds" || name == "broken" {
			kind, line = "operational goal", "Holds while: "
		}
		text += "<a name=\"" + name + "\"></a>\n#### The piece " + name + "\n\nKind: " + kind + ".\n\n" + line + words + " " + name +
			".\n\nSeen: on 1 January 2027 it was looked at.\n\n"
	}
	return text + "## After\n"
}

func valued(m proto.Message) *taskv1.Outcome {
	return &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: anyOf(m)}}
}

// judging holds the checks of the pieces and their steps.
type judging struct {
	checked
	checks, steps     []*taskv1.Task
	noChecks, noSteps bool
}

func (j judging) List(ctx context.Context, r *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	tasks, fails := j.checks, j.noChecks
	switch {
	case r.Msg.IdPrefix == "pieces-":
	case r.Msg.Root == "pieces-1":
		tasks, fails = j.steps, j.noSteps
	default:
		return j.checked.List(ctx, r)
	}
	if fails {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("secret detail"))
	}
	return connect.NewResponse(&taskv1.ListResponse{Tasks: tasks, ReadAt: timestamppb.Now()}), nil
}

// aCheck is a check of the pieces as the roadmap with these words has them. It
// did not judge the last one.
func aCheck(t *testing.T, words string) judging {
	t.Helper()
	states := map[string]upkeepv1.PieceVerdict_State{
		"none": upkeepv1.PieceVerdict_STATE_NOT_STARTED, "partly": upkeepv1.PieceVerdict_STATE_PARTLY,
		"done": upkeepv1.PieceVerdict_STATE_DONE, "holds": upkeepv1.PieceVerdict_STATE_HOLDS,
		"broken": upkeepv1.PieceVerdict_STATE_DOES_NOT_HOLD, "unsure": upkeepv1.PieceVerdict_STATE_UNKNOWN,
		"gone": upkeepv1.PieceVerdict_STATE_DONE,
	}
	gathered, verdicts := &upkeepv1.Pieces{}, &upkeepv1.PieceVerdicts{}
	day := timestamppb.New(time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC))
	var steps []*taskv1.Task
	for _, written := range upkeep.WrittenPieces(piecedRoadmap(words)) {
		piece := written.Piece
		if piece.Name == "new" {
			continue
		}
		piece.Evidence = []*upkeepv1.Evidence{{Source: "docs/design.md#one", Text: "a"}, {Source: "docs/design.md#one", Text: "b"}}
		for _, seen := range written.Seen {
			piece.Evidence = append(piece.Evidence, &upkeepv1.Evidence{Source: "docs/roadmap.md#" + piece.Name, Text: "Seen: " + seen})
		}
		piece.LeftOut = []string{"docs/design.md#large"}
		gathered.Pieces = append(gathered.Pieces, piece)
		verdict := &upkeepv1.PieceVerdict{Name: piece.Name, State: states[piece.Name], Why: "Because of " + piece.Name + ".",
			Missing: "Something.", Source: "docs/design.md#one", Quote: "a quote"}
		verdicts.Verdicts = append(verdicts.Verdicts, verdict)
		if piece.Name == "done" {
			steps = append(steps, &taskv1.Task{Contract: upkeep.JudgePiece.Name, Outcome: valued(verdict),
				Attempts: []*taskv1.Attempt{{Models: []string{"a-model"}, EndedAt: day}}})
		}
		if piece.Name == "partly" {
			steps = append(steps, &taskv1.Task{Contract: upkeep.JudgePiece.Name, Outcome: valued(verdict), ReusedView: 1})
		}
	}
	verdicts.Verdicts = append(verdicts.Verdicts, &upkeepv1.PieceVerdict{Name: "gone", State: states["gone"]})
	steps = append(steps, &taskv1.Task{Contract: upkeep.GatherPieces.Name, Outcome: valued(gathered)})
	check := func(id string, state taskv1.State, by string, at time.Duration) *taskv1.Task {
		return &taskv1.Task{Id: id, Contract: upkeep.CheckPieces.Name, State: state, Origin: &taskv1.Origin{Kind: by},
			SubmittedAt: timestamppb.New(day.AsTime().Add(at)),
			Input:       anyOf(&upkeepv1.CheckPiecesRequest{Repository: "davecarr1024/denden", Commit: "c0ffee"}),
			Outcome:     valued(verdicts)}
	}
	// A newer check of another repository, which says nothing of this one.
	elsewhere := check("pieces-4", taskv1.State_STATE_SUCCEEDED, "denden", 30*time.Minute)
	elsewhere.Input = anyOf(&upkeepv1.CheckPiecesRequest{Repository: "someone/else", Commit: "c0ffee"})
	return judging{steps: steps, checks: []*taskv1.Task{
		check("pieces-3", taskv1.State_STATE_FAILED, "denden", 2*time.Hour),
		check("pieces-2", taskv1.State_STATE_SUCCEEDED, "cli", time.Hour),
		check("pieces-1", taskv1.State_STATE_SUCCEEDED, "denden", 0),
		check("pieces-0", taskv1.State_STATE_SUCCEEDED, "denden", -time.Hour),
		elsewhere,
	}}
}

// projectOf returns a reader of the page Project over these documents and checks.
func projectOf(t *testing.T, files map[string]any, check judging) func() string {
	t.Helper()
	knowledge := shelved(t, files)
	check.checked = checked{changing{tree: []*taskv1.Task{}}, knowledge}
	api := around(check)
	api.Knowledge = knowledge
	handler := pages.Handler(api, "denden", "", nil)
	return func() string {
		t.Helper()
		answer := httptest.NewRecorder()
		handler.ServeHTTP(answer, httptest.NewRequest(http.MethodGet, "/project", nil))
		if answer.Code != http.StatusOK {
			t.Fatalf("status = %d:\n%s", answer.Code, answer.Body)
		}
		return answer.Body.String()
	}
}

func TestEachPieceShowsTheStateOfTheLastCheckThatSucceeded(t *testing.T) {
	t.Parallel()
	read := projectOf(t, map[string]any{"docs/roadmap.md": piecedRoadmap("It is")}, aCheck(t, "It is"))
	read()
	body := read() // The check is kept between readings.
	shows(t, body, "<p>Denden develops itself.</p>", "0 requests now, 0 of them with no recorded place in the plan.",
		"Not broken into pieces yet.", `<span id="row-2"></span>`, `<span id="piece-done"></span>`, `data-shape="partly"`,
		"Of 7 pieces 1 is done, 1 holding, 1 partly there, 1 not holding, 1 not started, 1 not checked and 1 not known. The check of 1 January 2027 judged 6 of them.",
		"The piece none <span class=\"why\">— not started</span>", "The piece partly <span class=\"why\">— partly there</span>",
		"The piece done <span class=\"why\">— done</span>", "The piece holds <span class=\"why\">— holds</span>",
		"The piece broken <span class=\"why\">— does not hold</span>", "The piece unsure <span class=\"why\">— not known</span>",
		"The piece new <span class=\"why\">— not checked</span>", "<p>Holds while: It is holds.</p>",
		"Seen: on 1 January 2027 it was looked at.", "Missing: Something.", "Judged by Denden on 1 January 2027",
		"Commit c0ffee. Model: a-model.", "Left out: docs/design.md#large", `<a href="/task?id=pieces-1">`,
		"/blob/main/.denden/invariants.json", "Taken over from an earlier check, last checked on 1 January 2027",
		`<details data-fold="judge done">`, `<span id="plan-rows"></span>`, "Whether this check judged it is not recorded.")
	if strings.Count(body, "Taken over from an earlier check") != 1 {
		t.Errorf("want only the verdict whose step was reused taken over:\n%s", body)
	}
	if strings.Count(body, "Not broken into pieces yet.") != 1 {
		t.Errorf("want one row without pieces:\n%s", body)
	}
	// Only one verdict has an attempt of a judge, which names its model.
	if strings.Count(body, "Judged by Denden on") != 1 || strings.Count(body, "Model:") != 1 || strings.Contains(body, "different notes") {
		t.Errorf("want one verdict of this check, and no different notes:\n%s", body)
	}
}

func TestAStateThatIsNotKnownToThisVersionIsSaidAsSuch(t *testing.T) {
	t.Parallel()
	check := aCheck(t, "It is")
	verdicts := &upkeepv1.PieceVerdicts{}
	if err := check.checks[2].GetOutcome().GetValue().UnmarshalTo(verdicts); err != nil {
		t.Fatal(err)
	}
	verdicts.Verdicts[0].State = 99
	check.checks[2].Outcome = valued(verdicts)
	shows(t, projectOf(t, map[string]any{"docs/roadmap.md": piecedRoadmap("It is")}, check)(),
		"The piece none <span class=\"why\">— a state that this version does not know</span>")
}

func TestNewerNotesLeaveTheStateAndAreSaid(t *testing.T) {
	t.Parallel()
	roadmap := strings.ReplaceAll(piecedRoadmap("It is"), "looked at.", "looked at again.")
	shows(t, projectOf(t, map[string]any{"docs/roadmap.md": roadmap}, aCheck(t, "It is"))(),
		"The piece done <span class=\"why\">— done</span>", "There are different notes from those that the last check judged.")
}

func TestNotesThatTheJudgeWasNotGivenAreNotCalledNewer(t *testing.T) {
	t.Parallel()
	check := aCheck(t, "It is")
	step := check.steps[len(check.steps)-1]
	gathered := &upkeepv1.Pieces{}
	if err := step.GetOutcome().GetValue().UnmarshalTo(gathered); err != nil {
		t.Fatal(err)
	}
	for _, piece := range gathered.Pieces {
		piece.LeftOut = append(piece.LeftOut, "docs/roadmap.md#"+piece.Name)
	}
	step.Outcome = valued(gathered)
	roadmap := strings.ReplaceAll(piecedRoadmap("It is"), "looked at.", "looked at again.")
	body := projectOf(t, map[string]any{"docs/roadmap.md": roadmap}, check)()
	shows(t, body, "The piece done <span class=\"why\">— done</span>")
	if strings.Contains(body, "different notes") {
		t.Errorf("calls notes different that were left out:\n%s", body)
	}
}

func TestAFullListWithoutACheckOfDendenDoesNotSayThatThereWasNone(t *testing.T) {
	t.Parallel()
	check := aCheck(t, "It is")
	others := check.checks[1] // Started by somebody else.
	check.checks = nil
	for range 50 {
		check.checks = append(check.checks, others)
	}
	body := projectOf(t, map[string]any{"docs/roadmap.md": piecedRoadmap("It is")}, check)()
	shows(t, body, "No successful check that Denden started is among the latest checks of the pieces.",
		"The piece done <span class=\"why\">— not known</span>")
	if strings.Contains(body, "has not checked") {
		t.Errorf("says that Denden never checked:\n%s", body)
	}
}

func TestPiecesThatWereNotLookedForAreNotKnown(t *testing.T) {
	t.Parallel()
	body := projectOf(t, map[string]any{
		"docs/roadmap.md":  planOrderHead + "| 1. [Lost](#lost) | It waits. | Try. |\n",
		"docs/standing.md": planStandsHead + "| 2. Beside | The start. | | |\n",
	}, judging{})()
	if strings.Count(body, "The pieces of this row are not known.") != 2 || strings.Contains(body, "Not broken into pieces yet.") {
		t.Errorf("want two rows with pieces that are not known:\n%s", body)
	}
}

// checksAsked notes whether the checks of the pieces were asked for.
type checksAsked struct {
	judging
	asked *atomic.Bool
}

func (c checksAsked) List(ctx context.Context, r *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	if r.Msg.IdPrefix == "pieces-" {
		c.asked.Store(true)
	}
	return c.judging.List(ctx, r)
}

func TestTheWorldAsksForNoCheck(t *testing.T) {
	t.Parallel()
	knowledge := shelved(t, map[string]any{"docs/roadmap.md": piecedRoadmap("It is")})
	check := checksAsked{aCheck(t, "It is"), &atomic.Bool{}}
	check.checked = checked{changing{tree: []*taskv1.Task{}}, knowledge}
	api := around(check)
	api.Knowledge = knowledge
	handler := pages.Handler(api, "denden", "", nil)
	shows(t, readWorld(t, handler, "ann"), `href="/project#row-2"`)
	if check.asked.Load() {
		t.Error("the world asked for the checks of the pieces")
	}
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/project", nil))
	if !check.asked.Load() {
		t.Error("Project did not ask for the checks of the pieces")
	}
}

func TestAVerdictOnOtherWordsDoesNotCount(t *testing.T) {
	t.Parallel()
	body := projectOf(t, map[string]any{"docs/roadmap.md": piecedRoadmap("It now is")}, aCheck(t, "It was"))()
	shows(t, body, "The piece done <span class=\"why\">— not checked</span>",
		"Its verdict on the older words was: done.", "Judged by Denden on 1 January 2027", "Of 7 pieces 7 are not checked.</p>")
}

func TestThePageStandsWithoutACheck(t *testing.T) {
	t.Parallel()
	files := map[string]any{"docs/roadmap.md": piecedRoadmap("It is")}
	shows(t, projectOf(t, files, judging{})(), "Denden has not checked the pieces of the plan yet.", "— not checked</span>")
	failed := aCheck(t, "It is")
	failed.checks = failed.checks[:1]
	unsuccessful := projectOf(t, files, failed)()
	shows(t, unsuccessful, "No successful check that Denden started is among the latest checks of the pieces.", "— not checked</span>")
	if strings.Contains(unsuccessful, "has not checked") {
		t.Errorf("says that Denden never checked:\n%s", unsuccessful)
	}
	noList, noTree, noGather, unreadable := aCheck(t, "It is"), aCheck(t, "It is"), aCheck(t, "It is"), aCheck(t, "It is")
	noList.noChecks, noTree.noSteps, noGather.steps = true, true, nil
	unreadable.checks[2].Outcome = nil
	for _, check := range []judging{noList, noTree, noGather, unreadable} {
		body := projectOf(t, files, check)()
		shows(t, body, "The checks of the pieces cannot be read now.", "The piece done <span class=\"why\">— not known</span>",
			"Checks stay on.")
		if strings.Contains(body, "secret") {
			t.Errorf("shows the detail of an error:\n%s", body)
		}
	}
}

// Project places the requests by itself, so the tests of the world say nothing of it.
func TestProjectShowsTheRequestsOfItsRows(t *testing.T) {
	t.Parallel()
	work := plannedWork{}
	work.chose(t, "next-1", "For the first row", quoting("roadmap.md", "A [task](x.md) ends"))
	work.open = append(work.open, asking(t, "job", "By hand", taskv1.State_STATE_READY))
	handler := pagesOfWork(planDocuments(t, planOrderText, planStandsText), work)
	request := httptest.NewRequest(http.MethodGet, "/project", nil)
	request.Header.Set("Tailscale-User-Login", "ann")
	answer := httptest.NewRecorder()
	handler.ServeHTTP(answer, request)
	plan := planOf(t, answer.Body.String())
	shows(t, answer.Body.String(), "2 requests now, 1 of them with no recorded place in the plan.")
	_, first, _ := strings.Cut(plan, `<span id="row-1"></span>`)
	first, _, _ = strings.Cut(first, `<li value="2">`)
	shows(t, first, "Requests now", `<a href="/task?id=next-1-change">For the first row</a>`)
	if strings.Count(plan, "Requests now") != 1 || strings.Contains(plan, "By hand") {
		t.Errorf("want one request, at the first row:\n%s", plan)
	}
}

func TestTheLastSectionOfTheRoadmapHasItsPieces(t *testing.T) {
	t.Parallel()
	roadmap := strings.TrimSuffix(piecedRoadmap("It is"), "## After\n")
	shows(t, projectOf(t, map[string]any{"docs/roadmap.md": roadmap}, judging{})(), "The piece new <span class=\"why\">— not checked</span>")
}

func TestThePageSaysWhatLastsInPlainWords(t *testing.T) {
	t.Parallel()
	decisions := "| Decided | On |\n| --- | --- |\n"
	for _, day := range []string{"01", "12", "02", "03", "04", "05", "06", "07", "08", "09", "10"} {
		decisions += "| Decision of [day](x.md) " + day + ". | 2026-12-" + day + " |\n"
	}
	body := projectOf(t, map[string]any{
		"docs/roadmap.md": piecedRoadmap("It is"), "docs/decisions.md": decisions,
		".denden/project.json": `{"landing":{"by":"denden","judged":true},"planning":{"daily":2},"owner":{"files":["a/"]},` +
			`"approval":[{"effect":"nothing breaks","step":"rule","files":["b/"]}]}`,
	}, judging{})()
	if strings.Contains(body, "docs/standing.md at revision") {
		t.Errorf("names a document that is not there:\n%s", body)
	}
	shows(t, body, "docs/roadmap.md at revision abc123, version 1", ".denden/project.json at revision abc123",
		"docs/decisions.md at revision abc123")
	shows(t, body, "Denden is set to land its own ordinary changes.", "first put to a model", "Denden may start 2 changes of its own a day.",
		"a signed yes of the owner can land a change of: a/.", "Where nothing breaks, the step is at least “rule”, for: b/.",
		"the highest that matches it counts", "Decision of day 12.", "<pre>")
	if strings.Contains(body, "Decision of day 01.") || strings.Index(body, "day 12.") > strings.Index(body, "day 10.") {
		t.Errorf("want the latest ten, newest first:\n%s", body)
	}
	shows(t, projectOf(t, map[string]any{".denden/project.json": "{}", "docs/decisions.md": "None."}, judging{})(),
		"A person lands every change.", "docs/decisions.md has no table of decisions.", "hold no docs/roadmap.md")
	shows(t, projectOf(t, map[string]any{".denden/project.json": "{"}, judging{})(),
		".denden/project.json cannot be read as settings.", "hold no docs/decisions.md")
}

func TestProjectSaysThatDendenCannotBeRead(t *testing.T) {
	t.Parallel()
	api := around(&flaky{failAt: 1}) // The first call lists the requests.
	api.Knowledge = nil
	answer := httptest.NewRecorder()
	pages.Handler(api, "denden", "", nil).ServeHTTP(answer, httptest.NewRequest(http.MethodGet, "/project", nil))
	if answer.Code != http.StatusOK || strings.Contains(answer.Body.String(), "secret") {
		t.Fatalf("status = %d, want 200 and no detail:\n%s", answer.Code, answer.Body)
	}
	shows(t, answer.Body.String(), "The requests cannot be read now, so those under way are not known.",
		"The project documents cannot be read, as these pages are served without Knowledge.",
		`<a href="/world">The map of the plan</a>`, "All decisions, on GitHub", "The invariants of the project, on GitHub")
}

func TestThePageStandsWithoutTheHolds(t *testing.T) {
	t.Parallel()
	knowledge := shelved(t, map[string]any{"docs/roadmap.md": piecedRoadmap("It is")})
	api := around(checked{changing{tree: []*taskv1.Task{}}, knowledge})
	api.Knowledge = knowledge
	api.Holdings = func(context.Context) (map[string][]scheduler.Holding, error) { return nil, errors.New("broken") }
	answer := httptest.NewRecorder()
	pages.Handler(api, "denden", "", nil).ServeHTTP(answer, httptest.NewRequest(http.MethodGet, "/project", nil))
	if answer.Code != http.StatusOK {
		t.Fatalf("status = %d:\n%s", answer.Code, answer.Body)
	}
	shows(t, answer.Body.String(), "Denden develops itself.", `data-fold="plan 2"`, "<h2>The Goal</h2>", "<h2>Latest decisions</h2>")
}

func TestACheckWhoseInputCannotBeReadLeavesTheLatestUnknown(t *testing.T) {
	t.Parallel()
	check := aCheck(t, "It is")
	// The failed one, which is the newest, now succeeded, with another input.
	check.checks[0].State = taskv1.State_STATE_SUCCEEDED
	check.checks[0].Input = anyOf(&upkeepv1.Pieces{})
	shows(t, projectOf(t, map[string]any{"docs/roadmap.md": piecedRoadmap("It is")}, check)(),
		"The checks of the pieces cannot be read now.", "The piece done <span class=\"why\">— not known</span>",
		"Of 7 pieces 7 are not known.")
}

func TestAPieceWhoseKindDoesNotFitGetsNoVerdict(t *testing.T) {
	t.Parallel()
	roadmap := strings.Replace(piecedRoadmap("It is"), "Done when: It is done.", "Holds while: It is done.", 1)
	body := projectOf(t, map[string]any{"docs/roadmap.md": roadmap}, aCheck(t, "It is"))()
	shows(t, body, "The piece done <span class=\"why\">— not checked</span>", "It gets no verdict")
	if strings.Contains(body, "Because of done.") || strings.Contains(body, "Done when: It is done.") {
		t.Errorf("shows a verdict, or words that the piece does not say:\n%s", body)
	}
}
