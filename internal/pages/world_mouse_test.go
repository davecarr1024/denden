//go:build integration

package pages_test

import (
	"fmt"
	"testing"
	"time"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

// The mouse is events that are sent in the page. wheel says whether the page may
// still scroll, and drag moves the mouse with its main button down.
const mousing = `(() => {
	window.wheel = (at, deltaY) => (document.elementFromPoint(...at) ?? document.querySelector(".viewport")).dispatchEvent(
		new WheelEvent("wheel", {bubbles: true, cancelable: true, deltaY, clientX: at[0], clientY: at[1]}));
	window.drag = ([x, y], across, down) => {
		finger("down", 1, [x, y]);
		finger("move", 1, [x + across, y + down]);
		finger("up", 1, [x + across, y + down]);
	};
})()`

const (
	cursor     = `getComputedStyle(document.querySelector(".viewport")).cursor`
	everything = `getComputedStyle(document.querySelector(".everything")).display`
	transform  = `document.querySelector(".canvas").style.transform`
)

// desk opens the world on a wide screen, with the requests of phone, and returns
// once the map has room for the inspector beside it.
func desk(t *testing.T) (*site, watched) {
	t.Helper()
	s, w, _, _ := phone(t)
	w.Resize(1280, 800)
	browser.Eval[any](w.Tab, mousing)
	w.Wait(`document.querySelector(".canvas").clientWidth > 600 && ` + rested)
	return s, w
}

func TestTheWorldFollowsAMouse(t *testing.T) {
	t.Parallel()
	_, w := desk(t)
	// At the whole map, turning out is left to the page.
	if !browser.Eval[bool](w.Tab, `(() => { reach(); return wheel(middle(".viewport"), 100); })()`) {
		t.Error("the wheel is held at the whole map")
	}
	w.Wait(wholeMap + ` && ` + everything + ` === "none"`)

	// Turning in zooms towards the pointer.
	const shapeOfPart = `'[data-task="plan/part"] .shape'`
	if !browser.Eval[bool](w.Tab, `(() => {
		reach();
		const at = middle(`+shapeOfPart+`);
		const held = !wheel(at, -100);
		const now = middle(`+shapeOfPart+`);
		return held && Math.hypot(now[0] - at[0], now[1] - at[1]) < 2;
	})()`) {
		t.Error("the wheel did not zoom towards the pointer")
	}
	w.Wait(closerMap + ` && ` + cursor + ` === "grab" && ` + everything + ` === "block"`)

	// A drag that ends on a shape opens nothing. Zoomed at its middle, the map
	// has room to move either way.
	w.do(`wheel(middle(".viewport"), -100);`)
	before := browser.Eval[string](w.Tab, transform)
	w.do(`drag(middle(".viewport"), 40, 30);
		document.querySelector('[data-task="plan/part"] a').dispatchEvent(
			new MouseEvent("click", {bubbles: true, cancelable: true, detail: 1}));`)
	w.Wait(fmt.Sprintf(`%s !== %q && document.querySelector('[data-task="plan/part"] a').getAttribute("aria-pressed") === "false"`,
		transform, before))

	// A click on a task opens the inspector.
	w.click(`[data-task="plan/part"] a`)
	w.inspects("plan/part")
	w.Wait(closerMap)

	w.do(`document.querySelector(".everything a").click();`)
	w.Wait(wholeMap + ` && ` + everything + ` === "none"`)
}

func TestAZoomedWorldWaitsTwoMinutesForAMouse(t *testing.T) {
	t.Parallel()
	_, w := desk(t)
	const in = `wheel(middle(".viewport"), -100); wheel(middle(".viewport"), -100);`
	// The inspector stands open, and that alone does not hold the map.
	w.do(in)
	w.Wait(closerMap)
	w.staysCloser(110000)
	w.do(`finger("move", 1, middle(".viewport"));`)
	w.staysCloser(110000)
	w.do(`wheel(middle(".viewport"), -1);`)
	w.staysCloser(110000)
	browser.Eval[any](w.Tab, `pass(11000)`)
	w.Wait(wholeMap)

	// What the reader selected holds it.
	w.click(`[data-task="plan/part"] a`)
	w.inspects("plan/part")
	w.do(in)
	w.Wait(closerMap)
	w.staysCloser(121000)
}

func TestAZoomedWorldGoesToNoRequestAndUsesFreeRoom(t *testing.T) {
	t.Parallel()
	s, w := desk(t)
	w.do(`wheel(middle(".viewport"), -100); wheel(middle(".viewport"), -100);`)
	w.Wait(closerMap)
	const height = `document.querySelector(".canvas").style.height`
	before, tall := browser.Eval[string](w.Tab, transform), browser.Eval[string](w.Tab, height)

	// A new request takes room that is free, and the map does not grow.
	s.submit(nil, "new", tt.Draft("new"))
	w.Wait(`document.querySelectorAll(".point.placed").length === 4 && ` + closerMap)
	if got := browser.Eval[string](w.Tab, height); got != tall {
		t.Errorf("the map grew from %s to %s", tall, got)
	}

	// The end of a request that nobody went to does not move the view.
	// The part and the new request are what still waits for a worker.
	for _, lease := range []*taskv1.Lease{s.take("bob"), s.take("bob")} {
		s.returns(lease, "done")
	}
	w.Wait(`!!document.querySelector(".region[data-ended]") && ` + closerMap)
	if got := browser.Eval[string](w.Tab, transform); got != before {
		t.Errorf("the view moved from %s to %s", before, got)
	}
}

func TestWhatGrowsInARequestThatWasGoneToCanBeDraggedTo(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	s.submit(nil, "plan", tt.Draft("plan"))
	plan := s.take("ann")
	for i := range 35 {
		s.submit(plan, fmt.Sprintf("part-%d", i), tt.Draft(fmt.Sprint(i)))
		s.take("bob")
	}
	w := watch(t, s.URL+"/world")
	w.Resize(390, 800)
	browser.Eval[any](w.Tab, touching)
	browser.Eval[any](w.Tab, mousing)
	w.Wait(`document.querySelector(".canvas").dataset.size === "3" && document.querySelector(".canvas").clientWidth < 390 && ` + rested)
	w.do(`const name = '.region[data-root="plan"] h2 a';
		document.querySelector(name).scrollIntoView({block: "center"});
		tap(middle(name));`)
	w.Wait(`document.querySelector('.region[data-root="plan"]').classList.contains("near") && ` + wholeMap + ` && ` +
		cursor + ` === "grab"`)

	for i := range 4 {
		s.submit(plan, fmt.Sprintf("more-%d", i), tt.Draft(fmt.Sprint("more", i)))
		s.take("bob")
	}
	w.Wait(`document.querySelectorAll(".point.placed").length === 40 && ` + rested)

	// Both ends of the request can be brought into the window.
	const request = `box('.outlines path[data-of="plan"]')`
	w.do(`drag(middle(".viewport"), 0, 5000);`)
	w.Wait(request + `.top >= box(".viewport").top - 1`)
	w.do(`drag(middle(".viewport"), 0, -5000);`)
	w.Wait(request + `.bottom <= box(".viewport").bottom + 1`)
}
