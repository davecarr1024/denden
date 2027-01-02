package pages_test

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/project"
)

// The parts of a roadmap, in the order in which the real one has them.
const goalPart = "## The Goal\n\n**Bootstrapped means [working](#x) alone.** This remains open.\n\nA second paragraph of the goal.\n\n"

const runPart = "### Days Without A Session\n\nIt starts when all of this is true:\n\n- Rows are in use,\n  on Den.\n- I can stop it.\n\n" +
	"```\n## inside a fence\n```\n\n| Measure | Reached when |\n| --- | --- |\n| What a session did | Nothing |\n\n"

const firmPart = "## What Stays Firm\n\n- Checks stay *on*.\n\n### Also\n\n1. Caps hold.\n\n"

// shelf is Knowledge that holds the project documents, or fails to give them.
type shelf struct {
	knowledgev1connect.KnowledgeServiceClient
	item                string
	version             int32
	value               *anypb.Any
	listFails, getFails bool
	gets                int
	// checkedBy names the reconciliation of the documents, which recorded the
	// version recorded, or the one on the shelf if that is zero.
	checkedBy  string
	recorded   int32
	checkFails bool
}

// checked is a scheduler that holds the reconciliation of what is on a shelf.
type checked struct {
	changing
	shelf *shelf
}

func (c checked) Get(_ context.Context, r *connect.Request[taskv1.GetRequest]) (*connect.Response[taskv1.GetResponse], error) {
	if c.shelf.checkFails {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("secret detail"))
	}
	if r.Msg.Id != c.shelf.checkedBy {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("no such task"))
	}
	value, err := anypb.New(&reviewv1.ReconcileDocumentsResponse{
		Ref: &knowledgev1.Ref{Item: project.Documents, Version: cmp.Or(c.shelf.recorded, c.shelf.version)},
	})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&taskv1.GetResponse{Task: &taskv1.Task{
		Outcome: &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: value}},
	}}), nil
}

func shelved(t *testing.T, files map[string]any) *shelf {
	t.Helper()
	documents, err := structpb.NewStruct(files)
	if err != nil {
		t.Fatal(err)
	}
	value, err := anypb.New(documents)
	if err != nil {
		t.Fatal(err)
	}
	return &shelf{item: project.Documents, version: 1, value: value, checkedBy: "docs-abc123-0"}
}

func roadmapOf(t *testing.T, text string) *shelf {
	t.Helper()
	return shelved(t, map[string]any{"docs/roadmap.md": text})
}

func (s *shelf) ListItems(context.Context, *connect.Request[knowledgev1.ListItemsRequest]) (*connect.Response[knowledgev1.ListItemsResponse], error) {
	if s.listFails {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("secret detail"))
	}
	response := &knowledgev1.ListItemsResponse{}
	if s.item != "" {
		response.Items = []*knowledgev1.VersionSummary{{
			Ref: &knowledgev1.Ref{Item: s.item, Version: s.version}, Source: &knowledgev1.Source{Revision: "abc123"},
			RecordedAt: timestamppb.New(noon),
		}}
	}
	return connect.NewResponse(response), nil
}

func (s *shelf) GetVersion(context.Context, *connect.Request[knowledgev1.GetVersionRequest]) (*connect.Response[knowledgev1.GetVersionResponse], error) {
	s.gets++
	if s.getFails {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("secret detail"))
	}
	return connect.NewResponse(&knowledgev1.GetVersionResponse{Version: &knowledgev1.Version{Value: s.value}}), nil
}

