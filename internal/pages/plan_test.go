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
	body := projectWith(t, planDocuments(t, planOrderText, planStandsText))()
	part := planOf(t, body)
	inOrder(t, part,
		`<details data-fold="plan" open><summary><h2>The plan</h2></summary>`,
		`<p><a href="/world">The map of the plan</a></p>`,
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
	)
	// How many are under way and the editions stand once, outside the plan.
	shows(t, body, "<p>1 of 4 rows is known to have something under way. It is not known for 1 row that docs/standing.md does not list. 1 more row is listed only in docs/standing.md, and not counted.</p>",
		"docs/roadmap.md at revision abc123", "docs/standing.md at revision abc123")
	if strings.Count(body, "something under way.") != 1 || strings.Contains(body, "on main at revision") || strings.Count(body, `href="/world">The`) != 1 {
		t.Errorf("says something twice:\n%s", body)
	}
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
	part := planOf(t, projectWith(t, planDocuments(t, planOrderText, stands))())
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
		body := projectWith(t, planDocuments(t, test.order, test.stands))()
		part := planOf(t, body)
		if !strings.Contains(part, test.want) || strings.Count(part, `class="flag"`) != 1 || !strings.Contains(part, "<li value=") {
			t.Errorf("%s: want the rows of the other table, and one sentence that says %q:\n%s", name, test.want, part)
		}
		// Without where the pieces stand, nothing is said of where a row stands.
		stands := test.stands == planStandsText
		if strings.Contains(body, "something under way.") != stands || strings.Contains(part, "— ") != stands {
			t.Errorf("%s: says where the rows stand: %v, want %v:\n%s", name, !stands, stands, part)
		}
		shows(t, body, `<h2>Approvals and limits</h2>`)
	}
}

