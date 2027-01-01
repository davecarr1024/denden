//go:build integration

package pages_test

import (
	"context"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/testkit/browser"
)

func TestARowOfThePlanStaysOpenOnAPhone(t *testing.T) {
	t.Parallel()
	rowOfThePlanStaysOpen(t, 390, 844, true)
}

func TestARowOfThePlanStaysOpenOnADesktop(t *testing.T) {
	t.Parallel()
	rowOfThePlanStaysOpen(t, 1280, 800, false)
}

func TestTheMapOfThePlanOnAPhone(t *testing.T) {
	t.Parallel()
	mapOfThePlan(t, 390, 844, true)
}

func TestTheMapOfThePlanOnADesktop(t *testing.T) {
	t.Parallel()
	mapOfThePlan(t, 1440, 900, false)
}

// underPlan has one open request for the world, and the reconciliations of the
// documents of the plan.
type underPlan struct {
	changing
	documents arriving
}

func (u underPlan) Get(ctx context.Context, r *connect.Request[taskv1.GetRequest]) (*connect.Response[taskv1.GetResponse], error) {
	return u.documents.Get(ctx, r)
}

// mapOfThePlan goes from the world to the map of the plan of the real documents
// and back, and opens and closes a cell by touch or with the mouse.
func mapOfThePlan(t *testing.T, width, height int64, touch bool) {
	t.Helper()
	read := func(path string) string {
		text, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(string(text), "\r\n", "\n")
	}
	order, stands := read("../../docs/roadmap.md"), read("../../docs/standing.md")
	const head = "| | On `main` | Under way | Next |\n| --- | --- | --- | --- |\n"
	newer := strings.Replace(stands, head, head+"| 1. Added | | A newer step | |\n", 1)
	if newer == stands {
		t.Fatal("docs/standing.md has another head of its table")
	}
	changes := arriving{arrived: &atomic.Int32{}, rewritten: &atomic.Bool{}}
	for i, standing := range []string{stands, newer} {
		changes.documents[i] = planDocuments(t, order, standing)
		changes.documents[i].version = int32(i + 1)
		changes.documents[i].checkedBy = fmt.Sprintf("docs-abc123-%d", i)
	}
	ready := []*taskv1.Task{{Id: "job", State: taskv1.State_STATE_READY}}
	api := around(underPlan{changing{tree: ready, unfinished: ready}, changes})
	api.Knowledge = current{of: changes}
	server := httptest.NewServer(pages.Handler(api, "denden", "", slog.New(slog.DiscardHandler)))
	t.Cleanup(server.Close)
	tab := browser.Open(t, server.URL+"/world")
	if touch {
		tab.Phone(width, height)
	} else {
		tab.Resize(width, height)
	}
	use := func(selector string) {
		if touch {
			tab.Tap(tab.Middle(selector))
		} else {
			tab.Click(tab.Middle(selector))
		}
	}

	// The link stands over the map, and covers nothing there.
	tab.Wait(`(() => {
		const box = (n) => n.getBoundingClientRect();
		const link = document.querySelector('.to-plan a[href="/plan"]');
		if (!link || !document.querySelector(".mapped .point.placed")) return false;
		const a = box(link);
		return a.left >= 0 && a.bottom <= innerHeight &&
			[...document.querySelectorAll(".key summary, #den .den-control, .region .shape, .region h2")].every((n) => {
				const b = box(n);
				return a.right <= b.left || b.right <= a.left || a.bottom <= b.top || b.bottom <= a.top;
			});
	})()`)
	use(`.to-plan a`)
	tab.Arrives("/plan")

	// Every cell is all in the window, its words are all in it, and it lies on
	// nothing: not on another cell, the link or the control in the corner.
	const fit = `(() => {
		const box = (n) => n.getBoundingClientRect();
		const cells = [...document.querySelectorAll(".plan-cells > li > details > summary")];
		const others = [...document.querySelectorAll("header, .to-plan a, #den .den-control")].filter((n) => n.checkVisibility());
		const apart = (a, b) => a.right <= b.left + 1 || b.right <= a.left + 1 || a.bottom <= b.top + 1 || b.bottom <= a.top + 1;
		return document.documentElement.classList.contains("planned") && cells.length >= 7 && cells.every((cell, i) => {
			const a = box(cell);
			return a.left >= 0 && a.top >= 0 && a.right <= innerWidth && a.bottom <= innerHeight &&
				cell.scrollHeight <= cell.clientHeight + 1 &&
				[...cell.children].every((n) => { const b = box(n); return b.left >= a.left && b.right <= a.right && b.top >= a.top && b.bottom <= a.bottom; }) &&
				[...cells.slice(i + 1), ...others].every((n) => apart(a, box(n)));
		});
	})()`
	tab.Wait(fit)

	const (
		first    = `.plan-cells li[value="1"] > details`
		isOpen   = `document.querySelector('` + first + `').open`
		rowShown = isOpen + ` && document.querySelector('` + first + ` .plan-row').checkVisibility()`
	)
	use(first + ` > summary`)
	tab.Wait(rowShown + ` && document.querySelector('` + first + ` .plan-row').innerText.includes("To deliver")`)
	// A fold within the row is not drawn as a cell.
	tab.Wait(`[...document.querySelectorAll('` + first + ` .plan-row summary')].every((n) => getComputedStyle(n).borderTopLeftRadius === "0px")`)
	changes.rewritten.Store(true)
	tab.Wait(`document.querySelector('` + first + ` > summary').innerText.includes("Under way: a newer step") && ` + rowShown)
	tab.Press("\u001b")
	tab.Wait(`!` + isOpen + ` && ` + fit)

	// The close link closes it too, and so does a second use of the cell.
	use(first + ` > summary`)
	tab.Wait(rowShown)
	browser.Eval[bool](tab, `(document.querySelector('`+first+` .close a').click(), true)`)
	tab.Wait(`!` + isOpen)
	use(first + ` > summary`)
	tab.Wait(rowShown)
	use(first + ` > summary`)
	tab.Wait(`!` + isOpen + ` && ` + fit)

	use(`.to-plan a`)
	tab.Arrives("/world")
}