// changesWith returns a reader of the page Bootstrap, which lists one change.
func changesWith(t *testing.T, knowledge *shelf) func() string {
	t.Helper()
	api := around(checked{changing{tree: []*taskv1.Task{{Id: "job", Contract: develop.DevelopChange.Name, State: taskv1.State_STATE_SUCCEEDED}}}, knowledge})
	api.Knowledge = knowledge
	handler := pages.Handler(api, "denden", "", nil)
	return func() string {
		t.Helper()
		answer := httptest.NewRecorder()
		handler.ServeHTTP(answer, httptest.NewRequest(http.MethodGet, "/bootstrap", nil))
		body := answer.Body.String()
		if answer.Code != http.StatusOK || !strings.Contains(body, `<h1 id="list">Changes</h1>`) || !strings.Contains(body, `<tr data-task="job"`) {
			t.Fatalf("status = %d, want the list of changes:\n%s", answer.Code, body)
		}
		return body
	}
}

// projectWith returns a reader of the page Project, over the same as changesWith.
func projectWith(t *testing.T, knowledge *shelf) func() string {
	t.Helper()
	api := around(checked{changing{tree: []*taskv1.Task{{Id: "job", Contract: develop.DevelopChange.Name, State: taskv1.State_STATE_SUCCEEDED}}}, knowledge})
	api.Knowledge = knowledge
	handler := pages.Handler(api, "denden", "", nil)
	return func() string {
		t.Helper()
		answer := httptest.NewRecorder()
		handler.ServeHTTP(answer, httptest.NewRequest(http.MethodGet, "/project", nil))
		body := answer.Body.String()
		if answer.Code != http.StatusOK || !strings.Contains(body, `<h1>The project</h1>`) {
			t.Fatalf("status = %d, want the page Project:\n%s", answer.Code, body)
		}
		return body
	}
}

func shows(t *testing.T, body string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(body, want) {
			t.Errorf("the page does not show %q:\n%s", want, body)
		}
	}
}

func TestTheGoalIsFirstAndFollowsTheRoadmap(t *testing.T) {
	t.Parallel()
	knowledge := roadmapOf(t, goalPart+runPart+firmPart)
	read := changesWith(t, knowledge)
	body := read()
	shows(t, body,
		`<a href="#list">Jump to the list of changes</a>`, "There is no record of who helped yet.",
		`<a href="/project">The plan, the goal and what stays firm are on Project</a>`,
		`<p>What a session did — Reached when: Nothing</p><p class="why">Not measured yet</p>`,
		"at revision abc123, version 1",
	)
	project := projectWith(t, roadmapOf(t, goalPart+runPart+firmPart))()
	shows(t, body+project,
		"<p>Bootstrapped means working alone. This remains open.</p>",
		"A second paragraph of the goal.", `<p>Checks stay on.</p><p class="why">Not measured yet</p>`,
		"<p>Also</p>", "<p>Caps hold.</p>", "Rows are in use, on Den.", "inside a fence",
	)
	if strings.Contains(body, "A second paragraph") || strings.Contains(project, "What a session did") {
		t.Error("want nothing in two tabs")
	}
	if strings.Contains(body+project, "has no “") || strings.Index(body, `id="goal"`) > strings.Index(body, `id="list"`) {
		t.Errorf("want the goal first, with no section missing:\n%s", body)
	}

	// The same version is not fetched again. A newer one is. The page reads three
	// documents of it, each fetched once.
	read()
	if knowledge.gets != 3 {
		t.Errorf("the version was fetched %d times, want once for each document", knowledge.gets)
	}
	long := strings.Repeat("é", 150)
	newer := roadmapOf(t, goalPart+long+"\n\n### Days Without A Session\n\n| Measure | Reached when |\n| --- | --- |\n| Lost answers | None at all |\n")
	knowledge.value, knowledge.version, knowledge.checkedBy = newer.value, 2, "docs-abc123-1"
	body = read()
	shows(t, body, "Lost answers — Reached when: None at all", "version 2")
	if strings.Contains(body, "What a session did") || knowledge.gets != 6 {
		t.Errorf("the page keeps the old version, after %d fetches:\n%s", knowledge.gets, body)
	}
	shows(t, projectWith(t, newer)(), "<summary>"+strings.Repeat("é", 140)+"…</summary><p>"+long+"</p>")
}

