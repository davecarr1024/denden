package pages_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/pages"
)

const (
	planOrderHead  = "## The Order\n\nText.\n\n| | What to deliver on Den | How to challenge it |\n| --- | --- | --- |\n"
	planStandsHead = "## Where Each Piece Stands\n\n| | On `main` | Under way | Next |\n| --- | --- | --- | --- |\n"
)

var planSentences = "The first sentence of a long cell. " + strings.Repeat("And more of it follows here. ", 6)

var planOrderText = planOrderHead +
	"| 1. What is in review | A [task](x.md) ends **once** for <good>. | Try it. |\n" +
	"| 2. My five requests | " + planSentences + " | Count. |\n" +
	"| 3. My stop | I can stop. | Stop. |\n" +
	"| 4. Only in the order | | |\n\nMore text.\n"

var planStandsText = "## Where Each Piece Stands\n\n```\n| an | example |\n```\n\n" +
	"| | On `main` | Under way | Next |\n| --- | --- | --- | --- |\n" +
	"| 1. In review | The end. | The [trial](#trial) | Later on |\n" +
	"| 2. My five requests | The world | | In order |\n" +
	"| 2. After them | Denden asks | | |\n" +
	"| 3. My stop | Stop works | | |\n" +
	"| 5. Only where it stands |\n\n" +
	"### What Comes First\n\n| 9. Of another section | No | No | No |\n"

func planDocuments(t *testing.T, order, stands string) *shelf {
	t.Helper()
	return shelved(t, map[string]any{"docs/roadmap.md": order, "docs/standing.md": stands})
}

// planOf is the part of Bootstrap about the plan.
func planOf(t *testing.T, body string) string {
	t.Helper()
	_, after, found := strings.Cut(body, `<section id="plan">`)
	part, _, ended := strings.Cut(after, "</section>")
	if !found || !ended {
		t.Fatalf("the page shows no plan:\n%s", body)
	}
	return part
}

func TestThePlanIsShownRowByRow(t *testing.T) {
	t.Parallel()
	body := changesWith(t, planDocuments(t, planOrderText, planStandsText))()
	inOrder(t, body, `<section id="plan">`, `<section id="now">`, `<section id="next">`)
	part := planOf(t, body)
	inOrder(t, part,
		`<details data-fold="plan"><summary><h2><a href="/plan">The plan</a></h2></summary>`,
		"<p>1 of 4 rows is known to have something under way. It is not known for 1 row that docs/standing.md does not list. 1 more row is listed only in docs/standing.md, and not counted.</p>",
		`<li value="1"><details data-fold="plan 1"><summary>What is in review <span class="why">— Under way: the trial</span></summary>`,
		`<p class="why">To deliver</p><p>A task ends once for &lt;good&gt;.</p>`,
		"<p><strong>In review</strong></p>",
		`<p class="why">On main</p><p>The end.</p>`,
		`<p class="why">Under way</p><p>The trial</p>`,
		`<p class="why">Next</p><p>Later on</p>`,
		`<li value="2">`, "— Next: In order</span>",
		"<details><summary>The first sentence of a long cell.</summary><p>And more of it follows here. And",
		"<p><strong>My five requests</strong></p>", "<p>The world</p>", "<p>In order</p>",
		"<p><strong>After them</strong></p>", "<p>Denden asks</p>",
		`<li value="3">`, "No work named under way or next", "<p>I can stop.</p>", "<p>Stop works</p>",
		`<li value="4">`, "Only in the order", "Not listed in where each piece stands",
		`<li value="5">`, "Only where it stands", "No work named under way or next",
		"From docs/roadmap.md on main at revision abc123, read <time",
		"From docs/standing.md on main at revision abc123, read <time",
	)
	// Empty cells are left out, and a row that has the title of its one line says it once.
	for label, want := range map[string]int{"To deliver": 3, "On main": 4, "Under way": 1, "Next": 2} {
		if got := strings.Count(part, `<p class="why">`+label+`</p>`); got != want {
			t.Errorf("%q is there %d times, want %d:\n%s", label, got, want, part)
		}
	}
	for _, unwanted := range []string{"x.md", "#trial", "<strong>My stop", "example", "Of another section", "How to challenge", "Try it", "flag", "%"} {
		if strings.Contains(part, unwanted) {
			t.Errorf("want no %q:\n%s", unwanted, part)
		}
	}
}

// Of the lines with one number, the first that has something under way is told
// beside the title, in its first words.
func TestARowOfThePlanSaysWhatIsUnderWay(t *testing.T) {
	t.Parallel()
	stands := planStandsHead +
		"| 1. First | | | A next step |\n" +
		"| 1. Second | | The rest of the steps of a proposal that I approved | |\n" +
		"| 1. Third | | A later piece of work | |\n" +
		"| 2. Fourth | | Codex as writer | |\n"
	part := planOf(t, changesWith(t, planDocuments(t, planOrderText, stands))())
	inOrder(t, part,
		"— Under way: the rest of the steps of a proposal…</span>",
		"— Under way: Codex as writer</span>",
	)
}

