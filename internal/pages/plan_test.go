package pages_test

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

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
		"<p>1 of 5 rows has something under way.</p>",
		`<li value="1"><details data-fold="plan 1"><summary>What is in review <span class="why">— Something under way</span></summary>`,
		`<p class="why">To deliver</p><p>A task ends once for &lt;good&gt;.</p>`,
		"<p><strong>In review</strong></p>",
		`<p class="why">On main</p><p>The end.</p>`,
		`<p class="why">Under way</p><p>The trial</p>`,
		`<p class="why">Next</p><p>Later on</p>`,
		`<li value="2">`, "Nothing under way, but a next step",
		"<details><summary>The first sentence of a long cell.</summary><p>And more of it follows here. And",
		"<p><strong>My five requests</strong></p>", "<p>The world</p>", "<p>In order</p>",
		"<p><strong>After them</strong></p>", "<p>Denden asks</p>",
		`<li value="3">`, "Nothing under way or next is named", "<p>I can stop.</p>", "<p>Stop works</p>",
		`<li value="4">`, "Only in the order", "Nothing under way or next is named",
		`<li value="5">`, "Only where it stands", "Nothing under way or next is named",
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