func TestEachMissingSectionIsNamed(t *testing.T) {
	t.Parallel()
	for name, text := range map[string]string{
		"The Goal":               runPart + firmPart,
		"What Stays Firm":        goalPart + runPart,
		"Days Without A Session": goalPart + firmPart,
	} {
		body := changesWith(t, roadmapOf(t, text))() + projectWith(t, roadmapOf(t, text))()
		shows(t, body, "has no “"+name+"” section", "Can Denden develop itself without a session?")
		if strings.Count(body, "has no “") != 1 || strings.Contains(body, "<h2>"+name+"</h2>") {
			t.Errorf("want only %s missing:\n%s", name, body)
		}
	}
}

func TestTheListStaysWithoutTheRoadmap(t *testing.T) {
	t.Parallel()
	with := func(change func(*shelf)) *shelf {
		s := roadmapOf(t, goalPart)
		change(s)
		return s
	}
	for name, test := range map[string]struct {
		knowledge *shelf
		want      string
	}{
		"not synced":      {with(func(s *shelf) { s.item = "" }), "have not been synced yet."},
		"another item":    {with(func(s *shelf) { s.item = project.Documents + "-other" }), "have not been synced yet."},
		"no list":         {with(func(s *shelf) { s.listFails = true }), "cannot read the project documents now."},
		"no version":      {with(func(s *shelf) { s.getFails = true }), "cannot read the project documents now."},
		"no value":        {with(func(s *shelf) { s.value = nil }), "a form that this program does not know"},
		"no roadmap":      {shelved(t, map[string]any{"README.md": "read me"}), "hold no docs/roadmap.md"},
		"a large roadmap": {roadmapOf(t, strings.Repeat("x", 256<<10+1)), "too large to show"},
		"edited by hand":  {with(func(s *shelf) { s.checkedBy = "" }), "no record that it checked"},
		"another checked": {with(func(s *shelf) { s.recorded = 2 }), "no record that it checked"},
		"no check":        {with(func(s *shelf) { s.checkFails = true }), "cannot read the project documents now."},
	} {
		body := changesWith(t, test.knowledge)()
		shows(t, body, test.want, "Can Denden develop itself without a session?")
		if strings.Contains(body, "secret") || strings.Contains(body, "A second paragraph") {
			t.Errorf("%s: want neither detail nor roadmap:\n%s", name, body)
		}
	}
}

func TestAnEditionIsShownOnceItIsChecked(t *testing.T) {
	t.Parallel()
	knowledge := roadmapOf(t, goalPart)
	knowledge.checkedBy = ""
	read := projectWith(t, knowledge)
	shows(t, read(), "no record that it checked")
	// A later reconciliation saw the version itself and confirmed it.
	knowledge.checkedBy = "docs-abc123-1"
	shows(t, read(), "A second paragraph of the goal.")
}

func TestAnExampleHoldsNoSign(t *testing.T) {
	t.Parallel()
	example := "```\n- An example item.\n\n| Measure | Reached when |\n| --- | --- |\n| Example | Never |\n```\n"
	body := changesWith(t, roadmapOf(t, goalPart+"### Days Without A Session\n\n"+example))()
	shows(t, body, "<p>- An example item. | Measure | Reached when | | --- | --- | | Example | Never |</p></li>")
}

func TestTheRoadmapIsShownAsText(t *testing.T) {
	t.Parallel()
	body := projectWith(t, roadmapOf(t, "## The Goal\r\n\r\n<script>alert(1)</script> [go](javascript:x)\x1b\u202e\r\n"))()
	shows(t, body, "&lt;script&gt;alert(1)&lt;/script&gt; go[U&#43;001B][U&#43;202E]")
	if strings.Contains(body, "<script>alert") || strings.Contains(body, "javascript:") {
		t.Errorf("the page does not show the roadmap as text:\n%s", body)
	}
}