func TestAReaderSeesNothingOfThePlan(t *testing.T) {
	t.Parallel()
	knowledge := planDocuments(t, planOrderText, planStandsText)
	api := around(checked{changing{tree: []*taskv1.Task{}}, knowledge})
	api.Knowledge = knowledge
	handler := authority.Entrance(authority.Only([]string{"ann"}))(pages.Handler(api, "denden", "", nil))
	read := func(login string) string {
		request, answer := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/project", http.NoBody), httptest.NewRecorder()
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

func TestTheOldAddressOfThePlanLeadsToTheWorld(t *testing.T) {
	t.Parallel()
	served := pagesOfWork(planDocuments(t, planOrderText, planStandsText), plannedWork{})
	for login, want := range map[string]string{"ann": "/world#plan:0", "eve": "/world"} {
		request, answer := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/plan", http.NoBody), httptest.NewRecorder()
		request.Header.Set("Tailscale-User-Login", login)
		served.ServeHTTP(answer, request)
		if got := answer.Header().Get("Location"); answer.Code != http.StatusFound || got != want {
			t.Errorf("%s: status %d to %q, want a redirect to %q", login, answer.Code, got, want)
		}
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
	pages.Handler(api, "denden", "", nil).ServeHTTP(answer, httptest.NewRequest(http.MethodGet, "/project", nil))
	part := planOf(t, answer.Body.String())
	name, other := "Old", "New"
	if strings.Contains(part, "<summary>New ") {
		name, other = other, name
	}
	shows(t, part, "<summary>"+name+" ", "<p>"+name+" work</p>")
	if strings.Contains(part, other) {
		t.Errorf("the plan joins two editions:\n%s", part)
	}
	// What comes next stays on Bootstrap, as nothing stands in two tabs.
	if strings.Contains(answer.Body.String(), " step.</summary>") {
		t.Errorf("Project shows what comes next:\n%s", answer.Body)
	}
}

// plannedWork is a scheduler with requests that are not over, and the choices
// that some of them were made by.
type plannedWork struct {
	checked
	open, later []*taskv1.Task
	arrived     *atomic.Bool // Whether the later requests are there too.
	choices     map[string]*taskv1.Task
	fails       string // Which read fails: "choice" or "slow".
	read        *[]string
}

func (w plannedWork) requests() []*taskv1.Task {
	if w.arrived != nil && w.arrived.Load() {
		return slices.Concat(w.open, w.later)
	}
	return w.open
}

func (w plannedWork) List(_ context.Context, r *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	response := &taskv1.ListResponse{ReadAt: timestamppb.New(noon)}
	switch {
	case r.Msg.Root != "":
		for _, t := range w.requests() {
			if t.Id == r.Msg.Root {
				response.Tasks = []*taskv1.Task{t}
			}
		}
	case r.Msg.Progress == taskv1.Progress_PROGRESS_UNFINISHED:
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

// rowOfWorld is what the panel of the end of a row says.
func rowOfWorld(t *testing.T, body, number string) string {
	t.Helper()
	_, after, found := strings.Cut(body, `data-number="`+number+`"`)
	part, _, ended := strings.Cut(after, "</template>")
	if !found || !ended {
		t.Fatalf("the world has no row %s:\n%s", number, body)
	}
	return part
}

func quoting(path, words string) *planningv1.Piece {
	return &planningv1.Piece{Path: "docs/" + path, Words: words}
}

func TestTheRowsOfTheWorldSayWhatIsAtWork(t *testing.T) {
	t.Parallel()
	work := plannedWork{}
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
	work.open = append(work.open,
		asking(t, "job", "By hand", taskv1.State_STATE_READY),
		asking(t, "wish-abc", "From the box", taskv1.State_STATE_READY),
		asking(t, "next-11-change", "Only named like one", taskv1.State_STATE_READY),
	)
	body := worldRead(t, work, "ann")
	shows(t, rowOfWorld(t, body, "1"), "Requests now", `data-go="next-1-change"`, `data-go="next-2-change"`)
	shows(t, rowOfWorld(t, body, "3"), `data-go="next-3-change"`, ">For the stop</a>")
	shows(t, rowOfWorld(t, body, "2"), "No request is at work on this row.")
	shows(t, body, "11 requests now, 8 of them with no recorded place in the plan.</p>")
}

// A choice that is not read in time costs no more than what it says.
func TestTheWorldIsShownWhereAChoiceIsSlow(t *testing.T) {
	t.Parallel()
	work := plannedWork{fails: "slow"}
	work.chose(t, "next-1", "Wrapped words", quoting("roadmap.md", "I can stop."))
	shows(t, worldRead(t, work, "ann"), "For 1 of them the place is not known.", "Only in the order")
}

func TestAReaderIsToldNothingOfTheRequestsOfThePlan(t *testing.T) {
	t.Parallel()
	read := []string{}
	work := plannedWork{read: &read}
	work.chose(t, "next-1", "Wrapped words", quoting("roadmap.md", "I can stop."))
	body := worldRead(t, work, "eve")
	if strings.Contains(body, `class="branches"`) || strings.Contains(body, "Requests now") || len(read) > 0 {
		t.Errorf("tells a reader of the plan, or read %v:\n%s", read, body)
	}
}

func TestTheCenterSaysWhatIsWrongWithTheTables(t *testing.T) {
	t.Parallel()
	body := readWorld(t, pagesOfWork(planDocuments(t, planOrderText, "## Other\n"), plannedWork{}), "ann")
	shows(t, body, `<p class="flag">docs/standing.md has no section “Where Each Piece Stands”.</p>`,
		"From docs/roadmap.md on main at revision abc123, read <time")

	// Without the order there are no branches, and the center has every row of
	// the other table, with the requests at it.
	work := plannedWork{}
	work.chose(t, "next-1", "For the stop", quoting("standing.md", "Stop works"))
	body = readWorld(t, pagesOfWork(planDocuments(t, "## Other\n", planStandsText), work), "ann")
	inOrder(t, body, `<a class="goal" href="/project#plan-rows">`,
		`<p class="flag">docs/roadmap.md has no section “The Order”.</p>`,
		"<h4>Only in docs/standing.md</h4>", "<summary>1. In review",
		"<summary>3. My stop", `data-go="next-1-change"`, "<summary>5. Only where it stands",
		"From docs/standing.md on main at revision abc123, read <time")
	if strings.Contains(body, "data-number=") || strings.Contains(body, "data-unplaced") {
		t.Errorf("want no branch, and no request said to have no place:\n%s", body)
	}
}

// lapsing is Knowledge that cannot be read once it is gone.
type lapsing struct {
	knowledgev1connect.KnowledgeServiceClient
	gone *atomic.Bool
}

func (l lapsing) ListItems(ctx context.Context, r *connect.Request[knowledgev1.ListItemsRequest]) (*connect.Response[knowledgev1.ListItemsResponse], error) {
	if l.gone.Load() {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("secret detail"))
	}
	return l.KnowledgeServiceClient.ListItems(ctx, r)
}

func TestTheCenterStaysOnceThePlanWasRead(t *testing.T) {
	t.Parallel()
	knowledge := planDocuments(t, planOrderText, planStandsText)
	gone := &atomic.Bool{}
	api := around(checked{changing{}, knowledge})
	api.Knowledge = lapsing{knowledge, gone}
	served := authority.Entrance(authority.Only([]string{"ann"}))(pages.Handler(api, "denden", "", nil))
	gone.Store(true)
	if body := readWorld(t, served, "ann"); strings.Contains(body, `class="goal"`) {
		t.Errorf("want no body before the plan was ever read:\n%s", body)
	}
	gone.Store(false)
	shows(t, readWorld(t, served, "ann"), `<a class="goal" href="/project#plan-rows">`)
	gone.Store(true)
	shows(t, readWorld(t, served, "ann"), `data-unread="yes"`, "The goal is not known.",
		"Denden cannot read the project documents now.")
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
	body := projectWith(t, planDocuments(t, files["../../docs/roadmap.md"], files["../../docs/standing.md"]))()
	part := planOf(t, body)
	if strings.Contains(part, `class="flag"`) {
		t.Fatalf("the tables have lost their form:\n%s", part)
	}
	shows(t, body, "something under way.")
	shows(t, part, `data-fold="plan 1"`, `<p class="why">To deliver</p>`, `<p class="why">On main</p>`)
}
