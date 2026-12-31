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

// wronglyDrawn is JavaScript for what is wrong with a map that shows much work at
// once: what is outside its window, what covers what, and names of tasks that are
// drawn.
const wronglyDrawn = `(() => {
	const frame = document.querySelector(".viewport").getBoundingClientRect();
	const map = document.querySelector(".canvas");
	const wrong = [...map.querySelectorAll(".outlines path, .point .shape")].filter((n) => {
		const b = n.getBoundingClientRect();
		return b.left < frame.left - 1 || b.right > frame.right + 1 || b.top < frame.top - 1 || b.bottom > frame.bottom + 1;
	}).map((n) => "outside: " + (n.closest("[data-task]")?.dataset.task ?? n.dataset.of));
	const paths = [...map.querySelectorAll(".outlines path")];
	for (const [i, a] of paths.entries()) {
		const round = Array.from({length: 48}, (_, at) => a.getPointAtLength(a.getTotalLength() * at / 48));
		for (const b of paths.slice(i + 1)) {
			if (round.some((point) => b.isPointInFill(point))) wrong.push("outlines: " + a.dataset.of + " " + b.dataset.of);
		}
	}
	const names = [...map.querySelectorAll(".region h2")].filter((n) => getComputedStyle(n).opacity !== "0");
	if (!names.length) wrong.push("no request is named");
	for (const [i, name] of names.entries()) {
		const a = name.getBoundingClientRect();
		for (const other of names.slice(i + 1)) {
			const b = other.getBoundingClientRect();
			if (a.left < b.right - .5 && b.left < a.right - .5 && a.top < b.bottom - .5 && b.top < a.bottom - .5) {
				wrong.push("names: " + name.innerText + " " + other.innerText);
			}
		}
	}
	const tasks = [...map.querySelectorAll(".point strong")].filter((n) => n.getBoundingClientRect().width > 1);
	if (tasks.length) wrong.push(tasks.length + " names of tasks are drawn");
	return wrong;
})()`

const (
	allShown  = `!document.querySelector(".viewport.closer") && ` + rested
	lookedAt  = `!!document.querySelector(".viewport.closer") && ` + rested
	arranging = `(() => { arranged = undefined; const from = performance.now(); place(); document.body.offsetHeight; return performance.now() - from })()`
)

// showsAll checks the whole map, and that arranging it comes to an end. The limit
// on the shortest of three times only finds a search without an end, and is no
// measure of speed: many tests at once keep the machine busy.
func (w watched) showsAll(screen string) {
	w.t.Helper()
	if got := browser.Eval[[]string](w.Tab, wronglyDrawn); len(got) > 0 {
		w.t.Errorf("on the %s: %q", screen, got)
	}
	arrange := func() float64 { return browser.Eval[float64](w.Tab, arranging) }
	if took := min(arrange(), arrange(), arrange()); took >= 2000 {
		w.t.Errorf("on the %s, arranging took %.0f ms", screen, took)
	}
	browser.Eval[any](w.Tab, `document.querySelector(".viewport").scrollIntoView({block: "end"})`)
}

func TestTheWorldShowsMuchWorkAllAtOnce(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	// 25 requests of 15 tasks, one of which is a question.
	s.submit(nil, "request-0", tt.Look("rail"))
	plan := s.claim("ann")
	leases := []*taskv1.Lease{plan}
	for i := range 24 {
		s.submit(nil, fmt.Sprintf("request-%d", i+1), tt.Draft(fmt.Sprint("request", i)))
		leases = append(leases, s.take("ann"))
	}
	s.person.Store(look)
	s.submit(plan, "ask", tt.Look("which"))
	for i, lease := range leases {
		parts := 14
		if i == 0 {
			parts = 13
		}
		for j := range parts {
			s.submit(lease, fmt.Sprint("part-", j), tt.Draft(fmt.Sprint(i, "-", j)))
		}
	}

	w := watch(t, s.URL+"/overview")
	w.Resize(1440, 900)
	load(w.Tab, `location.assign("/world")`)
	w.Wait(`document.querySelectorAll(".point.placed").length === 375 && !!document.querySelector(".canvas.far") && ` + rested)
	w.showsAll("desk")

	// One click on a shape goes to its request and opens the inspector for it,
	// which names no worker.
	before := browser.Eval[map[string]string](w.Tab, places)
	opened := func(window string) {
		t.Helper()
		w.Wait(lookedAt + ` && ` + scale + ` >= 1 && !!document.querySelector(".region.near")`)
		w.inspects("request-7")
		w.Wait(seenBeside("request-7"))
		if browser.Eval[bool](w.Tab, `/\bann\b/.test(document.getElementById("inspect").innerText)`) {
			t.Errorf("in the window of %s, the inspector names the worker", window)
		}
		w.Press("\u001b")
		w.Wait(`!!document.querySelector("body > aside.closed")`)
	}
	w.Click(w.Middle(`[data-task="request-7"] .shape`))
	opened("1440 by 900")
	w.Click(w.Middle("[data-everything]"))
	w.Wait(allShown)
	w.stayed(before)

	at := w.Middle(".viewport")
	in := func() {
		w.Wheel(at, -100)
		w.Wait(lookedAt)
	}
	in()
	w.Wheel(at, 100)
	w.Wait(allShown)
	in()
	w.Click(w.Middle("[data-everything]"))
	w.Wait(allShown)
	in()
	w.Press("\u001b")
	w.Wait(allShown)

	w.Phone(360, 640)
	// The layout width of the canvas is that of the room it was last arranged for,
	// however small it is drawn, and so tells when that has happened.
	w.Wait(`document.querySelector(".canvas").clientWidth < 360 && ` + rested)
	w.showsAll("phone")
	at = w.Middle(".viewport")
	w.Pinch(at, 80, 200)
	w.Wait(lookedAt)
	w.Pinch(at, 260, 40)
	w.Wait(allShown)

	// One tap does the same.
	w.Tap(w.Middle(`[data-task="request-7"] .shape`))
	opened("360 by 640")
	w.Tap(w.Middle("[data-everything]"))
	w.Wait(allShown)

	// A map without a height arranges nothing, and a tiny one comes to an end.
	const resize = `Object.assign(document.querySelector(".viewport").style, {minHeight: "0", padding: "0", width: %q, height: %q})`
	if !browser.Eval[bool](w.Tab, `(() => { `+fmt.Sprintf(resize, "", "0px")+`; arranged = undefined; place(); return arranged === undefined })()`) {
		t.Error("a map without a height is arranged")
	}
	browser.Eval[any](w.Tab, fmt.Sprintf(resize, "120px", "120px"))
	w.Wait(`document.querySelector(".canvas").clientWidth === 120 && ` + rested)

	// The question is tapped on the phone.
	browser.Eval[any](w.Tab, `document.querySelector(".viewport").removeAttribute("style")`)
	w.Wait(`document.querySelector(".canvas").clientWidth > 200 && ` + rested)
	browser.Eval[any](w.Tab, `document.querySelector(".viewport").scrollIntoView({block: "end"})`)
	w.Tap(w.Middle(".point.asks .shape"))
	w.Arrives("/for-you")
}
