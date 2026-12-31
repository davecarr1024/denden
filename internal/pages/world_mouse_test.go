//go:build integration

package pages_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/davecarr1024/denden/internal/testkit/browser"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

// The mouse is events that are sent in the page. It needs what touching loads.
// A drag ends in a click, as in a browser, on what it is told or else on what
// is under its end. A turn of the wheel returns whether the page may scroll.
const mousing = `(() => {
	const under = ([x, y]) => document.elementFromPoint(x, y) ?? document.querySelector(".viewport");
	window.mouse = (type, at, buttons) => under(at).dispatchEvent(new PointerEvent("pointer" + type, {
		bubbles: true, cancelable: true, pointerId: 1, pointerType: "mouse", isPrimary: true,
		button: type === "move" ? -1 : 0, buttons, clientX: at[0], clientY: at[1]}));
	window.drag = (from, to, on) => {
		mouse("down", from, 1);
		mouse("move", to, 1);
		mouse("up", to, 0);
		(on ?? under(to)).dispatchEvent(new MouseEvent("click",
			{bubbles: true, cancelable: true, detail: 1, clientX: to[0], clientY: to[1]}));
	};
	window.press = (at) => drag(at, at);
	window.turn = (at, deltaY) => under(at).dispatchEvent(new WheelEvent("wheel",
		{bubbles: true, cancelable: true, deltaY, clientX: at[0], clientY: at[1]}));
	// Drags the map as far as it goes, and says whether that side of a request
	// is then within the window.
	window.reaches = (root, across, down) => {
		const [x, y] = middle(".viewport");
		drag([x, y], [x + 5000 * across, y + 5000 * down]);
		const request = box('.outlines path[data-of="' + root + '"]'), frame = box(".viewport");
		if (across) return across > 0 ? request.left >= frame.left - 1 : request.right <= frame.right + 1;
		return down > 0 ? request.top >= frame.top - 1 : request.bottom <= frame.bottom + 1;
	};
})()`

const (
	everything = `document.querySelector("[data-everything]").getClientRects().length`
	mapPlace   = `document.querySelector(".canvas").style.transform`
	partShape  = `'[data-task="plan/part"] .shape'`
	zoomIn     = `turn(middle(".viewport"), -100);`
)

// desk opens the world on a wide screen, where the inspector stands open, with
// two requests: a plan with a part, and another that runs by itself.
func desk(t *testing.T) (s *site, w watched) {
	t.Helper()
	s = newSite(t, time.Hour)
	twoRequests(s)
	w = watch(t, s.URL+"/world")
	w.Resize(1200, 800)
	browser.Eval[any](w.Tab, touching)
	browser.Eval[any](w.Tab, mousing)
	// The map takes the new width after the window has it, and then shows all of itself again.
	w.Wait(`document.querySelectorAll(".point.placed").length === 3 && document.querySelector(".canvas").clientWidth > 1000 && ` + rested)
	return s, w
}

func (w watched) holds(script string) bool {
	w.t.Helper()
	return browser.Eval[bool](w.Tab, `(() => { reach(); return `+script+`; })()`)
}

func TestTheWorldFollowsAMouse(t *testing.T) {
	t.Parallel()
	_, w := desk(t)
	// At the whole map, a turn to zoom out does not reach the page.
	if w.holds(`turn(middle(".viewport"), 100)`) {
		t.Error("the page may scroll under the whole map")
	}
	w.Wait(wholeMap + ` && !` + everything)

	// What is under the pointer stays there.
	before := browser.Eval[[]float64](w.Tab, `(() => { reach(); return middle(`+partShape+`); })()`)
	if w.holds(`turn(middle(` + partShape + `), -100)`) {
		t.Error("the page scrolls while the map zooms")
	}
	w.Wait(closerMap + ` && ` + everything + ` && getComputedStyle(document.querySelector(".viewport")).cursor === "grab"`)
	w.Wait(fmt.Sprintf(`Math.hypot(middle(%s)[0] - %f, middle(%s)[1] - %f) < 2`, partShape, before[0], partShape, before[1]))

	w.do(`press(middle("[data-everything]"));`)
	w.Wait(wholeMap + ` && !` + everything)

	// A drag moves the map, and one that ends on a shape opens nothing.
	w.do(zoomIn)
	placed := browser.Eval[string](w.Tab, mapPlace)
	w.do(`const [x, y] = empty(); drag([x, y], [x + 30, y + 30], document.querySelector(` + partShape + `));`)
	w.do(`const [x, y] = empty(); drag([x, y], [x - 60, y - 60], document.querySelector(` + partShape + `));`)
	w.Wait(fmt.Sprintf(`%s !== %q && document.querySelector('[data-task="plan/part"] a').getAttribute("aria-pressed") === "false"`, mapPlace, placed))

	w.do(`turn(middle(".viewport"), 100);`)
	w.Wait(wholeMap)

	// A click on a request goes to it, and one on empty space goes back.
	w.do(`press(` + blank + `);`)
	w.Wait(closerMap)
	w.do(`press(empty());`)
	w.Wait(wholeMap)
}

// dragged drags with a mouse of the browser from one place of the map to another, and
// returns what that selected.
func (w watched) dragged(from, to string) string {
	w.t.Helper()
	at := browser.Eval[[]float64](w.Tab, `(() => { reach(); return [...`+from+`, ...`+to+`]; })()`)
	w.Drag(at[0], at[1], at[2], at[3])
	return browser.Eval[string](w.Tab, `getSelection().toString()`)
}

