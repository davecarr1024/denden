package pages_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// worldRead is the world over a plan, as who is named reads it.
func worldRead(t *testing.T, work plannedWork, login string) string {
	t.Helper()
	request, answer := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/world", http.NoBody), httptest.NewRecorder()
	request.Header.Set("Tailscale-User-Login", login)
	pagesOfWork(planDocuments(t, planOrderText, planStandsText), work).ServeHTTP(answer, request)
	if answer.Code != http.StatusOK || strings.Contains(answer.Body.String(), "secret") {
		t.Fatalf("status = %d:\n%s", answer.Code, answer.Body.String())
	}
	return answer.Body.String()
}

func TestTheWorldHasABranchForEachRowOfTheOrder(t *testing.T) {
	t.Parallel()
	work := plannedWork{}
	work.chose(t, "next-1", "For the stop", quoting("roadmap.md", "I can stop."))
	// A row that only where each piece stands has is no branch.
	work.chose(t, "next-2", "Beside the order", quoting("standing.md", "Only where it stands"))
	body := worldRead(t, work, "ann")
	inOrder(t, body,
		`<a class="goal" href="/plan">`,
		`<a href="/plan" data-number="1" data-under="yes"><span>What is in review</span></a>`,
		`<a href="/plan" data-number="2"><span>My five requests</span></a>`,
		`<a href="/plan" data-number="3"><span>My stop</span></a>`,
		`<a href="/plan" data-number="4"><span>Only in the order</span></a>`,
		`data-root="next-1-change"`,
	)
	if strings.Contains(body, `data-number="5"`) || strings.Count(body, "data-branch=") != 1 || !strings.Contains(body, `data-branch="3"`) {
		t.Errorf("want four branches, and one request at the third:\n%s", body)
	}
}

func TestTheWorldWithNothingRunningKeepsItsMapForTheBody(t *testing.T) {
	t.Parallel()
	inOrder(t, worldRead(t, plannedWork{}, "ann"),
		`<div class="idle">`, "Nothing running.", `<div class="canvas">`, `<svg class="core"`)
	reader := worldRead(t, plannedWork{}, "eve")
	shows(t, reader, "Nothing running.")
	if strings.Contains(reader, `class="canvas"`) || strings.Contains(reader, `class="branches"`) || strings.Contains(reader, "What is in review") {
		t.Errorf("want the world without a plan for a reader:\n%s", reader)
	}
}

// What cannot be read of the plan is no error of the page.
func TestTheWorldIsShownWhereAChoiceCannotBeRead(t *testing.T) {
	t.Parallel()
	work := plannedWork{fails: "choice"}
	work.chose(t, "next-1", "For the stop", quoting("roadmap.md", "I can stop."))
	body := worldRead(t, work, "ann")
	shows(t, body, `data-root="next-1-change"`, `data-number="3"`)
	if strings.Contains(body, "data-branch=") {
		t.Errorf("guesses a branch:\n%s", body)
	}
}
