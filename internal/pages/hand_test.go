//go:build integration

package pages_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/davecarr1024/denden/internal/testkit/browser"
)

// These tests use the pages with a real mouse and real fingers, on a large screen and on
// a phone, and check what a reader would notice.

// placed is JavaScript for how the map is looked at.
const placed = `document.querySelector(".canvas").style.transform + document.querySelector(".viewport").scrollTop`

// inHand opens the world on a screen, with two requests: a plan with a part, and another
// that runs by itself.
func inHand(t *testing.T, screen func(*browser.Tab)) watched {
	t.Helper()
	s := newSite(t, time.Hour)
	twoRequests(s)
	w := watch(t, s.URL+"/overview")
	screen(w.Tab)
	load(w.Tab, `location.assign("/world")`)
	w.Wait(`document.querySelectorAll(".point.placed").length === 3 && ` + rested)
	return w
}

func onADesk(tab *browser.Tab)  { tab.Resize(1440, 900) }
func onAPhone(tab *browser.Tab) { tab.Phone(390, 844) }

// selectsNothing checks that no text was selected.
func (w watched) selectsNothing(after string) {
	w.t.Helper()
	if got := browser.Eval[string](w.Tab, `getSelection().toString()`); got != "" {
		w.t.Errorf("%s selected %q", after, got)
	}
}

// keepsPage does something that the page must not scroll or grow for.
func (w watched) keepsPage(what string, do func()) {
	w.t.Helper()
	const page = `scrollX + "," + scrollY + "," + visualViewport.scale`
	before := browser.Eval[string](w.Tab, page)
	do()
	if after := browser.Eval[string](w.Tab, page); after != before {
		w.t.Errorf("%s moved the page from %s to %s", what, before, after)
	}
}

// seesWhatRuns checks that a reader sees each running task and can read the names of
// their requests, without scrolling.
func (w watched) seesWhatRuns() {
	w.t.Helper()
	unseen := browser.Eval[[]string](w.Tab, `(() => {
		const frame = document.querySelector(".viewport").getBoundingClientRect();
		const seen = (n) => {
			const b = n.getBoundingClientRect();
			const at = document.elementFromPoint(b.x + b.width / 2, b.y + b.height / 2);
			return b.left >= frame.left && b.right <= frame.right && b.top >= frame.top && b.bottom <= Math.min(frame.bottom, innerHeight) &&
				!!at && (n.contains(at) || at.contains(n));
		};
		// Letters below 9 pixels cannot be read on a phone in the hand.
		const read = (n) => seen(n) && n.getBoundingClientRect().height / n.offsetHeight * parseFloat(getComputedStyle(n).fontSize) >= 9;
		const running = [...document.querySelectorAll(".point.lit")];
		const names = new Set(running.map((n) => n.closest(".region").querySelector("h2 a")));
		return [...running.filter((n) => !seen(n.querySelector(".shape"))).map((n) => "the task " + n.dataset.task),
			...[...names].filter((n) => !read(n)).map((n) => "the name " + n.innerText)];
	})()`)
	if len(unseen) > 0 {
		w.t.Errorf("a reader does not see %q", unseen)
	}
}

func TestAReaderSeesWhatRuns(t *testing.T) {
	t.Parallel()
	for name, screen := range map[string]func(*browser.Tab){"desk": onADesk, "phone": onAPhone} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			inHand(t, screen).seesWhatRuns()
		})
	}
}

func TestAWheelZoomsTheWorldAndNeverScrollsThePage(t *testing.T) {
	t.Parallel()
	w := inHand(t, onADesk)
	at := w.Middle(".viewport")
	w.keepsPage("a turn of the wheel over the map", func() {
		w.Wheel(at, -100)
		w.Wait(closerMap)
		w.Wheel(at, 100)
		w.Wait(wholeMap)
	})
	w.selectsNothing("the wheel")
	w.keepsPage("a turn of the wheel over the whole map", func() { w.Wheel(at, 100) })
}

func TestFingersZoomAndMoveTheWorld(t *testing.T) {
	t.Parallel()
	w := inHand(t, onAPhone)
	at := w.Middle(".viewport")
	w.keepsPage("two fingers on the map", func() {
		w.Pinch(at, 80, 200)
		w.Wait(closerMap)
	})
	before := browser.Eval[string](w.Tab, placed)
	w.keepsPage("a finger on the closer map", func() {
		w.Swipe(at, at.By(60, 60))
		if after := browser.Eval[string](w.Tab, placed); after == before {
			t.Errorf("the map stayed at %s", before)
		}
	})
	w.selectsNothing("a finger")
	w.Pinch(at, 260, 40)
	w.Wait(wholeMap)
}

func TestATaskOpensInTheInspectorAndCloses(t *testing.T) {
	t.Parallel()
	t.Run("with a mouse", func(t *testing.T) {
		t.Parallel()
		w := inHand(t, onADesk)
		const open = `document.querySelector("#inspect").checkVisibility()`
		w.Click(w.Middle(`[data-task="plan/part"] .shape`))
		w.Wait(open)
		w.inspects("plan/part")
		w.Wait(`document.querySelector("body > aside").getAnimations().length === 0`)
		w.Click(w.Middle(`[data-panel="close"]`))
		w.Wait(`!` + open)
		w.selectsNothing("a click")
	})
	t.Run("with a finger", func(t *testing.T) {
		t.Parallel()
		w := inHand(t, onAPhone)
		w.Tap(w.Middle(`[data-task="plan/part"] .shape`))
		w.inspects("plan/part")
	})
}

// fits checks that nobody has to move the page sideways to read it.
func (w watched) fits(page string) {
	w.t.Helper()
	if wide := browser.Eval[int](w.Tab, `document.documentElement.scrollWidth - innerWidth`); wide > 0 {
		w.t.Errorf("%s is %d pixels wider than its screen", page, wide)
	}
}

func TestEveryPageFitsItsScreen(t *testing.T) {
	t.Parallel()
	for name, screen := range map[string]func(*browser.Tab){"desk": onADesk, "phone": onAPhone} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := inHand(t, screen)
			// The stop has a server of its own.
			tabs := browser.Eval[[]string](w.Tab, `[...document.querySelectorAll('nav a[href^="/"]')].map((a) => a.getAttribute("href"))`)
			for _, page := range append(tabs, "/overview", "/changes", "/tasks", "/views", "/trouble") {
				load(w.Tab, fmt.Sprintf(`location.assign(%q)`, page))
				w.fits(page)
			}
		})
	}
}

func TestTheOverviewLeadsToATask(t *testing.T) {
	t.Parallel()
	const link = `#unfinished a[href="/task?id=other"]`
	for name, hand := range map[string]struct {
		screen func(*browser.Tab)
		choose func(*browser.Tab, browser.Point)
	}{"desk": {onADesk, (*browser.Tab).Click}, "phone": {onAPhone, (*browser.Tab).Tap}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := inHand(t, hand.screen)
			load(w.Tab, `location.assign("/overview")`)
			browser.Eval[any](w.Tab, `document.querySelector('`+link+`').scrollIntoView({block: "center"})`)
			hand.choose(w.Tab, w.Middle(link))
			w.Arrives("/task")
			if got := w.Text("h1"); got != "other" {
				t.Errorf("it leads to %q", got)
			}
		})
	}
}
