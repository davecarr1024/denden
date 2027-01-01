//go:build integration

package pages_test

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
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

func TestWhatIsAtWorkOnTheMapOfThePlanOnAPhone(t *testing.T) {
	t.Parallel()
	workOnTheMapOfThePlan(t, 390, 844, true)
}

func TestWhatIsAtWorkOnTheMapOfThePlanOnADesktop(t *testing.T) {
	t.Parallel()
	workOnTheMapOfThePlan(t, 1440, 900, false)
}

// workOnTheMapOfThePlan reads a plan of seven rows with requests at work, opens
// a row while one comes and goes, and follows a request to the world.
func workOnTheMapOfThePlan(t *testing.T, width, height int64, touch bool) {
	t.Helper()
	order, stands := planOrderHead, planStandsHead
	for i := range 7 {
		order += fmt.Sprintf("| %d. A row of the plan %d | It delivers thing %d. | Try. |\n", i+1, i+1, i+1)
		stands += fmt.Sprintf("| %d. Row %d | %s | A step that is under way | |\n", i+1, i+1, strings.Repeat("long words, ", 300))
	}
	work := plannedWork{arrived: &atomic.Bool{}}
	work.chose(t, "next-1", "The first request of the row", quoting("roadmap.md", "It delivers thing 1."))
	work.chose(t, "next-2", "The second request of the row", quoting("roadmap.md", "A row of the plan 1"))
	work.open = append(work.open, asking(t, "job", "By hand", taskv1.State_STATE_READY))
	first := len(work.open)
	work.chose(t, "next-3", "A third request comes", quoting("roadmap.md", "It delivers thing 1."))
	work.open, work.later = work.open[:first], work.open[first:]

	// A browser names nobody, so it is named here, as the proxy does.
	shown := pagesOfWork(planDocuments(t, order, stands), work)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("Tailscale-User-Login", "ann")
		shown.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	tab := browser.Open(t, server.URL+"/plan")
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

	// Every cell holds its words, and nothing lies on another.
	tab.Wait(`(() => {
		const box = (n) => n.getBoundingClientRect();
		const cells = [...document.querySelectorAll(".plan-cells > li > details > summary")];
		const others = [...document.querySelectorAll("header, .plan-map .requests-now, .plan-map .source, .to-plan a, #den .den-control")]
			.filter((n) => n.checkVisibility());
		const apart = (a, b) => a.right <= b.left + 1 || b.right <= a.left + 1 || a.bottom <= b.top + 1 || b.bottom <= a.top + 1;
		return document.documentElement.classList.contains("planned") && cells.length === 7 &&
			cells[0].innerText.includes("2 requests now") &&
			document.querySelector(".requests-now")?.innerText === "1 request now is not matched to a row" &&
			cells.every((cell, i) => {
				const a = box(cell);
				return a.left >= 0 && a.top >= 0 && a.right <= innerWidth && a.bottom <= innerHeight &&
					cell.scrollHeight <= cell.clientHeight + 1 &&
					[...cell.children].every((n) => { const b = box(n); return b.left >= a.left && b.right <= a.right && b.top >= a.top && b.bottom <= a.bottom; }) &&
					[...cells.slice(i + 1), ...others].every((n) => apart(a, box(n)));
			}) &&
			others.every((n, i) => others.slice(i + 1).every((other) => apart(box(n), box(other))));
	})()`)

	const (
		row   = `.plan-cells li[value="1"] > details`
		panel = `document.querySelector('` + row + ` .plan-row')`
		still = `document.querySelector('` + row + `').open && ` + panel + `.scrollTop === 60`
		count = `document.querySelector('` + row + ` > summary').innerText.includes`
	)
	use(row + ` > summary`)
	tab.Wait(`document.querySelector('` + row + `').open && ` + panel + `.checkVisibility() && !` + panel + `.getAnimations().length`)
	browser.Eval[bool](tab, `(`+panel+`.scrollTop = 60, true)`)
	work.arrived.Store(true)
	tab.Wait(count + `("3 requests now") && ` + still)
	work.arrived.Store(false)
	tab.Wait(count + `("2 requests now") && ` + still)

	browser.Eval[bool](tab, `(`+panel+`.scrollTop = 0, true)`)
	use(row + ` .requests a`)
	tab.Arrives("/world")
	tab.Wait(`location.search === "?id=next-1-change" && !!document.querySelector('.point[data-task="next-1-change"]')`)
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
		const others = [...document.querySelectorAll("header, .to-plan a, #den .den-control, .plan-map .source")].filter((n) => n.checkVisibility());
		const apart = (a, b) => a.right <= b.left + 1 || b.right <= a.left + 1 || a.bottom <= b.top + 1 || b.bottom <= a.top + 1;
		// The revision of each document is small, seen, and on nothing.
		const sources = [...document.querySelectorAll(".plan-map .source")];
		const said = sources.length === 2 && sources.every((n) => {
			const a = box(n);
			return n.checkVisibility() && n.innerText.includes("at revision abc123") && a.bottom <= innerHeight &&
				parseFloat(getComputedStyle(n).fontSize) < 12 &&
				[...document.querySelectorAll(".to-plan a, #den .den-control")].every((other) => apart(a, box(other)));
		});
		return said && document.documentElement.classList.contains("planned") && cells.length >= 7 && cells.every((cell, i) => {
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
	// The entry of the history that the row had is left too.
	const left = ` && !history.state?.panel`
	tab.Wait(`!` + isOpen + left + ` && ` + fit)

	// Going back closes it, and stays on the page.
	use(first + ` > summary`)
	tab.Wait(rowShown + ` && !!history.state?.panel`)
	browser.Eval[bool](tab, `(history.back(), true)`)
	tab.Wait(`location.pathname === "/plan" && !` + isOpen + left + ` && ` + fit)

	// The close link closes it too, and so does a second use of the cell.
	use(first + ` > summary`)
	tab.Wait(rowShown)
	browser.Eval[bool](tab, `(document.querySelector('`+first+` .close a').click(), true)`)
	tab.Wait(`!` + isOpen + left)
	use(first + ` > summary`)
	tab.Wait(rowShown)
	use(first + ` > summary`)
	tab.Wait(`!` + isOpen + left + ` && ` + fit)

	use(`.to-plan a`)
	tab.Arrives("/world")
}

// worldAndPlan opens a world of one request, which has a plan farther out.
func worldAndPlan(t *testing.T) *browser.Tab {
	t.Helper()
	changes := arriving{arrived: &atomic.Int32{}, rewritten: &atomic.Bool{}}
	for i := range changes.documents {
		changes.documents[i] = planDocuments(t, planOrderText, planStandsText)
		changes.documents[i].version = int32(i + 1)
		changes.documents[i].checkedBy = fmt.Sprintf("docs-abc123-%d", i)
	}
	ready := []*taskv1.Task{{Id: "job", State: taskv1.State_STATE_READY}}
	api := around(underPlan{changing{tree: ready, unfinished: ready}, changes})
	api.Knowledge = current{of: changes}
	server := httptest.NewServer(pages.Handler(api, "denden", "", slog.New(slog.DiscardHandler)))
	t.Cleanup(server.Close)
	return browser.Open(t, server.URL+"/world")
}

const (
	// worldShown is JavaScript for whether the whole world is there to be used.
	worldShown = `!!document.querySelector(".mapped .point.placed") && !gone && ` + wholeMap
	// notingLean is JavaScript that keeps how small the world last became under a
	// movement.
	notingLean = `(() => {
		const view = document.querySelector(".viewport");
		window.leaned = "";
		new MutationObserver(() => { if (view.style.opacity) window.leaned = view.style.scale; })
			.observe(view, {attributes: true, attributeFilter: ["style"]});
	})()`
	// sprung is JavaScript for whether the world is as before a movement.
	sprung = `!document.querySelector(".viewport").style.opacity && !document.querySelector(".viewport").style.scale && ` + worldShown
	// holdingTurns is JavaScript that lets a movement of the wheel end only when
	// the test says so, however busy the machine is. The wait for the other page
	// also ends only then, by expire, and expiry says how long it would be.
	holdingTurns = `(() => {
		const set = window.setTimeout.bind(window);
		window.setTimeout = (run, delay, ...rest) => {
			if (run.name === "comeBack") [window.expire, window.expiry] = [run, delay];
			else if (run.name === "endTurn" || run.name === "endRoll") window.end = run;
			else return set(run, delay, ...rest);
			return set(() => {}, 0);
		};
	})()`
)

func TestAPinchLeadsFromTheWorldToThePlanAndBack(t *testing.T) {
	t.Parallel()
	tab := worldAndPlan(t)
	tab.Phone(390, 844)
	tab.Wait(worldShown)
	at := tab.Middle(".viewport")

	// Back to the whole map, and no farther.
	tab.Pinch(at, 80, 200)
	tab.Wait(closerMap)
	tab.Pinch(at, 300, 40)
	tab.Wait(worldShown)

	browser.Eval[any](tab, notingLean)
	tab.Pinch(at, 200, 170)
	tab.Wait(`+leaned > .9 && +leaned < 1 && ` + sprung)

	// Far enough only with the last movement of the fingers.
	tab.Pinch(at, 260, 170)
	tab.Arrives("/plan")
	tab.Wait(`!!document.querySelector(".planned .plan-cells")`)
	tab.Pinch(tab.Middle(".plan-cells"), 170, 260)
	tab.Arrives("/world")
	tab.Wait(worldShown)
}

func TestTheWheelLeadsFromTheWorldToThePlanAndBack(t *testing.T) {
	t.Parallel()
	tab := worldAndPlan(t)
	tab.Resize(1440, 900)
	tab.Wait(worldShown)
	browser.Eval[any](tab, holdingTurns)
	at := tab.Middle(".viewport")

	// Back to the whole map, and on with the same movement, which ends there.
	tab.Wheel(at, -100)
	tab.Wait(closerMap)
	browser.Eval[any](tab, `end()`)
	for range 3 {
		tab.Wheel(at, 100)
	}
	tab.Wait(worldShown)
	browser.Eval[any](tab, `end()`)

	// One notch is not enough.
	browser.Eval[any](tab, notingLean)
	tab.Wheel(at, 100)
	tab.Wait(`+leaned > .9 && +leaned < 1`)
	browser.Eval[any](tab, `end()`)
	tab.Wait(sprung)

	// With less motion nothing shrinks, and the way still works.
	tab.ReduceMotion()
	tab.Wheel(at, 100)
	tab.Wait(`+document.querySelector(".viewport").style.opacity < 1 && !document.querySelector(".viewport").style.scale`)
	for range 3 {
		tab.Wheel(at, 100)
	}
	tab.Arrives("/plan")
	tab.Wait(`!!document.querySelector(".planned .plan-cells")`)
	browser.Eval[any](tab, holdingTurns)
	cells := tab.Middle(".plan-cells")
	for range 4 {
		tab.Wheel(cells, -100)
	}
	tab.Arrives("/world")
}

func TestARowThatANewReadingDropsLeavesNoStepBack(t *testing.T) {
	t.Parallel()
	const gone = "| 4. Only in the order | | |\n"
	changes := arriving{arrived: &atomic.Int32{}, rewritten: &atomic.Bool{}}
	for i, order := range []string{planOrderText, strings.Replace(planOrderText, gone, "", 1)} {
		changes.documents[i] = planDocuments(t, order, planStandsText)
		changes.documents[i].version = int32(i + 1)
		changes.documents[i].checkedBy = fmt.Sprintf("docs-abc123-%d", i)
	}
	api := around(changes)
	api.Knowledge = current{of: changes}
	server := httptest.NewServer(pages.Handler(api, "denden", "", slog.New(slog.DiscardHandler)))
	t.Cleanup(server.Close)
	tab := browser.Open(t, server.URL+"/plan")
	tab.Resize(1440, 900)
	const row = `.plan-cells li[value="4"]`
	tab.Wait(`document.documentElement.classList.contains("planned") && !!document.querySelector('` + row + `')`)
	tab.Click(tab.Middle(row + ` summary`))
	tab.Wait(`!!history.state?.panel`)
	changes.rewritten.Store(true)
	tab.Wait(`!document.querySelector('` + row + `') && !history.state?.panel && location.pathname === "/plan"`)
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
	// The words unfold the line too, and the link to the map is its first line.
	tab.Wait(`!document.querySelector("#plan summary a")`)
	tap(`#plan > details > summary h2`)
	tab.Wait(`location.pathname === "/bootstrap" && document.querySelector("#plan > details").open && ` +
		`!!document.querySelector('#plan > details > summary + p > a[href="/plan"]')?.checkVisibility() && ` + within)
	// The closed row says what is under way.
	tab.Wait(`document.querySelector('` + row + ` > summary').innerText.includes("Under way: the first step")`)
	tap(row + ` > summary`)
	tab.Wait(`document.querySelector('` + row + `').open`)
	tap(rest + ` > summary`)
	tab.Wait(open + ` && !` + other + ` && ` + within)

	changes.rewritten.Store(true)
	tab.Wait(`document.querySelector("#plan").innerText.includes("A newer step") && ` + open + ` && !` + other + ` && ` + within)
	// A new reading leaves the words no link.
	tab.Wait(`!document.querySelector("#plan summary a")`)
	tap(`#plan > details > summary + p > a`)
	tab.Arrives("/plan")
}

// linkClear is JavaScript for whether the link to the plan lies on nothing and
// nothing lies on it: at its middle and near its corners it is on top.
const linkClear = `(() => {
	const link = document.querySelector('.to-plan a[href="/plan"]');
	const a = link.getBoundingClientRect();
	const on = [[8, 8], [a.width - 8, 8], [a.width / 2, a.height / 2], [8, a.height - 8], [a.width - 8, a.height - 8]]
		.every(([x, y]) => link.contains(document.elementFromPoint(a.left + x, a.top + y)));
	return on && a.left >= 0 && a.bottom <= innerHeight && [...document.querySelectorAll(
		"#waits a, .key, #den .den-control, .point .shape, .point strong, .point .sign, .region h2")].every((n) => {
		const b = n.getBoundingClientRect();
		return a.right <= b.left || b.right <= a.left || a.bottom <= b.top || b.bottom <= a.top;
	});
})()`

func TestTheLinkToThePlanIsClearOfWhatLiesOverTheWorld(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	s.submit(nil, "ask", tt.Review("draft"))
	s.submit(nil, "job", tt.Look("rail"))
	s.claim("ann")
	w := watch(t, s.URL+"/world")
	w.Phone(390, 844)
	settled := ` && !history.state?.panel && ` + rested

	// With a question waiting.
	w.Wait(`!!document.querySelector("#waits a") && document.querySelectorAll(".point.placed").length === 2 && ` +
		linkClear + settled)

	// With the legend open.
	w.Tap(w.Middle(`.key summary`))
	w.Wait(`document.querySelector(".key").open && ` + linkClear + ` && ` + rested)
	w.Tap(w.Middle(`.key summary`))
	w.Wait(`!document.querySelector(".key").open` + settled)

	// The inspector takes the corner of the link, which is then not there.
	w.Tap(w.Middle(`.point[data-task="job"] .shape`))
	w.Wait(`!document.querySelector("body > aside").classList.contains("closed") &&
		getComputedStyle(document.querySelector(".to-plan a")).visibility === "hidden" &&
		!document.querySelector("body > aside").getAnimations().length && ` + rested)
	w.Tap(w.Middle(`body > aside [data-panel="close"]`))
	w.Wait(`document.querySelector("body > aside").classList.contains("closed") && ` + linkClear + settled)
}
