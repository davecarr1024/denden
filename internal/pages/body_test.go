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

func TestTheWorldSaysThatWhatIsUnderWayIsNotKnown(t *testing.T) {
	t.Parallel()
	for _, stands := range []string{"## Other\n", "## Where Each Piece Stands\n\nNothing.\n"} {
		body := readWorld(t, pagesOfWork(planDocuments(t, planOrderText, stands), plannedWork{}), "ann")
		shows(t, body, `data-number="1" data-unknown="yes"><span>What is in review: what is under way is not known</span>`)
	}
	if body := worldRead(t, plannedWork{}, "ann"); strings.Contains(body, "data-unknown") || strings.Contains(body, "is not known</span></a>") {
		t.Errorf("says that what is known is not:\n%s", body)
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
	shows(t, body, `data-root="next-1-change"`, `data-root="next-2-change"`, `data-branch="3"`)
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