func TestATableOfThePlanThatCannotBeReadIsNamed(t *testing.T) {
	t.Parallel()
	const (
		noOrder  = "docs/roadmap.md has no section “The Order”."
		badOrder = "The section “The Order” of docs/roadmap.md does not hold the table"
		noStands = "docs/standing.md has no section “Where Each Piece Stands”."
		bad      = "The section “Where Each Piece Stands” of docs/standing.md does not hold the table"
	)
	for name, test := range map[string]struct{ order, stands, want string }{
		"no order":          {"## Other\n", planStandsText, noOrder},
		"no table of order": {"## The Order\n\nNothing.\n", planStandsText, badOrder},
		"no section":        {planOrderText, "## Other\n", noStands},
		"no table":          {planOrderText, "## Where Each Piece Stands\n\nNothing.\n", bad},
		"only a head":       {planOrderText, planStandsHead, bad},
		"too few columns":   {planOrderText, "## Where Each Piece Stands\n\n| | On `main` |\n| - | - |\n| 1. A | b |\n", bad},
		"other columns":     {planOrderText, "## Where Each Piece Stands\n\n| | Next | Under way | On `main` |\n| - | - | - | - |\n| 1. A | b | c | d |\n", bad},
		"no number":         {planOrderText, planStandsHead + "| A | b | c | d |\n", bad},
		"a cell too many":   {planOrderText, planStandsHead + "| 1. A | b | c | d | e |\n", bad},
	} {
		body := changesWith(t, planDocuments(t, test.order, test.stands))()
		part := planOf(t, body)
		if !strings.Contains(part, test.want) || strings.Count(part, `class="flag"`) != 1 || !strings.Contains(part, "<li value=") {
			t.Errorf("%s: want the rows of the other table, and one sentence that says %q:\n%s", name, test.want, part)
		}
		// Without where the pieces stand, nothing is said of where a row stands.
		stands := test.stands == planStandsText
		if strings.Contains(part, "something under way.") != stands || strings.Contains(part, "— ") != stands {
			t.Errorf("%s: says where the rows stand: %v, want %v:\n%s", name, !stands, stands, part)
		}
		shows(t, body, `<section id="now">`, `<section id="next">`)
	}
}

func TestAReaderSeesNothingOfThePlan(t *testing.T) {
	t.Parallel()
	knowledge := planDocuments(t, planOrderText, planStandsText)
	api := around(checked{changing{tree: []*taskv1.Task{}}, knowledge})
	api.Knowledge = knowledge
	handler := authority.Entrance(authority.Only([]string{"ann"}))(pages.Handler(api, "denden", "", nil))
	read := func(login string) string {
		request, answer := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/bootstrap", http.NoBody), httptest.NewRecorder()
		request.Header.Set("Tailscale-User-Login", login)
		handler.ServeHTTP(answer, request)
		return planOf(t, answer.Body.String())
	}
	shows(t, read("ann"), "Only in the order")
	part := read("eve")
	const refusal = "Only who may act here sees what the project documents say."
	if strings.Count(part, refusal) != 1 || strings.Contains(part, "<li") || strings.Contains(part, "Only in the order") {
		t.Errorf("want one sentence and nothing that was kept:\n%s", part)
	}
}

// mapPages serves the pages over the documents, and reads one as who is named.
func mapPages(t *testing.T, knowledge *shelf) func(path, login string) string {
	t.Helper()
	api := around(checked{changing{tree: []*taskv1.Task{}}, knowledge})
	api.Knowledge = knowledge
	handler := authority.Entrance(authority.Only([]string{"ann"}))(pages.Handler(api, "denden", "", nil))
	return func(path, login string) string {
		t.Helper()
		request, answer := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody), httptest.NewRecorder()
		request.Header.Set("Tailscale-User-Login", login)
		handler.ServeHTTP(answer, request)
		if answer.Code != http.StatusOK {
			t.Fatalf("%s gave %d:\n%s", path, answer.Code, answer.Body.String())
		}
		return answer.Body.String()
	}
}

func TestThePlanIsAMapOfCells(t *testing.T) {
	t.Parallel()
	read := mapPages(t, planDocuments(t, planOrderText, planStandsText))
	body := read("/plan", "ann")
	inOrder(t, body,
		`<div class="plan-map">`,
		`<li value="1"><details name="plan-cell" data-fold="cell 1"><summary class="under-way"><span class="number">1</span> <strong>What is in review</strong> <span class="why">Under way: the trial</span></summary>`,
		`<h2>What is in review</h2>`,
		`<p class="why">To deliver</p><p>A task ends once for &lt;good&gt;.</p>`,
		`<p class="why">On main</p><p>The end.</p>`,
		`<p class="why">Under way</p><p>The trial</p>`,
		`<p class="why">Next</p><p>Later on</p>`,
		`<li value="2">`, `<summary><span class="number">2</span>`, "Next: In order",
		`<li value="3">`, "No work named under way or next",
		`<li value="4">`, "Not listed in where each piece stands",
		`<li value="5">`, "Only where it stands",
		`<a href="/world">Back to the world</a>`,
	)
	if got := strings.Count(body, `class="under-way"`); got != 1 {
		t.Errorf("%d cells have the outline of what is under way, want 1:\n%s", got, body)
	}
	shows(t, read("/world", "ann"), `<a href="/plan">The plan</a>`)
}

