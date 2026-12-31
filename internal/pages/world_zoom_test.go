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

// The browser of the tests has no touch, so fingers are pointer events that are
// sent in the page. The wait of the map for its way back runs by a clock of the
// test, which pass puts forward.
const touching = `(() => {
	const under = ([x, y]) => document.elementFromPoint(x, y) ?? document.querySelector(".viewport");
	window.finger = (type, id, at) => under(at).dispatchEvent(new PointerEvent("pointer" + type, {
		bubbles: true, cancelable: true, pointerId: id, pointerType: "touch", isPrimary: id === 1,
		button: type === "move" ? -1 : 0, buttons: type === "up" ? 0 : 1, clientX: at[0], clientY: at[1]}));
	window.tap = (at) => {
		finger("down", 1, at);
		finger("up", 1, at);
		under(at).dispatchEvent(new MouseEvent("click", {bubbles: true, cancelable: true, detail: 1, clientX: at[0], clientY: at[1]}));
	};
	window.box = (selector) => document.querySelector(selector).getBoundingClientRect();
	window.middle = (selector) => { const b = box(selector); return [b.x + b.width / 2, b.y + b.height / 2]; };
	// The end of the map is brought to the end of the window, clear of what stays at its top.
	window.reach = () => document.querySelector(".viewport").scrollIntoView({block: "end"});
	// A point of the window of the map that is well outside every request.
	window.empty = () => {
		const frame = box(".viewport"), map = box(".canvas");
		const closeness = new DOMMatrix(getComputedStyle(document.querySelector(".canvas")).transform).a;
		const taken = (x, y) => [...document.querySelectorAll(".outlines path")].some((path) =>
			[[0, 0], [-10, 0], [10, 0], [0, -10], [0, 10]].some(([across, down]) => path.isPointInFill(
				new DOMPoint((x - map.left) / closeness + across, (y - map.top) / closeness + down))));
		for (let y = frame.top + 3; y < frame.bottom; y += 8) {
			for (let x = frame.left + 3; x < frame.right - 20; x += 8) {
				const hit = document.elementFromPoint(x, y);
				if (hit?.closest(".viewport") && !hit.closest("a") && !taken(x, y)) return [x, y];
			}
		}
		throw new Error("no empty space in the window of the map");
	};
	const set = window.setTimeout.bind(window), clear = window.clearTimeout.bind(window);
	const waits = new Map();
	let time = 0, id = 0;
	window.setTimeout = (run, delay, ...rest) => {
		if (run.name !== "rest") return set(run, delay, ...rest);
		waits.set(--id, {run, at: time + delay});
		return id;
	};
	window.clearTimeout = (timer) => { if (!waits.delete(timer)) clear(timer); };
	window.pass = (length) => {
		time += length;
		for (const [timer, {run, at}] of waits) {
			if (at > time) continue;
			waits.delete(timer);
			run();
		}
	};
})()`

// scale is JavaScript for how closely the map is looked at.
const scale = `new DOMMatrix(getComputedStyle(document.querySelector(".canvas")).transform).a`

const (
	wholeMap  = scale + ` === 1 && ` + rested
	closerMap = scale + ` > 1.1 && ` + rested
)

// covering is JavaScript for whether no edge of the map has come into the window.
const covering = `(() => {
	const map = box(".canvas"), frame = box(".viewport"), pad = 9.6;
	// A map that is wider than the window only has to fill the window.
	const wide = Math.min(document.querySelector(".canvas").offsetWidth, document.querySelector(".viewport").clientWidth - 2 * pad);
	return map.left <= frame.left + pad + 1 && map.right >= frame.left + pad + wide - 1;
})()`

// staysCloser puts the clock of the test forward, and expects the map to be as
// close as before.
func (w watched) staysCloser(milliseconds int) {
	w.t.Helper()
	if !browser.Eval[bool](w.Tab, fmt.Sprintf(`(() => { pass(%d); return %s > 1.1; })()`, milliseconds, scale)) {
		w.t.Errorf("the map went back after %d ms more", milliseconds)
	}
}

func (w watched) do(script string) {
	w.t.Helper()
	browser.Eval[any](w.Tab, `(() => { reach(); `+script+` })()`)
}

// phone opens the world at a phone's size, with two requests: a plan with a part,
// and another that runs by itself.
func phone(t *testing.T) (s *site, w watched, plan, other *taskv1.Lease) {
	t.Helper()
	s = newSite(t, time.Hour)
	plan, other = twoRequests(s)
	w = watch(t, s.URL+"/world")
	w.Resize(390, 844)
	browser.Eval[any](w.Tab, touching)
	w.Wait(`document.querySelectorAll(".point.placed").length === 3 && document.querySelector(".canvas").clientWidth < 390 && ` + rested)
	return s, w, plan, other
}

