//go:build integration

package pages_test

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

// opacityOf is JavaScript for how pale a movement has made what matches.
func opacityOf(selector string) string {
	return fmt.Sprintf(`+(document.querySelector(%q).style.opacity || 1)`, selector)
}

// threeNotches is JavaScript for whether a movement has made what matches as
// pale as three quarters of the way do, and has not led away.
func threeNotches(selector string) string {
	return fmt.Sprintf(`!gone && %[1]s > .7 && %[1]s < .75`, opacityOf(selector))
}

func TestTheWheelTakesFourNotchesToThePlanAndBack(t *testing.T) {
	t.Parallel()
	tab := worldAndPlan(t)
	tab.Resize(1440, 900)
	tab.Wait(worldShown)
	browser.Eval[any](tab, holdingTurns)
	at := tab.Middle(".viewport")

	// Three notches are not enough, and the map shows how little is left.
	for range 3 {
		tab.Wheel(at, 100)
	}
	tab.Wait(threeNotches(".viewport"))
	browser.Eval[any](tab, `end()`)
	tab.Wait(sprung)
	for range 4 {
		tab.Wheel(at, 100)
	}
	tab.Arrives("/plan")

	tab.Wait(`!!document.querySelector(".planned .plan-cells")`)
	browser.Eval[any](tab, holdingTurns)
	cells := tab.Middle(".plan-cells")
	for range 3 {
		tab.Wheel(cells, -100)
	}
	tab.Wait(threeNotches(".plan-cells"))
	tab.Wheel(cells, -100)
	tab.Arrives("/world")
}

func TestATrackpadsPinchStillLeadsByAZoomByHalf(t *testing.T) {
	t.Parallel()
	tab := worldAndPlan(t)
	tab.Resize(1440, 900)
	tab.Wait(worldShown)
	// A trackpad's pinch arrives as a wheel with Ctrl, here as much as two notches.
	pinch := func(selector string, down int) {
		browser.Eval[any](tab, fmt.Sprintf(`(() => {
			for (let i = 0; i < 2; i++) {
				document.querySelector(%q).dispatchEvent(new WheelEvent("wheel",
					{deltaY: %d, ctrlKey: true, bubbles: true, cancelable: true}));
			}
		})()`, selector, down))
	}
	pinch(".viewport", 25)
	tab.Arrives("/plan")
	tab.Wait(`!!document.querySelector(".planned .plan-cells")`)
	pinch(".plan-cells", -25)
	tab.Arrives("/world")
}

// keptSmall is JavaScript for whether a movement has led away and what matches
// is still as small or large, and as pale, as it made it, for five seconds.
func keptSmall(selector string) string {
	return fmt.Sprintf(`gone && window.expiry === 5000 && %s < .66 && !!document.querySelector(%q).style.scale`,
		opacityOf(selector), selector)
}