func TestTheMapOfThePlanNamesATableThatCannotBeRead(t *testing.T) {
	t.Parallel()
	body := mapPages(t, planDocuments(t, planOrderText, "## Other\n"))("/plan", "ann")
	shows(t, body, "docs/standing.md has no section “Where Each Piece Stands”.", "<strong>Only in the order</strong></summary>")
	if strings.Contains(body, `class="under-way"`) || strings.Contains(body, "under way or next") {
		t.Errorf("says where the rows stand without the table that says it:\n%s", body)
	}
}

func TestAReaderSeesNothingOfTheMapOfThePlan(t *testing.T) {
	t.Parallel()
	read := mapPages(t, planDocuments(t, planOrderText, planStandsText))
	shows(t, read("/plan", "ann"), "Only in the order")
	body := read("/plan", "eve")
	shows(t, body, "Only who may act here sees what the project documents say.")
	if strings.Contains(body, "<li value=") || strings.Contains(body, "Only in the order") {
		t.Errorf("shows a reader what was kept:\n%s", body)
	}
}

// turning is Knowledge that has the other of two editions at every look.
type turning struct {
	knowledgev1connect.KnowledgeServiceClient
	editions [2]*shelf
	looks    *atomic.Int32
}

func (k turning) ListItems(ctx context.Context, r *connect.Request[knowledgev1.ListItemsRequest]) (*connect.Response[knowledgev1.ListItemsResponse], error) {
	return k.editions[k.looks.Add(1)%2].ListItems(ctx, r)
}

func (k turning) GetVersion(ctx context.Context, r *connect.Request[knowledgev1.GetVersionRequest]) (*connect.Response[knowledgev1.GetVersionResponse], error) {
	if r.Msg.Version == k.editions[1].version {
		return k.editions[1].GetVersion(ctx, r)
	}
	return k.editions[0].GetVersion(ctx, r)
}

// turned is the scheduler that checked both editions.
type turned struct {
	changing
	editions [2]*shelf
}

func (s turned) Get(ctx context.Context, r *connect.Request[taskv1.GetRequest]) (*connect.Response[taskv1.GetResponse], error) {
	if r.Msg.Id == s.editions[1].checkedBy {
		return checked{shelf: s.editions[1]}.Get(ctx, r)
	}
	return checked{shelf: s.editions[0]}.Get(ctx, r)
}

// A row can have another number in a newer edition.
func TestBothTablesOfThePlanAreOfOneEdition(t *testing.T) {
	t.Parallel()
	var editions [2]*shelf
	for i, name := range []string{"Old", "New"} {
		editions[i] = planDocuments(t, planOrderHead+"| 1. "+name+" | It waits. | Try. |\n",
			planStandsHead+"| 1. "+name+" | | "+name+" work | |\n\n## What Comes First\n\n1. **"+name+" step.** Because.\n")
	}
	editions[1].version, editions[1].checkedBy = 2, "docs-abc123-1"
	knowledge := turning{editions: editions, looks: &atomic.Int32{}}
	api := around(turned{changing{tree: []*taskv1.Task{}}, editions})
	api.Knowledge = knowledge
	answer := httptest.NewRecorder()
	pages.Handler(api, "denden", "", nil).ServeHTTP(answer, httptest.NewRequest(http.MethodGet, "/bootstrap", nil))
	part := planOf(t, answer.Body.String())
	name, other := "Old", "New"
	if strings.Contains(part, "<summary>New ") {
		name, other = other, name
	}
	shows(t, part, "<summary>"+name+" ", "<p>"+name+" work</p>")
	if strings.Contains(part, other) {
		t.Errorf("the plan joins two editions:\n%s", part)
	}
	// What comes next stands on the same page, and is of the same edition.
	shows(t, answer.Body.String(), "<summary>"+name+" step.</summary>")
}

// The page and the documents cannot drift apart unnoticed.
func TestTheRealDocumentsShowThePlan(t *testing.T) {
	t.Parallel()
	files := map[string]string{}
	for _, path := range []string{"../../docs/roadmap.md", "../../docs/standing.md"} {
		text, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		files[path] = string(text)
	}
	part := planOf(t, changesWith(t, planDocuments(t, files["../../docs/roadmap.md"], files["../../docs/standing.md"]))())
	if strings.Contains(part, `class="flag"`) {
		t.Fatalf("the tables have lost their form:\n%s", part)
	}
	shows(t, part, "something under way.", `data-fold="plan 1"`, `<p class="why">To deliver</p>`, `<p class="why">On main</p>`)
}
