package pages_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	planningv1 "github.com/davecarr1024/denden/gen/denden/planning/v1"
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
		`<details data-fold="plan"><summary><h2>The plan</h2></summary>`,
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
	// The world has no link to it in its corner.
	if world := read("/world", "ann"); strings.Contains(world, `class="to-plan"`) {
		t.Errorf("the corner of the world still leads to the plan:\n%s", world)
	}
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

// plannedWork is a scheduler with requests that are not over, and the choices
// that some of them were made by.
type plannedWork struct {
	checked
	open, later []*taskv1.Task
	arrived     *atomic.Bool // Whether the later requests are there too.
	choices     map[string]*taskv1.Task
	over        string // A request that ends after the list of them was read.
	fails       string // Which read fails: "list", "tree", "choice" or "slow".
	read        *[]string
}

func (w plannedWork) requests() []*taskv1.Task {
	if w.arrived != nil && w.arrived.Load() {
		return slices.Concat(w.open, w.later)
	}
	return w.open
}

func (w plannedWork) List(_ context.Context, r *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	unavailable := connect.NewError(connect.CodeUnavailable, errors.New("secret detail"))
	response := &taskv1.ListResponse{ReadAt: timestamppb.New(noon)}
	switch {
	case r.Msg.Root != "":
		if w.fails == "tree" {
			return nil, unavailable
		}
		for _, t := range w.requests() {
			if t.Id != r.Msg.Root {
				continue
			}
			if t.Id == w.over {
				t = &taskv1.Task{Id: t.Id, Contract: t.Contract, State: taskv1.State_STATE_SUCCEEDED, Input: t.Input}
			}
			response.Tasks = []*taskv1.Task{t}
		}
	case r.Msg.Progress == taskv1.Progress_PROGRESS_UNFINISHED:
		if w.fails == "list" {
			return nil, unavailable
		}
		response.Tasks = w.requests()
	}
	return connect.NewResponse(response), nil
}

func (w plannedWork) Get(ctx context.Context, r *connect.Request[taskv1.GetRequest]) (*connect.Response[taskv1.GetResponse], error) {
	if !strings.HasPrefix(r.Msg.Id, "next-") {
		return w.checked.Get(ctx, r)
	}
	if w.read != nil {
		*w.read = append(*w.read, r.Msg.Id)
	}
	switch w.fails {
	case "choice":
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("secret detail"))
	case "slow":
		<-ctx.Done()
		return nil, connect.NewError(connect.CodeDeadlineExceeded, ctx.Err())
	}
	choice, found := w.choices[r.Msg.Id]
	if !found {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("no such task"))
	}
	return connect.NewResponse(&taskv1.GetResponse{Task: choice}), nil
}

// chose is a request that Denden chose for the words of a piece of work.
func (w *plannedWork) chose(t *testing.T, id, title string, piece *planningv1.Piece) {
	t.Helper()
	if w.choices == nil {
		w.choices = map[string]*taskv1.Task{}
	}
	w.choices[id] = &taskv1.Task{
		Id: id, State: taskv1.State_STATE_SUCCEEDED,
		Outcome: &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: packed(t, &planningv1.Choice{Pick: &planningv1.Pick{Piece: piece}})}},
	}
	w.open = append(w.open, asking(t, id+"-change", title, taskv1.State_STATE_READY))
}

func pagesOfWork(knowledge *shelf, work plannedWork) http.Handler {
	work.checked = checked{changing{}, knowledge}
	api := around(work)
	api.Knowledge = knowledge
	return authority.Entrance(authority.Only([]string{"ann"}))(pages.Handler(api, "denden", "", slog.New(slog.DiscardHandler)))
}

func planRead(t *testing.T, work plannedWork, login string) string {
	t.Helper()
	request, answer := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/plan", http.NoBody), httptest.NewRecorder()
	request.Header.Set("Tailscale-User-Login", login)
	pagesOfWork(planDocuments(t, planOrderText, planStandsText), work).ServeHTTP(answer, request)
	if answer.Code != http.StatusOK || strings.Contains(answer.Body.String(), "secret") {
		t.Fatalf("status = %d:\n%s", answer.Code, answer.Body.String())
	}
	return answer.Body.String()
}

func quoting(path, words string) *planningv1.Piece {
	return &planningv1.Piece{Path: "docs/" + path, Words: words}
}

