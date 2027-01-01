package pages_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/anypb"

	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/pages"
)

const standingText = "# Where Things Stand\n\n## What Waits For Me\n\n" +
	"- **After the [trial](x.md):** whether a [model's yes](roadmap.md#a)\n  may <land> pages.\n\n" +
	"  A second paragraph.\n" +
	"- **A suggestion** that is not built.\n" +
	"1. **Only a title**\n\n## The Trial\n\nNot of the list.\n"

func standingOf(t *testing.T, text string) *shelf {
	t.Helper()
	return shelved(t, map[string]any{"docs/standing.md": text})
}

func waitingDecision(t *testing.T, id string) *taskv1.Task {
	t.Helper()
	input, err := anypb.New(&decisionv1.DecideRequest{Brief: &decisionv1.Brief{Title: "Decide " + id}})
	if err != nil {
		t.Fatal(err)
	}
	return &taskv1.Task{Id: id, CompleteInput: input, Human: true}
}

// outsidePage returns a reader of For you, on which one decision is open.
func outsidePage(t *testing.T, knowledge *shelf) func() string {
	t.Helper()
	api := around(checked{changing{tree: []*taskv1.Task{waitingDecision(t, "ask")}}, knowledge})
	api.Knowledge = knowledge
	handler := pages.Handler(api, "denden", "", nil)
	return func() string {
		t.Helper()
		answer := httptest.NewRecorder()
		handler.ServeHTTP(answer, httptest.NewRequest(http.MethodGet, "/for-you", nil))
		body := answer.Body.String()
		if answer.Code != http.StatusOK {
			t.Fatalf("status = %d, want the page:\n%s", answer.Code, body)
		}
		// Whatever waits outside, the decision is shown, and alone is counted.
		shows(t, body, "<title>(1) For you</title>", `<a href="/decision?id=ask">Decide ask</a>`)
		return body
	}
}

// outsideOf is the part of a page about what waits outside Den.
func outsideOf(t *testing.T, body string) string {
	t.Helper()
	_, after, found := strings.Cut(body, `<section id="outside">`)
	part, _, ended := strings.Cut(after, "</section>")
	if !found || !ended {
		t.Fatalf("the page says nothing of what waits outside:\n%s", body)
	}
	return part
}

func TestWhatWaitsOutsideDen(t *testing.T) {
	t.Parallel()
	knowledge := standingOf(t, standingText)
	read := outsidePage(t, knowledge)
	body := read()
	part := outsideOf(t, body)
	shows(t, part,
		"<details><summary>After the trial:</summary><p>whether a model&#39;s yes may &lt;land&gt; pages. A second paragraph.</p></details>",
		"<details><summary>A suggestion</summary><p>that is not built.</p></details>",
		"<li><p>Only a title</p></li>",
		`From main at revision abc123, read <time datetime="2026-12-27T12:00:00Z">`,
	)
	first, second := strings.Index(part, "After the trial"), strings.Index(part, "A suggestion")
	if first > second || second > strings.Index(part, "Only a title") {
		t.Errorf("want the titles in their order:\n%s", part)
	}
	for _, unwanted := range []string{"x.md", "roadmap.md#a", "Not of the list", "flag", "asks"} {
		if strings.Contains(part, unwanted) {
			t.Errorf("want no %q:\n%s", unwanted, part)
		}
	}
	if strings.Index(body, `id="open"`) > strings.Index(body, `id="outside"`) {
		t.Errorf("want it below the open decisions:\n%s", body)
	}

	// The same version is not fetched again. A newer one is.
	read()
	if knowledge.gets != 1 {
		t.Errorf("the version was fetched %d times, want once", knowledge.gets)
	}
	knowledge.value, knowledge.version = standingOf(t, "## What Waits For Me\r\n\r\n* **Something new**\r\n").value, 2
	// Nothing is shown of an edition that no reconciliation confirmed.
	knowledge.checkedBy = ""
	shows(t, outsideOf(t, read()), "no record that it checked")
	knowledge.checkedBy = "docs-abc123-1"
	shows(t, outsideOf(t, read()), "<li><p>Something new</p></li>")
}

