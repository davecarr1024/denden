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

// countingPlacements counts what changes on the map, apart from the scale and
// place of all of it, and notes that after each movement of a zoom. The wait for
// the zoom to rest is held until restNow, so that a busy machine cannot end a
// zoom between two movements.
const countingPlacements = `(() => {
	const map = document.querySelector(".canvas");
	let count = 0;
	const note = (records) => count += records.filter((r) => r.target !== map).length;
	const observer = new MutationObserver(note);
	observer.observe(map, {subtree: true, attributes: true, childList: true});
	window.placements = () => { note(observer.takeRecords()); return count; };
	window.during = [];
	window.startCounting = () => { placements(); count = 0; during = []; };
	const moved = () => during.push(placements() + " " + map.style.getPropertyValue("--scale"));
	addEventListener("pointermove", moved);
	addEventListener("wheel", moved);
	const set = window.setTimeout.bind(window), clear = window.clearTimeout.bind(window);
	let held;
	window.realTime = false;
	window.setTimeout = (run, delay, ...rest) => {
		if (run.name !== "endZoom" || realTime) return set(run, delay, ...rest);
		held = run;
		return -1;
	};
	window.clearTimeout = (timer) => { if (timer === -1) held = undefined; else clear(timer); };
	window.restNow = () => { const run = held; held = undefined; run?.(); };
	// Where every name stands, and what it says.
	window.drawnNames = () => [...map.querySelectorAll("h2, h2 a, .point, .point strong, .thing, .outlines path, .tie")]
		.map((n) => [n.getAttribute("class"), n.getAttribute("style"), n.getAttribute("d"),
			n.matches("a, strong") ? n.textContent : ""].join("|"));
})()`

// lookingClosely opens a crowded world on a screen, and goes to one request.
func lookingClosely(t *testing.T, screen func(*browser.Tab)) (*site, watched) {
	t.Helper()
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
	w := watch(t, s.URL+"/overview")
	screen(w.Tab)
	load(w.Tab, `location.assign("/world")`)
	w.Wait(`document.querySelectorAll(".point.placed").length === 42 && ` + rested)
	browser.Eval[any](w.Tab, `visit("work-0")`)
	w.Wait(`!!document.querySelector('.region.near[data-root="work-0"]') && ` + rested)
	browser.Eval[any](w.Tab, countingPlacements)
	return s, w
}

// movesWithoutPlacing checks that no name was placed during the movements of a
// zoom, although the map came closer.
func (w watched) movesWithoutPlacing(before string, move func()) {
	w.t.Helper()
	property := browser.Eval[string](w.Tab, `document.querySelector(".canvas").style.getPropertyValue("--scale")`)
	browser.Eval[any](w.Tab, `startCounting()`)
	move()
	w.Wait(scale + ` > ` + before + ` && during.length >= 3`)
	for _, got := range browser.Eval[[]string](w.Tab, `during`) {
		if got != "0 "+property {
			w.t.Errorf("during the zoom, the changes on the map and its scale for names were %q, not %q", got, "0 "+property)
			return
		}
	}
}

// standsAsAtOnce checks that every name stands where it does if all of them are
// placed anew for how the map is looked at now.
func (w watched) standsAsAtOnce() {
	w.t.Helper()
	w.Wait(`placements() > 0 && ` + rested)
	if !browser.Eval[bool](w.Tab, `(() => {
		const rest = JSON.stringify(drawnNames());
		labelled = undefined;
		apply();
		return JSON.stringify(drawnNames()) === rest;
	})()`) {
		w.t.Error("after the zoom, names do not stand where they would at once")
	}
}

func TestAPinchOfTheWorldPlacesNamesOnceTheFingersAreLifted(t *testing.T) {
	t.Parallel()
	_, w := lookingClosely(t, onAPhone)
	before := browser.Eval[string](w.Tab, `String(`+scale+`)`)
	w.movesWithoutPlacing(before, func() { w.Pinch(w.Middle(".viewport"), 100, 150) })
	w.standsAsAtOnce()
}

func TestAWheelOverTheWorldPlacesNamesOnceItRests(t *testing.T) {
	t.Parallel()
	s, w := lookingClosely(t, onADesk)
	at := w.Middle(".viewport")
	turn := func() {
		for range 3 {
			w.Wheel(at, -10)
		}
	}
	before := browser.Eval[string](w.Tab, `String(`+scale+`)`)
	w.movesWithoutPlacing(before, turn)
	browser.Eval[any](w.Tab, `restNow()`)
	w.standsAsAtOnce()

	// A reading that comes during a zoom is shown after it.
	turn()
	s.submit(nil, "new", tt.Draft("new"))
	w.Wait(`!!waiting?.[0].querySelector('.region[data-root="new"]')`)
	if browser.Eval[bool](w.Tab, `!!document.querySelector('.region[data-root="new"]')`) {
		t.Error("a reading is shown while the map is zoomed")
	}
	browser.Eval[any](w.Tab, `restNow()`)
	w.Wait(`!!document.querySelector('.region.placed[data-root="new"]')`)

	// The wait for the rest also ends by itself.
	browser.Eval[any](w.Tab, `(realTime = true)`)
	w.Wheel(at, -10)
	w.Wait(`zooming === undefined && labelled[2] === view.scale`)
}