// twoRequests submits a plan with a part, and another that runs by itself.
func twoRequests(s *site) (plan, other *taskv1.Lease) {
	s.submit(nil, "plan", tt.Draft("plan"))
	plan = s.take("ann")
	s.submit(nil, "other", tt.Draft("other"))
	other = s.take("ann")
	s.submit(plan, "part", tt.Draft("part"))
	return plan, other
}

// onePlanThatFills opens the world at a phone's size, with one request that is so
// large that it fills the map.
func onePlanThatFills(t *testing.T) (s *site, w watched, plan *taskv1.Lease) {
	t.Helper()
	s = newSite(t, time.Hour)
	s.submit(nil, "plan", tt.Draft("plan"))
	plan = s.take("ann")
	for i := range 35 {
		s.submit(plan, fmt.Sprintf("part-%d", i), tt.Draft(fmt.Sprint(i)))
		s.take("bob")
	}
	w = watch(t, s.URL+"/world")
	w.Resize(390, 800)
	browser.Eval[any](w.Tab, touching)
	w.Wait(`document.querySelector(".canvas").dataset.size === "3" && document.querySelector(".canvas").getBoundingClientRect().width < 390 && ` + rested)
	return s, w, plan
}

const (
	otherName = `.region[data-root="other"] h2 a`
	// Below the tasks of a request, and within its outline.
	blank = `(() => { const b = box('.outlines path[data-of="plan"]'); return [b.x + b.width / 2, b.bottom - 5]; })()`
)

func TestTheWorldIsZoomedAndMovedByFingers(t *testing.T) {
	t.Parallel()
	_, w, _, _ := phone(t)
	w.Wait(`getComputedStyle(document.querySelector(".viewport")).touchAction === "none"`)
	// One finger leaves the whole map where it is.
	w.do(`const [x, y] = middle(".viewport"); finger("down", 1, [x, y]); finger("move", 1, [x - 60, y - 60]); finger("up", 1, [x - 60, y - 60]);`)
	w.Wait(wholeMap)

	w.do(`const [x, y] = middle(".viewport");
		finger("down", 1, [x - 40, y]); finger("down", 2, [x + 40, y]);
		finger("move", 2, [x + 120, y]);
		finger("up", 1, [x - 40, y]); finger("up", 2, [x + 120, y]);`)
	w.Wait(scale + ` > 1.9 && ` + scale + ` < 2.1 && ` + covering)
	w.Wait(`getComputedStyle(document.querySelector(".viewport")).touchAction === "none"`)

	// One finger now moves it, and not past its edge.
	const place = `document.querySelector(".canvas").style.transform`
	before := browser.Eval[string](w.Tab, place)
	w.do(`const [x, y] = middle(".viewport"); finger("down", 1, [x, y]); finger("move", 1, [x + 30, y + 30]); finger("up", 1, [x + 30, y + 30]);`)
	w.Wait(fmt.Sprintf(`%s !== %q`, place, before))
	for _, far := range []int{3000, -3000} {
		w.do(fmt.Sprintf(`const [x, y] = middle(".viewport"); finger("down", 1, [x, y]); finger("move", 1, [x + %d, y]); finger("up", 1, [x, y]);`, far))
		w.Wait(covering)
	}

	// Closer than one task that fills much of the map it does not come, and
	// farther than the whole map it does not go.
	const pinch = `const [x, y] = middle(".viewport");
		finger("down", 1, [x - 5, y]); finger("down", 2, [x + 5, y]);
		finger("move", 2, [x + %d, y]);
		finger("up", 1, [x, y]); finger("up", 2, [x, y]);`
	w.do(fmt.Sprintf(pinch, 3000))
	w.Wait(`box(".point .shape").width > box(".viewport").width / 3 && box(".point .shape").width < box(".viewport").width`)
	w.do(fmt.Sprintf(pinch, -4))
	w.Wait(wholeMap)

	// A wheel with Ctrl does the same.
	const wheel = `document.querySelector(".viewport").dispatchEvent(new WheelEvent("wheel",
		{bubbles: true, cancelable: true, ctrlKey: true, deltaY: %d, clientX: middle(".viewport")[0], clientY: middle(".viewport")[1]}));`
	w.do(fmt.Sprintf(wheel, -100))
	w.Wait(closerMap)
	w.do(fmt.Sprintf(wheel, 100))
	w.Wait(wholeMap)
}

func TestATapGoesToAPartOfTheWorld(t *testing.T) {
	t.Parallel()
	_, w, _, _ := phone(t)
	w.do(`tap(` + blank + `);`)
	// The request fills the map.
	w.Wait(closerMap + ` && (() => {
		const request = box('.outlines path[data-of="plan"]'), frame = box(".viewport");
		return request.left >= frame.left - 1 && request.right <= frame.right + 1 && request.width > frame.width * .8;
	})()`)

	// A task opens the inspector, and the map stays as close.
	w.do(`tap(middle('[data-task="plan/part"] .shape'));`)
	w.inspects("plan/part")
	w.Wait(closerMap)

	// The first tap on empty space closes the inspector, and the next goes back.
	w.do(`tap(empty());`)
	w.Wait(`!!document.querySelector("body > aside.closed") && ` + closerMap)
	w.do(`tap(empty());`)
	w.Wait(wholeMap)
}

