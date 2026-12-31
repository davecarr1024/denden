//go:build integration

package pages_test

import (
	"context"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/anypb"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/testkit/browser"
)

// keyInItsPlace is JavaScript for whether the key of the picture stands between the
// last row and the strict count, and lies on no text. The bar at the top of the window,
// and the control in its corner, are left out, which lie over whatever is scrolled below them.
const keyInItsPlace = `(() => {
	const key = document.querySelector(".bars-key").getBoundingClientRect();
	const row = [...document.querySelectorAll("#helped .row")].at(-1).getBoundingClientRect();
	const count = document.querySelector("#helped > .answer").getBoundingClientRect();
	const texts = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
	for (let node; (node = texts.nextNode());) {
		const at = node.parentElement;
		if (!node.data.trim() || at.closest(".bars-key, header, #den, script") || !at.checkVisibility()) continue;
		const range = document.createRange();
		range.selectNodeContents(node);
		if ([...range.getClientRects()].some((r) => r.left < key.right && r.right > key.left &&
			r.top < key.bottom && r.bottom > key.top)) return false;
	}
	return key.height > 0 && key.top >= row.bottom && key.bottom <= count.top;
})()`

// growingLedger is a record of who helped to which a version can be added.
type growingLedger struct {
	knowledgev1connect.KnowledgeServiceClient
	grown         *atomic.Bool
	before, after *ledger
}

func (g growingLedger) now() *ledger {
	if g.grown.Load() {
		return g.after
	}
	return g.before
}

func (g growingLedger) ListItems(ctx context.Context, r *connect.Request[knowledgev1.ListItemsRequest]) (*connect.Response[knowledgev1.ListItemsResponse], error) {
	return g.now().ListItems(ctx, r)
}

func (g growingLedger) GetVersion(ctx context.Context, r *connect.Request[knowledgev1.GetVersionRequest]) (*connect.Response[knowledgev1.GetVersionResponse], error) {
	return g.now().GetVersion(ctx, r)
}

func TestBootstrapIsReadOnAPhoneAndADesktop(t *testing.T) {
	t.Parallel()
	first := helpVersion(t,
		alone(1, daysAgo(2), "wish-a"),
		landedChange(2, daysAgo(2), wording(byAgent, "ask-2"), writing(byAgent), landing(byAgent)),
		// A session's own change, which Denden did not land.
		landedChange(3, daysAgo(2), wording(byUnknown, ""), writing(byAgent), landing(byUnknown)),
		landedChange(4, noon, wording(byPerson, "wish-d"), writing(byPerson), landing(byPerson)),
	)
	second := helpVersion(t, landedChange(5, noon, wording(byAgent, "ask-5"), writing(byAgent), landing(byAgent)))

	for _, screen := range []string{"mouse", "finger"} {
		record := growingLedger{grown: &atomic.Bool{},
			before: &ledger{versions: []*anypb.Any{first}},
			after:  &ledger{versions: []*anypb.Any{first, second}}}
		api := around(changing{tree: []*taskv1.Task{}})
		api.Knowledge = record
		server := httptest.NewServer(pages.Handler(api, "denden", "", nil))
		t.Cleanup(server.Close)

		tab := browser.Open(t, server.URL+"/changes")
		press := tab.Click
		if screen == "finger" {
			tab.Phone(390, 844)
			press = tab.Tap
		} else {
			tab.Resize(1440, 900)
		}
		tab.Wait(`[...document.querySelectorAll("nav a")].map((a) => a.textContent).join().includes("Bootstrap,Knowledge")`)
		reach(tab, press, `main a[href="/bootstrap"]`)
		tab.Arrives("/bootstrap")

		// Each day of each row has a place wide enough to tell apart, and nothing
		// scrolls sideways.
		tab.Wait(`document.querySelectorAll(".row").length === 3 &&
			[...document.querySelectorAll(".row .slot")].every((r) => r.getBoundingClientRect().width >= 20) &&
			[...document.querySelectorAll(".row .alone")].every((r) => r.getBoundingClientRect().width >= 12) &&
			document.documentElement.scrollWidth <= innerWidth &&
			[...document.querySelectorAll("main *")].every((n) => !n.checkVisibility() || n.getBoundingClientRect().right <= innerWidth)`)
		tab.Wait(keyInItsPlace)
		// All of that is known, so no bar is hatched.
		tab.Wait(`document.querySelectorAll(".row .other").length > 0 && !document.querySelector(".row .unknown") &&
			!!document.querySelector('[data-fold="held: Not landed by Denden, as far as recorded"]')`)
		if screen == "finger" {
			// The rows and the strict count fit into one screen, below the bar.
			tab.Wait(`document.querySelector("#helped > .answer + p").getBoundingClientRect().bottom -
				document.querySelector(".row").getBoundingClientRect().top <= innerHeight - 48`)
			tab.Wait(`getComputedStyle(document.querySelector("#plans td")).display === "block"`)
		} else {
			tab.Wait(`document.querySelector(".row .days").getBoundingClientRect().width <= 720 &&
				getComputedStyle(document.querySelector("#plans td")).display === "table-cell"`)
		}

		// What is opened stays open when the record has grown.
		const (
			how    = `#counted details[data-fold="how"]`
			held   = `#counted details[data-fold="held"]`
			reason = `#counted details[data-fold^="held: "]`
		)
		for _, fold := range []string{how, held, reason} {
			reach(tab, press, fold+" > summary")
			tab.Wait(`document.querySelector('` + fold + `').open`)
		}
		record.grown.Store(true)
		tab.Wait(`document.querySelector('[data-row="Worded"] .share').textContent === "40%" &&
			document.querySelector('` + how + `').open && document.querySelector('` + held + `').open &&
			document.querySelector('` + reason + `').open &&
			!document.querySelector('#counted details[data-fold="reach"]').open`)

		// The key keeps its place when the page is scrolled by hand, from its top.
		browser.Eval[bool](tab, `(scrollTo(0, 0), true)`)
		tab.Wait(`scrollY === 0`)
		if screen == "finger" {
			tab.Swipe(browser.Point{X: 195, Y: 600}, browser.Point{X: 195, Y: 300})
		} else {
			tab.Wheel(browser.Point{X: 720, Y: 450}, 300)
		}
		tab.Wait(`scrollY > 0`)
		tab.Wait(keyInItsPlace)
	}
}
