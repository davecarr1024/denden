package pages_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/pages"
)

// worldRead is the world over a plan, as who is named reads it.
func worldRead(t *testing.T, work plannedWork, login string) string {
	t.Helper()
	return readWorld(t, pagesOfWork(planDocuments(t, planOrderText, planStandsText), work), login)
}

func readWorld(t *testing.T, served http.Handler, login string) string {
	t.Helper()
	request, answer := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/world", http.NoBody), httptest.NewRecorder()
	request.Header.Set("Tailscale-User-Login", login)
	served.ServeHTTP(answer, request)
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
		`<a class="goal" href="/project#plan-rows">`,
		`<a href="/project#row-1" data-number="1" data-under="yes"><span>What is in review</span></a>`,
		`<a href="/project#row-2" data-number="2"><span>My five requests</span></a>`,
		`<a href="/project#row-3" data-number="3"><span>My stop</span></a>`,
		`<h3>3. My stop</h3>`, `data-go="next-1-change"`,
		`<a class="details" href="/project#row-3">This row on Project →</a>`,
		`<a href="/project#row-4" data-number="4" data-unknown="yes"><span>Only in the order</span><span>: what is under way is not known</span></a>`,
		`<p>Not listed in where each piece stands.</p>`,
		`data-root="next-1-change"`, `data-root="next-2-change"`,
	)
	if strings.Contains(body, `data-number="5"`) || strings.Count(body, "data-branch=") != 1 || !strings.Contains(body, `data-branch="3"`) {
		t.Errorf("want four branches, and one request at the third:\n%s", body)
	}
	// The second was chosen for a row that only the second table has, and is not
	// said to have no place.
	if strings.Contains(body, "data-unplaced") {
		t.Errorf("says that a recorded place is none:\n%s", body)
	}
	shows(t, body, "2 requests now, 0 of them with no recorded place in the plan.</p>", "No request is at work on this row.")
}

func TestTheCenterOfTheBodyTellsTheGoalAndWhatHasNoPlace(t *testing.T) {
	t.Parallel()
	work := plannedWork{open: []*taskv1.Task{asking(t, "job", "By hand", taskv1.State_STATE_READY)}}
	order := "## The Goal\n\nDenden develops **itself**.\n\n" + planOrderText
	body := readWorld(t, pagesOfWork(planDocuments(t, order, planStandsText), work), "ann")
	shows(t, body, `<h3>The goal</h3>`, `<p>Denden develops itself.</p>`, `data-unplaced="yes"`,
		"1 request now, 1 of them with no recorded place in the plan.</p>", `href="/project#plan-rows">The whole plan`)
	shows(t, worldRead(t, plannedWork{}, "ann"), "docs/roadmap.md states no goal.", "No request is at work on this row.")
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

func TestTheWorldSaysThatWhatIsUnderWayIsNotKnown(t *testing.T) {
	t.Parallel()
	for _, stands := range []string{"## Other\n", "## Where Each Piece Stands\n\nNothing.\n"} {
		body := readWorld(t, pagesOfWork(planDocuments(t, planOrderText, stands), plannedWork{}), "ann")
		shows(t, body, `data-number="1" data-unknown="yes"><span>What is in review</span><span>: what is under way is not known</span>`)
	}
	// Only the row that the table lacks is not known.
	if body := worldRead(t, plannedWork{}, "ann"); strings.Count(body, "data-unknown") != 1 ||
		strings.Count(body, "is not known</span></a>") != 1 {
		t.Errorf("says of more than the row that the table lacks that it is not known:\n%s", body)
	}
}

// oneUnread is work of which the choice of one request cannot be read.
type oneUnread struct{ plannedWork }

func (w oneUnread) Get(ctx context.Context, r *connect.Request[taskv1.GetRequest]) (*connect.Response[taskv1.GetResponse], error) {
	if r.Msg.Id == "next-1" {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("secret detail"))
	}
	return w.plannedWork.Get(ctx, r)
}

func TestAChoiceThatCannotBeReadCostsOnlyItsRequestTheStem(t *testing.T) {
	t.Parallel()
	knowledge := planDocuments(t, planOrderText, planStandsText)
	work := plannedWork{checked: checked{changing{}, knowledge}}
	work.chose(t, "next-1", "Unread", quoting("roadmap.md", "I can stop."))
	work.chose(t, "next-2", "Read", quoting("roadmap.md", "I can stop."))
	api := around(oneUnread{work})
	api.Knowledge = knowledge
	served := authority.Entrance(authority.Only([]string{"ann"}))(pages.Handler(api, "denden", "", slog.New(slog.DiscardHandler)))
	body := readWorld(t, served, "ann")
	shows(t, body, `data-root="next-1-change"`, `data-root="next-2-change"`, `data-branch="3"`,
		"For 1 of them the place is not known.", "No request is known to be at work on this row.",
		// So does a row that has a list.
		"<p>The row of 1 other request is not known.</p>")
	if strings.Count(body, "data-branch=") != 1 {
		t.Errorf("want a stem for the one that was read, and no other:\n%s", body)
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