// rowOfThePlanStaysOpen opens a row by touch or with the mouse, and waits for a
// new reading.
func rowOfThePlanStaysOpen(t *testing.T, width, height int64, touch bool) {
	t.Helper()
	unbroken := strings.Repeat("unbroken", 12)
	order := planOrderHead + "| 1. A row with " + unbroken + " | " + planSentences + " " + unbroken + " | Try. |\n" +
		"| 2. Another row | It waits. | Try. |\n"
	changes := arriving{arrived: &atomic.Int32{}, rewritten: &atomic.Bool{}}
	changes.tasks = []*taskv1.Task{developed(t, "job", "job", &changev1.Developed{End: pulled(1, "")})}
	for i, under := range []string{"The first step " + unbroken, "A newer step"} {
		changes.documents[i] = planDocuments(t, order, planStandsHead+"| 1. A row | The start. | "+under+" | |\n")
		changes.documents[i].version = int32(i + 1)
		changes.documents[i].checkedBy = fmt.Sprintf("docs-abc123-%d", i)
	}
	api := around(changes)
	api.Knowledge = current{of: changes}
	server := httptest.NewServer(pages.Handler(api, "denden", "", slog.New(slog.DiscardHandler)))
	t.Cleanup(server.Close)
	tab := browser.Open(t, server.URL+"/bootstrap")
	if touch {
		tab.Phone(width, height)
	} else {
		tab.Resize(width, height)
	}

	const (
		row   = `#plan li[value="1"] > details`
		rest  = row + ` > details`
		open  = `document.querySelector('` + row + `').open && document.querySelector('` + rest + `').open`
		other = `document.querySelector('#plan li[value="2"] > details').open`
	)
	within := fmt.Sprintf(`document.documentElement.scrollWidth <= %[1]d &&
		[...document.querySelectorAll("#plan *")].every((n) => !n.checkVisibility() || n.getBoundingClientRect().right <= %[1]d)`, width)
	tap := func(selector string) {
		browser.Eval[bool](tab, `(document.querySelector('`+selector+`').scrollIntoView({block: "center"}), true)`)
		if touch {
			tab.Tap(tab.Middle(selector))
		} else {
			tab.Click(tab.Middle(selector))
		}
	}
	tab.Wait(`!document.querySelector("#plan details").open`)
	tap(`#plan > details > summary`)
	tab.Wait(`document.querySelector("#plan > details").open && ` + within)
	// The closed row says what is under way.
	tab.Wait(`document.querySelector('` + row + ` > summary').innerText.includes("Under way: the first step")`)
	tap(row + ` > summary`)
	tab.Wait(`document.querySelector('` + row + `').open`)
	tap(rest + ` > summary`)
	tab.Wait(open + ` && !` + other + ` && ` + within)

	changes.rewritten.Store(true)
	tab.Wait(`document.querySelector("#plan").innerText.includes("A newer step") && ` + open + ` && !` + other + ` && ` + within)
}