func TestWhatWaitsOutsideIsSaidInOneLine(t *testing.T) {
	t.Parallel()
	const heading = "## What Waits For Me\n\n"
	const otherForm = "is not a list whose entries begin with a title in bold."
	unreadable := standingOf(t, standingText)
	unreadable.listFails = true
	for name, test := range map[string]struct {
		knowledge *shelf
		want      string
	}{
		"no section":        {standingOf(t, "## The Trial\n\n- **Title** rest.\n"), "has no “What Waits For Me” section."},
		"a paragraph":       {standingOf(t, heading+"Nothing now.\n"), otherForm},
		"no title":          {standingOf(t, heading+"- **Title** rest.\n- No title here.\n"), otherForm},
		"a title of spaces": {standingOf(t, heading+"- **  ** rest.\n"), otherForm},
		"an indented start": {standingOf(t, heading+"  - **Title** rest.\n"), otherForm},
		"text after it":     {standingOf(t, heading+"- **Title** rest.\n\nAnd more.\n"), otherForm},
		"a subsection":      {standingOf(t, heading+"### Soon\n\n- **Title** rest.\n"), otherForm},
		"no document":       {shelved(t, map[string]any{"README.md": "read me"}), "hold no docs/standing.md."},
		"unreadable":        {unreadable, "cannot read the project documents now."},
	} {
		part := outsideOf(t, outsidePage(t, test.knowledge)())
		if !strings.Contains(part, test.want) || strings.Count(part, "<p") != 1 || strings.Contains(part, "<li") || strings.Contains(part, "secret") {
			t.Errorf("%s: want one line that says %q:\n%s", name, test.want, part)
		}
	}
}

func TestNothingToDoOutsideShowsNothing(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"", "<a name=\"the-trial\"></a>\n"} {
		if body := outsidePage(t, standingOf(t, "## What Waits For Me\n\n"+name+"## The Trial\n"))(); strings.Contains(body, "outside Den") {
			t.Errorf("want nothing of what waits outside:\n%s", body)
		}
	}
}

func TestAReaderSeesNothingOfWhatWaitsOutside(t *testing.T) {
	t.Parallel()
	knowledge := standingOf(t, standingText)
	api := around(checked{changing{tree: []*taskv1.Task{}}, knowledge})
	api.Knowledge = knowledge
	handler := authority.Entrance(authority.Only([]string{"ann"}))(pages.Handler(api, "denden", "", nil))
	read := func(login string) string {
		request, answer := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/for-you", http.NoBody), httptest.NewRecorder()
		request.Header.Set("Tailscale-User-Login", login)
		handler.ServeHTTP(answer, request)
		return outsideOf(t, answer.Body.String())
	}
	const refusal = "Only who may act here sees what the project documents say."
	shows(t, read("eve"), refusal)
	if knowledge.gets != 0 {
		t.Errorf("a reader has the documents read")
	}
	shows(t, read("ann"), "A suggestion")
	if part := read("eve"); !strings.Contains(part, refusal) || strings.Contains(part, "A suggestion") {
		t.Errorf("a reader sees what was kept:\n%s", part)
	}
}

func TestASlowKnowledgeKeepsNoDecisionBack(t *testing.T) {
	t.Parallel()
	api := around(changing{tree: []*taskv1.Task{waitingDecision(t, "ask")}})
	api.Knowledge = away{stored: stored{call: func() error { return nil }}, hangs: true}
	// An open page gives up on its next reading after this long.
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	answer := httptest.NewRecorder()
	pages.Handler(api, "denden", "", nil).ServeHTTP(answer, httptest.NewRequestWithContext(ctx, http.MethodGet, "/for-you", nil))
	if ctx.Err() != nil || answer.Code != http.StatusOK {
		t.Fatalf("status = %d, the reader gave up: %v", answer.Code, ctx.Err())
	}
	shows(t, answer.Body.String(), "Decide ask", "cannot read the project documents now.")
}

// The page and the document cannot drift apart unnoticed.
func TestTheRealStandingSaysWhatWaits(t *testing.T) {
	t.Parallel()
	text, err := os.ReadFile("../../docs/standing.md")
	if err != nil {
		t.Fatal(err)
	}
	body := outsidePage(t, standingOf(t, string(text)))()
	if strings.Contains(body, "docs/standing.md") {
		t.Errorf("For you cannot read docs/standing.md. It wants a section \"What Waits For Me\" that is empty or holds "+
			"only a list, each entry with a short title in bold, as in \"- **Title** and the rest\", "+
			"and going on in indented lines. The page says:\n%s", outsideOf(t, body))
	}
}
