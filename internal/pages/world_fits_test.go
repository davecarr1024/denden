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

// crowd submits this many requests of 15 tasks. The first has a question.
func crowd(s *site, requests int) {
	s.submit(nil, "ask-plan", tt.Look("rail"))
	asking := s.claim("ann")
	var leases []*taskv1.Lease
	for i := 1; i < requests; i++ {
		s.submit(nil, fmt.Sprintf("work-%d", i), tt.Draft(fmt.Sprintf("Make the thing number %d", i)))
		leases = append(leases, s.take("ann"))
	}
	s.person.Store(look)
	s.submit(asking, "ask", tt.Look("which"))
	for i, lease := range append([]*taskv1.Lease{asking}, leases...) {
		for j := range 13 {
			s.submit(lease, fmt.Sprint("part-", j), tt.Draft(fmt.Sprint(i, "-", j)))
		}
		if i > 0 {
			s.submit(lease, "part-13", tt.Draft(fmt.Sprint(i, "-13")))
		}
	}
}

// hidden is JavaScript for how many shapes and outlines are not within the window
// of the map, and crossed for how many pairs of clusters or names cover each
// other. Clusters are round, or else have straight sides.
const (
	hidden = `(() => {
		const v = document.querySelector(".viewport").getBoundingClientRect();
		return [...document.querySelectorAll(".outlines path, .point .shape, .hex")].filter((n) => {
			const b = n.getBoundingClientRect();
			return b.left < v.left - 1 || b.right > v.right + 1 || b.top < v.top - 1 || b.bottom > v.bottom + 1;
		}).length;
	})()`
	crossed = `(() => {
		const apart = (a, b) => a.right <= b.left + 1 || b.right <= a.left + 1 || a.bottom <= b.top + 1 || b.bottom <= a.top + 1;
		const outlines = [...document.querySelectorAll(".outlines path")].map((n) =>
			({of: n.dataset.of, round: n.getAttribute("d").includes("Q"), box: n.getBoundingClientRect()}));
		const names = [...document.querySelectorAll(".region:not(.unnamed):not(.alone) h2")].map((n) =>
			({of: n.closest(".region").dataset.root, box: n.getBoundingClientRect()}));
		// A round outline wavers a little inside its box.
		const meet = (box, other) => {
			if (!other.round) return !apart(box, other.box);
			const r = other.box.width / 2, x = other.box.x + r, y = other.box.y + other.box.height / 2;
			return Math.hypot(Math.max(box.left - x, 0, x - box.right), Math.max(box.top - y, 0, y - box.bottom)) < r * .95 - 1;
		};
		let count = 0;
		outlines.forEach((a, i) => outlines.slice(i + 1).forEach((b) => {
			const centre = (o) => [o.box.x + o.box.width / 2, o.box.y + o.box.height / 2];
			const [ax, ay] = centre(a), [bx, by] = centre(b);
			if (a.round && b.round ? Math.hypot(ax - bx, ay - by) < (a.box.width + b.box.width) / 2 * .97 : !apart(a.box, b.box)) count++;
		}));
		names.forEach((a, i) => {
			count += names.slice(i + 1).filter((b) => !apart(a.box, b.box)).length;
			// Only a map without counts places each name clear of the other clusters.
			if (document.querySelector(".canvas.bare")) count += outlines.filter((o) => o.of !== a.of && meet(a.box, o)).length;
		});
		return count;
	})()`
	// The question and its ring are large enough for a finger, and nothing covers it.
	tappable = `(() => {
		const shape = document.querySelector('[data-task="ask-plan/ask"] .shape');
		const b = shape.getBoundingClientRect();
		return b.width >= 30 && b.height >= 30 &&
			document.elementFromPoint(b.x + b.width / 2, b.y + b.height / 2)?.closest(".point")?.dataset.task === "ask-plan/ask";
	})()`
)

// The tests of crowded maps do not run in parallel with others: a page with
// hundreds of shapes is slow to draw in a browser that many tabs share, and a
// tab can be used for only so long.
func TestTheWholeWorldShowsEverythingAtOnce(t *testing.T) {
	for _, requests := range []int{3, 8, 25} {
		t.Run(fmt.Sprint(requests), func(t *testing.T) {
			s := newSite(t, time.Hour)
			crowd(s, requests)
			// Each size has a tab of its own, as a tab can be used for only so long.
			for _, size := range [][2]int64{{360, 640}, {1440, 900}} {
				t.Run(fmt.Sprint(size[0]), func(t *testing.T) {
					w := watchStill(t, s.URL+"/world")
					w.Resize(size[0], size[1])
					// The map is arranged for this window when it takes over half its width.
					const wide = `document.querySelector(".canvas").offsetWidth * ` + scale
					w.until(fmt.Sprintf(`document.querySelectorAll(".point.placed").length === %d && %s > %d && %s < %d && `,
						15*requests, wide, size[0]/2, wide, size[0]) + rested)
					w.until(hidden + ` === 0`)
					if got := browser.Eval[int](w.Tab, crossed); got != 0 {
						t.Errorf("at %v, %d clusters and names cover each other", size, got)
					}
					w.until(`(() => { reach(); return ` + tappable + `; })()`)
					w.goesBack()
				})
			}
		})
	}
}

