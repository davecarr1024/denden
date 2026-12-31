//go:build integration

package pages_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/davecarr1024/denden/internal/testkit/browser"
)

// wrongAtARequest is JavaScript for what of a request that was gone to is not
// within the window, and what lies on what. The names of the most crowded map
// stand where its tasks do, so there only their shapes are held apart.
const wrongAtARequest = `((root) => {
	const region = document.querySelector('.region[data-root="' + root + '"]');
	const crowded = document.querySelector(".canvas").dataset.size === "3";
	const frame = document.querySelector(".viewport").getBoundingClientRect();
	const seen = (n) => { const b = n.getBoundingClientRect(); return b.width > 1 && b.height > 1; };
	const part = (kind, of, n) => ({kind, of, box: n.getBoundingClientRect()});
	const parts = [];
	for (const thing of region.querySelectorAll(".thing")) {
		for (const n of thing.querySelectorAll(".shape, strong")) parts.push(part("thing", thing.dataset.thing, n));
	}
	for (const point of region.querySelectorAll(".point")) {
		for (const n of point.querySelectorAll(".shape, strong")) {
			if (seen(n)) parts.push(part(n.matches("strong") ? "name" : "task", point.dataset.task, n));
		}
	}
	parts.push(part("title", root, region.querySelector("h2")));
	const wrong = [];
	const said = (p) => p.kind + " " + p.of;
	const title = parts.at(-1).box;
	if (parts.some((p) => p.kind === "task" && p.box.top < title.bottom - 1)) wrong.push("the title is not at the top");
	// No thing is louder than a task: its shape and letters are no larger.
	for (const [selector, measure] of [[".shape", (n) => n.getBoundingClientRect().width],
		["strong", (n) => parseFloat(getComputedStyle(n).fontSize)]]) {
		const least = Math.min(...[...region.querySelectorAll(".point " + selector)].filter(seen).map(measure));
		if ([...region.querySelectorAll(".thing " + selector)].some((n) => measure(n) > least + .5)) {
			wrong.push("a thing has a larger " + selector + " than a task");
		}
	}
	parts.forEach((a, i) => {
		if (a.box.width <= 1 || a.box.left < frame.left - 1 || a.box.right > Math.min(frame.right, innerWidth) + 1 ||
			a.box.top < frame.top - 1 || a.box.bottom > Math.min(frame.bottom, innerHeight) + 1) {
			wrong.push(said(a) + " is not within the window");
		}
		for (const b of parts.slice(i + 1)) {
			if (a.of === b.of) continue;
			const tasks = [a, b].every((p) => p.kind === "task" || p.kind === "name");
			if (tasks && crowded && (a.kind === "name" || b.kind === "name")) continue;
			if (a.box.left < b.box.right - 1 && b.box.left < a.box.right - 1 &&
				a.box.top < b.box.bottom - 1 && b.box.top < a.box.bottom - 1) {
				wrong.push(said(a) + " lies on " + said(b));
			}
		}
	});
	return wrong;
})`

func TestGoingToARequestShowsAllOfIt(t *testing.T) {
	t.Parallel()
	requests := []string{"first", "second", "third"}
	for window, screen := range map[string]struct {
		size  func(*browser.Tab)
		touch bool
	}{
		"390 by 844":  {onAPhone, true},
		"360 by 640":  {func(tab *browser.Tab) { tab.Phone(360, 640) }, true},
		"1440 by 900": {onADesk, false},
	} {
		t.Run(window, func(t *testing.T) {
			t.Parallel()
			s := newSite(t, time.Hour)
			for _, key := range requests {
				s.bringsThingsAs(key)
			}
			w := watch(t, s.URL+"/overview")
			screen.size(w.Tab)
			load(w.Tab, `location.assign("/world")`)
			press := w.Click
			if screen.touch {
				press = w.Tap
			}
			w.Wait(`document.querySelectorAll(".point.placed").length === 15 && ` + rested)
			for _, request := range requests {
				region := fmt.Sprintf(`.region[data-root="%s"]`, request)
				press(w.Middle(region + " h2 a"))
				w.Wait(fmt.Sprintf(`[...document.querySelectorAll('%s .thing')].filter((n) => n.checkVisibility()).length === 5 && `, region) + rested)
				if got := browser.Eval[[]string](w.Tab, fmt.Sprintf(`%s(%q)`, wrongAtARequest, request)); len(got) > 0 {
					t.Errorf("in the window of %s, at the request %s: %q", window, request, got)
				}
				press(w.Middle(".everything a"))
				w.Wait(`document.querySelector(".everything").hidden && ` + rested)
			}
		})
	}
}