func TestADragOfTheMouseSelectsNothingOnTheMap(t *testing.T) {
	t.Parallel()
	_, w := desk(t)
	const (
		corner = `[box(".viewport").left + 5, box(".viewport").top + 5]`
		title  = `middle(".region h2 a")`
		end    = `[box(".viewport").left + 600, box(".viewport").bottom - 20]`
	)
	for _, from := range []string{corner, title, `middle(` + partShape + `)`} {
		if got := w.dragged(from, end); got != "" {
			t.Errorf("at the whole map, a drag from %s selects %q", from, got)
		}
	}
	w.Wait(wholeMap)

	for _, from := range []string{blank, title, `middle(` + partShape + `)`} {
		// What is zoomed in on stays in the window.
		w.do(`turn(` + from + `, -100); turn(` + from + `, -100);`)
		w.Wait(closerMap)
		placed := browser.Eval[string](w.Tab, mapPlace)
		if got := w.dragged(from, `(([x, y]) => [x - 40, y - 30])(`+from+`)`); got != "" {
			t.Errorf("closer, a drag from %s selects %q", from, got)
		}
		w.Wait(fmt.Sprintf(`%s !== %q`, mapPlace, placed))
		w.do(`document.dispatchEvent(new KeyboardEvent("keydown", {key: "Escape", bubbles: true}));`)
		w.Wait(wholeMap)
	}

	// What the inspector says can still be copied.
	w.do(`press(middle(` + partShape + `));`)
	w.inspects("plan/part")
	w.Wait(`document.querySelector("body > aside").getAnimations().length === 0`)
	if got := w.dragged(`[box("#inspect").left + 3, box("#inspect").top + 3]`,
		`[box("#inspect").right - 5, Math.min(box("#inspect").bottom, innerHeight) - 5]`); got == "" {
		t.Error("text of the inspector cannot be selected")
	}
}

func TestAZoomedWorldWaitsTwoMinutes(t *testing.T) {
	t.Parallel()
	_, w := desk(t)
	// The inspector that stands open by itself does not hold the map.
	w.do(zoomIn)
	w.staysCloser(119000)
	browser.Eval[any](w.Tab, `pass(2000)`)
	w.Wait(wholeMap)

	// A move of the pointer starts the wait anew.
	w.do(zoomIn)
	w.staysCloser(110000)
	w.do(`mouse("move", middle(".viewport"), 0);`)
	w.staysCloser(110000)
	browser.Eval[any](w.Tab, `pass(11000)`)
	w.Wait(wholeMap)

	// What the reader selects holds it, until the inspector is closed.
	w.do(`press(middle(` + partShape + `));`)
	w.inspects("plan/part")
	w.do(zoomIn)
	w.staysCloser(121000)
	w.click(`[data-panel="close"]`)
	w.do(zoomIn + zoomIn)
	browser.Eval[any](w.Tab, `pass(121000)`)
	w.Wait(wholeMap)
}

func TestAZoomedWorldUsesItsFreeRoomAndStays(t *testing.T) {
	t.Parallel()
	s, w := desk(t)
	w.do(zoomIn)
	w.Wait(closerMap)
	const tall = `document.querySelector(".canvas").offsetHeight`
	before := browser.Eval[int](w.Tab, tall)
	s.submit(nil, "new", tt.Draft("new"))
	w.Wait(`document.querySelectorAll(".point.placed").length === 4 && ` + closerMap)
	if got := browser.Eval[int](w.Tab, tall); got != before {
		t.Errorf("the map grew from %d to %d although it had room", before, got)
	}
}

func TestTheEndOfARequestDoesNotMoveAFreeZoom(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	s.submit(nil, "plan", tt.Draft("plan"))
	plan := s.take("ann")
	w := watch(t, s.URL+"/world")
	browser.Eval[any](w.Tab, touching)
	browser.Eval[any](w.Tab, mousing)
	w.Wait(rested)
	w.do(zoomIn)
	w.Wait(closerMap)
	s.returns(plan, "done")
	w.Wait(shape("plan", "succeeded", "succeeded") + ` && ` + closerMap)
}

func TestTheWheelShowsTheNamesOfACrowdedWorld(t *testing.T) {
	t.Parallel()
	_, w, _ := onePlanThatFills(t)
	browser.Eval[any](w.Tab, mousing)
	// The map starts smaller than it is, and names tasks from its own size on.
	w.do(zoomIn + zoomIn + zoomIn + zoomIn)
	w.Wait(closerMap + ` && document.querySelector('.region[data-root="plan"]').classList.contains("near")`)
}

func TestWhatARequestGrowsIsReachedByDragging(t *testing.T) {
	t.Parallel()
	s, w, plan := onePlanThatFills(t)
	browser.Eval[any](w.Tab, mousing)
	// It is too large for the window, and is gone to at the size at which it has names.
	w.do(`const name = '.region[data-root="plan"] h2 a';
		document.querySelector(name).scrollIntoView({block: "center"});
		press(middle(name));`)
	w.Wait(everything + ` && ` + scale + ` === 1 && ` + rested)

	// A request draws at most 40 tasks, so it can grow by four.
	for i := range 4 {
		s.submit(plan, fmt.Sprintf("more-%d", i), tt.Draft(fmt.Sprint("more", i)))
		s.take("bob")
	}
	w.Wait(`document.querySelectorAll(".point.placed").length === 40 && ` + rested)
	for _, side := range [][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}} {
		if !w.holds(fmt.Sprintf(`reaches("plan", %d, %d)`, side[0], side[1])) {
			t.Errorf("a side of the request cannot be reached by dragging %v", side)
		}
	}
}