func TestTheMapOfThePlanSaysWhatIsAtWork(t *testing.T) {
	t.Parallel()
	read := []string{}
	work := plannedWork{read: &read, over: "next-9-change"}
	// The words wrap where the row of the table does not.
	work.chose(t, "next-1", "Wrapped words", quoting("roadmap.md", "A [task](x.md) ends\n   **once**  for <good>."))
	work.chose(t, "next-2", "Second for the first row", quoting("standing.md", "The [trial](#trial) | Later on"))
	work.chose(t, "next-3", "For the stop", quoting("standing.md", "| 3. My stop | Stop\nworks |"))
	// None of these is in one row.
	work.chose(t, "next-4", "In no row", quoting("roadmap.md", "Words that no row has"))
	work.chose(t, "next-5", "In two rows", quoting("roadmap.md", "My "))
	work.chose(t, "next-6", "In another document", quoting("roadmap.md", "Denden asks"))
	work.chose(t, "next-7", "A finding", &planningv1.Piece{Finding: "f"})
	work.chose(t, "next-8", "Chose nothing", nil)
	work.choices["next-8"].Outcome = nil
	// It ends while the page is read.
	work.chose(t, "next-9", "Over meanwhile", quoting("roadmap.md", "I can stop."))
	work.chose(t, "next-10", "Over already", quoting("roadmap.md", "I can stop."))
	work.open[len(work.open)-1].State = taskv1.State_STATE_SUCCEEDED
	work.open = append(work.open,
		asking(t, "job", "By hand", taskv1.State_STATE_READY),
		asking(t, "wish-abc", "From the box", taskv1.State_STATE_READY),
		asking(t, "next-11-change", "Only named like one", taskv1.State_STATE_READY),
	)
	body := planRead(t, work, "ann")
	inOrder(t, body,
		`<li value="1">`, `Under way: the trial</span> <span class="why now">2 requests now</span></summary>`,
		`<p class="why">Requests now</p><ul class="requests"><li><a href="/world?id=next-1-change">Wrapped words</a></li><li><a href="/world?id=next-2-change">Second for the first row</a></li></ul>`,
		`<li value="2">`, `<li value="3">`, `<span class="why now">1 request now</span></summary>`,
		`<a href="/world?id=next-3-change">For the stop</a>`, `<li value="4">`, `</ol>`,
		`<p class="requests-now"><a href="/world">8 requests now are not matched to a row</a></p>`,
		"From docs/roadmap.md",
	)
	for _, unwanted := range []string{"In no row", "By hand", "Over meanwhile", "Over already", "not known just now"} {
		if strings.Contains(body, unwanted) {
			t.Errorf("want no %q:\n%s", unwanted, body)
		}
	}
	if slices.Contains(read, "next-9") || slices.Contains(read, "next-10") {
		t.Errorf("read the choice of a request that is over: %v", read)
	}
}

func TestOneRequestThatIsInNoRowOfThePlan(t *testing.T) {
	t.Parallel()
	work := plannedWork{open: []*taskv1.Task{asking(t, "job", "By hand", taskv1.State_STATE_READY)}}
	shows(t, planRead(t, work, "ann"), `<a href="/world">1 request now is not matched to a row</a>`)
}

func TestTheMapOfThePlanSaysNothingWithoutARequest(t *testing.T) {
	t.Parallel()
	body := planRead(t, plannedWork{}, "ann")
	if strings.Contains(body, "requests-now") || strings.Contains(body, "Requests now") {
		t.Errorf("want nothing of requests:\n%s", body)
	}
}

func TestTheMapOfThePlanSaysThatTheRequestsAreNotKnown(t *testing.T) {
	t.Parallel()
	for _, fails := range []string{"list", "tree", "choice", "slow"} {
		work := plannedWork{fails: fails}
		work.open = []*taskv1.Task{asking(t, "job", "By hand", taskv1.State_STATE_READY)}
		work.chose(t, "next-1", "Wrapped words", quoting("roadmap.md", "I can stop."))
		body := planRead(t, work, "ann")
		shows(t, body, "Which requests are at work is not known just now.", "Only in the order", "From docs/roadmap.md")
		for _, unwanted := range []string{"request now", "requests now", "not matched", "Wrapped words"} {
			if strings.Contains(body, unwanted) {
				t.Errorf("%s: want no %q:\n%s", fails, unwanted, body)
			}
		}
	}
}

func TestAReaderIsToldNothingOfTheRequestsOfThePlan(t *testing.T) {
	t.Parallel()
	read := []string{}
	work := plannedWork{read: &read}
	work.chose(t, "next-1", "Wrapped words", quoting("roadmap.md", "I can stop."))
	body := planRead(t, work, "eve")
	if strings.Contains(body, "requests-now") || strings.Contains(body, "Requests now") ||
		strings.Contains(body, "Wrapped words") || len(read) > 0 {
		t.Errorf("tells a reader of requests, or read %v:\n%s", read, body)
	}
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