func TestACrowdedWorldNamesTheTasksOfTheRequestThatIsGoneTo(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	var leases []*taskv1.Lease
	for i := range 6 {
		s.submit(nil, fmt.Sprintf("work-%d", i), tt.Draft(fmt.Sprint("work", i)))
		leases = append(leases, s.take("ann"))
	}
	for i, lease := range leases {
		for j := range 6 {
			s.submit(lease, fmt.Sprint("part-", j), tt.Draft(fmt.Sprint(i, "-", j)))
		}
	}
	w := watch(t, s.URL+"/world")
	w.Resize(390, 844)
	browser.Eval[any](w.Tab, touching)
	w.Wait(`document.querySelector(".canvas").dataset.size === "3" && ` + rested)
	const named = `[...document.querySelectorAll('.region[data-root="work-0"] .point strong')].filter((n) => n.getBoundingClientRect().width > 1).length`
	// The one that runs is named, unless the map is drawn smaller.
	w.Wait(named + ` <= 1`)
	w.do(`const name = '.region[data-root="work-0"] h2 a';
		document.querySelector(name).scrollIntoView({block: "center"});
		tap(middle(name));`)
	w.Wait(closerMap + ` && ` + named + ` === 7`)
}

func TestATapOnARequestThatOverfillsTheWorldNamesItsTasks(t *testing.T) {
	t.Parallel()
	_, w, _ := onePlanThatFills(t)

	const near = `document.querySelector('.region[data-root="plan"]').classList.contains("near")`
	w.do(`const name = '.region[data-root="plan"] h2 a';
		document.querySelector(name).scrollIntoView({block: "center"});
		tap(middle(name));`)
	w.Wait(near + ` && ` + scale + ` === 1 && ` + rested)

	// Back on the smaller map, nothing is near, also after a tap outside the outline.
	const smaller = scale + ` < 1 && ` + rested
	w.Press("\u001b")
	w.Wait(`!` + near + ` && ` + smaller)
	w.do(`const b = box('.outlines path[data-of="plan"]');
		tap([b.left + 2, b.top + 2]);`)
	w.Wait(`!` + near + ` && ` + smaller)
}

func TestTheWorldGoesBackToTheWholeMap(t *testing.T) {
	t.Parallel()
	_, w, _, _ := phone(t)
	w.do(`tap(` + blank + `);`)
	w.Wait(closerMap)
	w.staysCloser(110000)
	browser.Eval[any](w.Tab, `pass(11000)`)
	w.Wait(wholeMap)

	// Not while something is selected. Escape closes it, and then goes back.
	w.do(`tap(` + blank + `);`)
	w.Wait(closerMap)
	w.do(`tap(middle('[data-task="plan/part"] .shape'));`)
	w.inspects("plan/part")
	w.staysCloser(121000)
	w.Press("\u001b")
	w.Wait(`!!document.querySelector("body > aside.closed")`)
	w.Press("\u001b")
	w.Wait(wholeMap)

	// From the keyboard, the name of a request goes to it, at once with less motion.
	w.ReduceMotion()
	browser.Eval[any](w.Tab, `document.querySelector('`+otherName+`').focus()`)
	w.Press("\r")
	w.Wait(scale + ` > 1.1`)
	if !browser.Eval[bool](w.Tab, rested) {
		t.Error("the map glides although less motion was asked for")
	}
}

func TestTheWorldStaysWhereItIsLookedAtWhenAReadingArrives(t *testing.T) {
	t.Parallel()
	s, w, plan, other := phone(t)
	w.do(`tap(middle('` + otherName + `'));`)
	w.Wait(closerMap)
	// Where the shape stands within the window of the map.
	const stands = `(() => { const n = box('[data-task="other"] .shape'), v = box(".viewport");
		return Math.round(n.x - v.x) + "," + Math.round(n.y - v.y) + "," + Math.round(n.width); })()`
	before := browser.Eval[string](w.Tab, stands)

	s.submit(plan, "more", tt.Draft("more"))
	s.submit(nil, "new", tt.Draft("new"))
	w.Wait(`document.querySelectorAll(".point.placed").length === 5 && ` + closerMap)
	if got := browser.Eval[string](w.Tab, stands); got != before {
		t.Errorf("what was looked at moved from %s to %s", before, got)
	}

	// What is looked at ends.
	s.returns(other, "done")
	w.Wait(shape("other", "succeeded", "succeeded") + ` && ` + wholeMap)
}
