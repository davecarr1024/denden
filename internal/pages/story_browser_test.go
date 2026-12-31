//go:build integration

package pages_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/anypb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

func TestTheAttemptsAndRawValuesOfARequestAreReadable(t *testing.T) {
	t.Parallel()
	const worker = "48248b61f2d7"
	s := newSite(t, time.Hour)
	finish := func(request *taskv1.FinishRequest) {
		t.Helper()
		_, err := s.tasks.Finish(t.Context(), connect.NewRequest(request))
		s.must(err)
	}
	long, err := anypb.New(tt.Note(strings.Repeat("twelve trains ", 100)))
	s.must(err)
	succeed := func(lease *taskv1.Lease) {
		t.Helper()
		finish(&taskv1.FinishRequest{Lease: lease, Result: &taskv1.FinishRequest_Value{Value: long}})
	}
	s.submit(nil, "job", tt.Look("rail"))
	finish(&taskv1.FinishRequest{
		Lease: s.claim(worker), Result: &taskv1.FinishRequest_RetryBecause{RetryBecause: strings.Repeat("the pen broke again ", 30)},
	})
	var again *taskv1.Lease
	eventually.Within(t, limit, "the pause before another try to end", func() error {
		if again = s.claim(worker); again == nil {
			return errors.New("there is no task yet")
		}
		return nil
	})
	succeed(again)
	s.submit(nil, "other", tt.Look("road"))
	succeed(s.claim(worker))

	const (
		folds = `[...document.querySelectorAll("#value details, #input details")]`
		cells = `[...document.querySelectorAll("#attempts td")]`
		shows = `((n) => getComputedStyle(n).display)`
	)
	tab := browser.Open(t, s.URL+"/task?id=job")
	tab.Phone(360, 640)
	const within = `document.documentElement.scrollWidth <= 360 &&
		[...document.querySelectorAll("main *")].every((n) => n.getBoundingClientRect().right <= 360)`
	tab.Wait(`document.querySelectorAll("#attempts tbody tr").length === 2 && ` + folds + `.length === 2 && ` + folds + `.every((d) => !d.open)`)
	tab.Wait(within)
	// No heading is squeezed: those of the table give way to a name before each fact.
	tab.Wait(shows + `(document.querySelector("#attempts thead")) === "none" &&
		[...document.querySelectorAll("main h2")].every((h) => h.getBoundingClientRect().height < 40)`)
	tab.Wait(cells + `.filter((c) => c.dataset.label).every((c) => getComputedStyle(c, "::before").content.includes(c.dataset.label))`)
	tab.Wait(cells + `.some((c) => !c.dataset.label) && ` + cells + `.every((c) => (` + shows + `(c) === "none") === !c.dataset.label)`)
	// The number and how it ended are on top, and the other facts below.
	tab.Wait(`[...document.querySelectorAll("#attempts tbody tr")].every((row) => {
		const top = (n) => n.getBoundingClientRect().top;
		const first = row.cells[0], lead = row.querySelector(".lead");
		return Math.abs(top(first) - top(lead)) < 2 &&
			[...row.querySelectorAll("td[data-label]")].every((c) => c === first || c === lead || top(c) > top(first));
	})`)
	// Only the word for how an attempt ended is bold, not its explanation.
	tab.Wait(`[...document.querySelectorAll("#attempts .lead")].every((c) =>
		getComputedStyle(c).fontWeight === "400" && getComputedStyle(c.querySelector(".ended")).fontWeight === "700")`)
	tab.Wait(`((went) => went.includes("2 tries") && !went.includes("` + worker + `"))(document.querySelector("#went").innerText)`)

	for _, summary := range []string{"#value summary", "#input summary"} {
		browser.Eval[bool](tab, `(document.querySelector("`+summary+`").scrollIntoView({block: "center"}), true)`)
		tab.Tap(tab.Middle(summary))
	}
	tab.Wait(folds + `.every((d) => d.open)`)
	tab.Wait(within)
	// A task that has ended changes no more. The next reading is of another one,
	// so that the page is drawn anew.
	browser.Eval[bool](tab, `(history.replaceState(null, "", "/task?id=other"), true)`)
	tab.Wait(`document.querySelector("main h1").innerText === "other" && ` + folds + `.length === 2 && ` + folds + `.every((d) => d.open)`)

	wide := browser.Open(t, s.URL+"/task?id=job")
	wide.Resize(1280, 800)
	wide.Wait(shows + `(document.querySelector("#attempts thead")) === "table-header-group" &&
		[...document.querySelectorAll("#attempts tr")].every((r) => ` + shows + `(r) === "table-row") &&
		` + cells + `.every((c) => ` + shows + `(c) === "table-cell" && getComputedStyle(c, "::before").content === "none")`)
}

func TestAPhoneTellsHowARequestWent(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	s.submit(nil, "job", tt.Study("rail"))
	plan, err := s.tasks.Claim(t.Context(), connect.NewRequest(&taskv1.ClaimRequest{Worker: "ann", Offers: []*taskv1.Offer{{
		Contract: "denden.testing.v1.WritingService.Study", ContractVersion: 1, Implementation: "ink", ImplementationVersion: "v3",
	}}}))
	s.must(err)
	s.submit(plan.Msg.Lease, "facts", tt.Look("rail"))
	s.submit(plan.Msg.Lease, "ask", tt.Review("draft"))
	_, err = s.tasks.Finish(t.Context(), connect.NewRequest(&taskv1.FinishRequest{
		Lease: s.claim("bob"), Result: &taskv1.FinishRequest_RetryBecause{RetryBecause: "the pen broke"},
	}))
	s.must(err)
	var repair *taskv1.Lease
	eventually.Within(t, limit, "the pause before another try to end", func() error {
		if repair = s.claim("cy"); repair == nil {
			return errors.New("cy got no task")
		}
		return nil
	})
	value, err := anypb.New(tt.Note("twelve trains"))
	s.must(err)
	_, err = s.tasks.Finish(t.Context(), connect.NewRequest(&taskv1.FinishRequest{Lease: repair, Result: &taskv1.FinishRequest_Value{Value: value}}))
	s.must(err)

	tab := browser.Open(t, s.URL+"/task?id=job")
	tab.Phone(360, 640)
	const (
		went   = `document.querySelector("#went").innerText`
		folded = `document.querySelector("#timeline details")`
		// Nothing runs past the edge of the screen.
		within = `document.documentElement.scrollWidth <= 360 &&
			[...document.querySelectorAll("#went, #went *, #timeline, #timeline *")].every((n) => n.getBoundingClientRect().right <= 360)`
	)
	tab.Wait(`document.querySelectorAll("#went li").length === 3 && ` + went + `.includes("2 tries") && !` + folded + `.open`)
	tab.Wait(within)

	browser.Eval[bool](tab, `(document.querySelector("#timeline summary").scrollIntoView({block: "center"}), true)`)
	tab.Tap(tab.Middle("#timeline summary"))
	tab.Wait(folded + `.open`)

	// The history stays open when the page is drawn anew.
	value, err = anypb.New(tt.Yes)
	s.must(err)
	_, err = s.tasks.Answer(t.Context(), connect.NewRequest(&taskv1.AnswerRequest{Id: "job/ask", By: "dave", ContractVersion: 1, Value: value}))
	s.must(err)
	tab.Wait(went + `.includes("by dave")`)
	tab.Wait(folded + `.open`)
	tab.Wait(within)
}