// watchStill watches the world with less motion, and can touch it. Nothing here
// looks at motion, and in a crowded map what runs would be drawn anew all the
// time, which takes much of the time that a tab has.
func watchStill(t *testing.T, url string) watched {
	t.Helper()
	w := watch(t, url)
	w.ReduceMotion()
	browser.Eval[any](w.Tab, touching)
	// The script fills in the signs of the shapes, so the map has been drawn.
	w.until(`!!document.querySelector(".point.placed .shape b")?.textContent`)
	return w
}

// until waits like Wait. After a failure it names the test and the condition
// once more, below the text of the page, which in a crowded map is so long that
// the end of a log may hold nothing else.
func (w watched) until(expression string) {
	w.t.Helper()
	done := false
	defer func() {
		if !done {
			w.t.Logf("%s failed while waiting for: %s", w.t.Name(), expression)
		}
	}()
	w.Wait(expression)
	done = true
}

// goesBack looks closer and returns by each way there is.
func (w watched) goesBack() {
	w.t.Helper()
	whole := browser.Eval[float64](w.Tab, scale)
	closer := fmt.Sprintf(`%s > %f && %s`, scale, whole*1.05, rested)
	back := fmt.Sprintf(`Math.abs(%s - %f) < .001 && `, scale, whole) + rested
	const zoom = `document.querySelector(".viewport").dispatchEvent(new WheelEvent("wheel",
		{bubbles: true, cancelable: true, ctrlKey: true, deltaY: %d, clientX: middle(".viewport")[0], clientY: middle(".viewport")[1]}));`
	in := fmt.Sprintf(zoom, -100)
	for _, way := range []func(){
		func() { w.do(fmt.Sprintf(zoom, 100) + fmt.Sprintf(zoom, 100)) },
		func() { w.click("[data-everything]") },
		func() { w.Press("\u001b") },
		// A click outside every outline: a crowded window may show no free spot.
		func() {
			w.do(`document.querySelector(".viewport").dispatchEvent(new MouseEvent("click",
				{bubbles: true, cancelable: true, detail: 1, clientX: -999, clientY: -999}));`)
		},
		func() { browser.Eval[any](w.Tab, `pass(121000)`) },
	} {
		w.do(in)
		w.until(closer)
		way()
		w.until(back)
	}
}

func TestATapOnAShapeTooSmallToHitGoesToItsRequest(t *testing.T) {
	s := newSite(t, time.Hour)
	crowd(s, 25)
	w := watchStill(t, s.URL+"/world")
	w.Resize(360, 640)
	w.until(`document.querySelectorAll(".point.placed").length === 375 && ` + scale + ` < 1 && ` + rested)
	// Every name is there to be read aloud.
	w.until(`[...document.querySelectorAll(".point strong, .region h2 a")].every((n) =>
		getComputedStyle(n).display !== "none" && getComputedStyle(n).visibility === "visible")`)

	const part = `[data-task="work-1/part-3"]`
	w.do(`tap(middle('` + part + ` .shape'));`)
	w.until(scale + ` >= 1 && ` + rested + ` && document.querySelector('.region[data-root="work-1"]').classList.contains("near") &&
		document.querySelector('` + part + ` strong').getBoundingClientRect().width > 1 &&
		document.querySelector('` + part + ` a').getAttribute("aria-pressed") === "false"`)

	// Then it can be selected, and going back ends that, so that a later look
	// drifts back.
	w.do(`tap(middle('` + part + ` .shape'));`)
	w.inspects("work-1/part-3")
	w.Press("\u001b")
	w.until(scale + ` < 1 && location.search === "" && !document.querySelector(".point.chosen") && ` + rested)
	w.do(`tap(middle('` + part + ` .shape'));`)
	w.until(scale + ` >= 1 && ` + rested)
	browser.Eval[any](w.Tab, `pass(121000)`)
	w.until(scale + ` < 1 && ` + rested)
}