// stoppedWays opens the world, which has a plan farther out. The page whose path
// is stored in withheld never comes, and answered says that it was asked for.
func stoppedWays(t *testing.T) (tab *browser.Tab, withheld *atomic.Value, answered <-chan struct{}) {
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
	handler := pages.Handler(api, "denden", "", slog.New(slog.DiscardHandler))
	// The page that is withheld never comes, as when the reader stops its load:
	// the browser stays where it is, and tells the page nothing. An answer
	// without content does that. The load cannot be held and then stopped by a
	// script, since the browser runs none for a test while another page loads.
	// What the script of a page reads is not withheld.
	withheld = &atomic.Value{}
	withheld.Store("")
	asked := make(chan struct{}, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == withheld.Load() && strings.Contains(r.Header.Get("Accept"), "text/html") {
			w.WriteHeader(http.StatusNoContent)
			asked <- struct{}{}
			return
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	return browser.Open(t, server.URL+"/world"), withheld, asked
}

// askedFor waits until the page at a path was asked for, and fails the test if a
// movement did not lead there.
func askedFor(t *testing.T, answered <-chan struct{}, path string) {
	t.Helper()
	select {
	case <-answered:
	case <-time.After(30 * time.Second):
		t.Fatalf("%s was not asked for", path)
	}
}

// shownAgain is JavaScript that shows the page again as the browser does with one
// that it kept whole, and says whether what matches is as before at once.
func shownAgain(selector string) string {
	return fmt.Sprintf(`(() => {
		dispatchEvent(new PageTransitionEvent("pageshow", {persisted: true}));
		const node = document.querySelector(%q);
		return !gone && !staying && !waiting && !node.style.opacity && !node.style.scale &&
			node.getAnimations().length === 0;
	})()`, selector)
}

func TestAPageThatWasKeptWholeIsAsBeforeAtOnce(t *testing.T) {
	t.Parallel()
	tab, withheld, answered := stoppedWays(t)
	tab.Phone(390, 844)
	tab.Wait(worldShown)
	browser.Eval[any](tab, holdingTurns)
	at := tab.Middle(".viewport")

	withheld.Store("/plan")
	tab.Pinch(at, 260, 170)
	askedFor(t, answered, "/plan")
	tab.Wait(`fingers.size === 0 && !!staying && ` + keptSmall(".viewport"))
	if !browser.Eval[bool](tab, shownAgain(".viewport")) {
		t.Error("the world was not as before at once")
	}
	withheld.Store("")
	tab.Pinch(at, 260, 170)
	tab.Arrives("/plan")

	tab.Wait(`!!document.querySelector(".planned .plan-cells")`)
	browser.Eval[any](tab, holdingTurns)
	withheld.Store("/world")
	tab.Pinch(tab.Middle(".plan-cells"), 170, 260)
	askedFor(t, answered, "/world")
	tab.Wait(`!!waiting && !!staying && ` + keptSmall(".plan-cells"))
	if !browser.Eval[bool](tab, shownAgain(".plan-cells")) {
		t.Error("the plan was not as before at once")
	}
}

func TestAStoppedWayToTheOtherPageLeavesTheMapToZoom(t *testing.T) {
	t.Parallel()
	tab, withheld, answered := stoppedWays(t)
	tab.Resize(1440, 900)
	tab.Wait(worldShown)
	browser.Eval[any](tab, holdingTurns)
	at := tab.Middle(".viewport")
	// The movement led away, and its page was asked for. Then the wheel rests.
	rest := func() {
		tab.Wait(`gone`)
		askedFor(t, answered, withheld.Load().(string))
		browser.Eval[any](tab, `end()`)
	}

	// The movement is over, and the map stays as it was until the wait is over.
	leadAway := func(selector string, at browser.Point, down float64) {
		for range 4 {
			tab.Wheel(at, down)
		}
		rest()
		if !browser.Eval[bool](tab, keptSmall(selector)) {
			t.Errorf("%s did not stay while the other page had not come", selector)
		}
	}

	withheld.Store("/plan")
	leadAway(".viewport", at, 100)
	browser.Eval[any](tab, `expire()`)
	tab.Wait(sprung)
	// A new turn of the wheel does not wait for that. One that goes outwards
	// again is not painted over by the way back.
	leadAway(".viewport", at, 100)
	browser.Eval[any](tab, `addEventListener("wheel", () => {
		window.painting = document.querySelector(".viewport").getAnimations().length;
	}, {once: true})`)
	tab.Wheel(at, 100)
	tab.Wait(`window.painting === 0 && !gone && ` + opacityOf(".viewport") + ` < 1`)
	browser.Eval[any](tab, `end()`)
	tab.Wait(sprung)
	leadAway(".viewport", at, 100)
	withheld.Store("")
	tab.Wheel(at, -100)
	tab.Wait(`!gone && ` + closerMap)
	browser.Eval[any](tab, `end()`)
	tab.Wheel(at, 100)
	tab.Wait(worldShown)
	browser.Eval[any](tab, `end()`)
	for range 4 {
		tab.Wheel(at, 100)
	}
	tab.Arrives("/plan")

	tab.Wait(`!!document.querySelector(".planned .plan-cells")`)
	browser.Eval[any](tab, holdingTurns)
	cells := tab.Middle(".plan-cells")
	withheld.Store("/world")
	leadAway(".plan-cells", cells, -100)
	browser.Eval[any](tab, `expire()`)
	tab.Wait(`!gone && !document.querySelector(".plan-cells").style.opacity`)
	withheld.Store("")
	for range 4 {
		tab.Wheel(cells, -100)
	}
	tab.Arrives("/world")
}

func TestAPinchThatLedAwayLeavesTheMapSmallUntilATouch(t *testing.T) {
	t.Parallel()
	tab, withheld, answered := stoppedWays(t)
	tab.Phone(390, 844)
	tab.Wait(worldShown)
	browser.Eval[any](tab, holdingTurns)
	at := tab.Middle(".viewport")

	withheld.Store("/plan")
	tab.Pinch(at, 260, 170)
	askedFor(t, answered, "/plan")
	// The fingers are lifted, and the page has not come.
	tab.Wait(`fingers.size === 0 && ` + keptSmall(".viewport"))
	browser.Eval[any](tab, `expire()`)
	tab.Wait(sprung)
	withheld.Store("")
	tab.Pinch(at, 260, 170)
	tab.Arrives("/plan")

	tab.Wait(`!!document.querySelector(".planned .plan-cells")`)
	browser.Eval[any](tab, holdingTurns)
	withheld.Store("/world")
	tab.Pinch(tab.Middle(".plan-cells"), 170, 260)
	askedFor(t, answered, "/world")
	tab.Wait(keptSmall(".plan-cells"))
	// A reading, which would draw the map anew at its full size, waits.
	tab.Wait(`!!waiting`)
	if !browser.Eval[bool](tab, keptSmall(".plan-cells")) {
		t.Error("a reading drew the plan anew while the world had not come")
	}
	// A new touch on a row brings the map back and opens it. The reading waits
	// while the finger is down, however long, and then is taken.
	const first = `.plan-cells li[value="1"] > details`
	browser.Eval[any](tab, holdingFingers)
	tab.Tap(tab.Middle(first + ` > summary`))
	tab.Wait(`!gone && document.querySelector('` + first + `').open`)
	if !browser.Eval[bool](tab, `(paused(), !!waiting)`) {
		t.Error("a reading drew the plan anew under the finger")
	}
	browser.Eval[any](tab, liftingFingers)
	if !browser.Eval[bool](tab, `(paused(), !waiting)`) {
		t.Error("the reading was not taken after the finger was lifted")
	}
	tab.Press("\u001b")
	tab.Wait(`!document.querySelector('` + first + `').open && !history.state?.panel &&
		!document.querySelector(".plan-cells").style.opacity`)
	withheld.Store("")
	tab.Pinch(tab.Middle(".plan-cells"), 170, 260)
	tab.Arrives("/world")
}

// holdingFingers is JavaScript that keeps the page from seeing that fingers are
// lifted, until liftingFingers, and lets the pause of a zoom pass only when the
// test calls paused.
const holdingFingers = `(() => {
	window.held = [];
	for (const type of ["pointerup", "pointercancel"]) {
		addEventListener(type, event => {
			if (!event.isTrusted) return;
			held.push(event.pointerId);
			event.stopImmediatePropagation();
		}, true);
	}
	const set = window.setTimeout.bind(window);
	window.setTimeout = (run, delay, ...rest) => {
		if (run.name !== "endZoom") return set(run, delay, ...rest);
		window.paused = run;
		return 0;
	};
})()`

// liftingFingers is JavaScript that lifts the fingers that were held.
const liftingFingers = `held.forEach(pointerId =>
	document.dispatchEvent(new PointerEvent("pointerup", {pointerId, bubbles: true})))`

func TestAReadingWaitsWhileTwoFingersHoldAPull(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	s.submit(nil, "job", tt.Look("rail"))
	w := watch(t, s.URL+"/world")
	w.Phone(390, 844)
	w.Wait(worldShown)
	browser.Eval[any](w.Tab, holdingFingers)
	w.Pinch(w.Middle(".viewport"), 200, 170)
	w.Wait(`fingers.size === 2 && ` + opacityOf(".viewport") + ` < 1`)

	s.submit(nil, "new", tt.Draft("new"))
	w.Wait(`!!waiting?.[0].querySelector('.region[data-root="new"]')`)
	if !browser.Eval[bool](w.Tab, `(paused(), `+opacityOf(".viewport")+` < 1 &&
		!document.querySelector('.region[data-root="new"]'))`) {
		t.Error("after the pause, a reading drew the map anew under the fingers")
	}
	browser.Eval[any](w.Tab, liftingFingers)
	w.Wait(`!!document.querySelector('.region.placed[data-root="new"]') && ` + sprung)
}

// planOnAPhone opens a plan of so many rows on a phone, and notes in followed
// that a movement leads away instead of going there.
func planOnAPhone(t *testing.T, rows int) *browser.Tab {
	t.Helper()
	order := planOrderHead
	for i := range rows {
		order += fmt.Sprintf("| %d. Row | It waits. | Try. |\n", i+1)
	}
	changes := arriving{arrived: &atomic.Int32{}, rewritten: &atomic.Bool{}}
	for i := range changes.documents {
		changes.documents[i] = planDocuments(t, order, planStandsText)
		changes.documents[i].version = int32(i + 1)
		changes.documents[i].checkedBy = fmt.Sprintf("docs-abc123-%d", i)
	}
	api := around(changes)
	api.Knowledge = current{of: changes}
	server := httptest.NewServer(pages.Handler(api, "denden", "", slog.New(slog.DiscardHandler)))
	t.Cleanup(server.Close)
	tab := browser.Open(t, server.URL+"/plan")
	tab.Phone(390, 844)
	tab.Wait(`!!document.querySelector(".planned .plan-cells > li")`)
	browser.Eval[any](tab, `(() => {
		window.followed = false;
		window.follow = () => { followed = true; };
	})()`)
	return tab
}

func TestTwoFingersOnAnOpenRowOfThePlanDoNotLeadBack(t *testing.T) {
	t.Parallel()
	tab := planOnAPhone(t, 4)
	const first = `.plan-cells li[value="1"] > details`
	tab.Tap(tab.Middle(first + ` > summary`))
	tab.Wait(`document.querySelector('` + first + `').open &&
		document.querySelector('` + first + ` .plan-row').getAnimations().length === 0`)
	tab.Pinch(tab.Middle(first+` .plan-row`), 170, 260)
	if browser.Eval[bool](tab, `followed`) {
		t.Error("two fingers on an open row led away")
	}
	tab.Press("\u001b")
	tab.Wait(`!document.querySelector('` + first + `').open`)
	tab.Pinch(tab.Middle(".plan-cells"), 170, 260)
	tab.Wait(`followed`)
}

func TestOnlyAMovementFromTheTopOfAScrolledPlanLeadsBack(t *testing.T) {
	t.Parallel()
	tab := planOnAPhone(t, 40)
	browser.Eval[any](tab, `(() => {
		window.scrolls = 0;
		document.addEventListener("scroll", () => scrolls++, true);
	})()`)
	// The scroll is heard before the fingers come down.
	scroll := func(to, heard int) {
		browser.Eval[any](tab, fmt.Sprintf(`(document.querySelector(".plan-cells").scrollTop = %d)`, to))
		tab.Wait(fmt.Sprintf(`scrolls >= %d`, heard))
	}
	scroll(60, 1)
	if !browser.Eval[bool](tab, `document.querySelector(".plan-cells").scrollTop > 0`) {
		t.Fatal("the cells do not scroll")
	}
	tab.Pinch(tab.Middle(".plan-cells"), 170, 260)
	if browser.Eval[bool](tab, `followed`) {
		t.Error("a movement that began below the top led back")
	}
	scroll(0, 2)
	tab.Pinch(tab.Middle(".plan-cells"), 170, 260)
	tab.Wait(`followed`)
}
