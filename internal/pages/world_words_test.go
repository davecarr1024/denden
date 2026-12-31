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

// coveredWords is JavaScript for each title, name or word for a state that is
// seen and lies on a shape, a mark or other words.
const coveredWords = `(() => {
	const map = document.querySelector(".canvas");
	const seen = (n) => n.checkVisibility({checkOpacity: true}) && n.getBoundingClientRect().width > 2;
	const boxes = (n) => {
		if (!n.matches("h2 a")) return [n.getBoundingClientRect()];
		// Each line of a title, without what is only read aloud.
		const range = document.createRange();
		range.selectNodeContents(n.firstChild);
		return [...range.getClientRects()].filter((b) => b.width > 2);
	};
	const said = (n) => (n.closest("[data-task]")?.dataset.task ?? n.closest(".region").dataset.root) + " " + n.textContent.trim();
	const words = [...map.querySelectorAll(".point strong, .point .sign, .region h2 a, .region h2 :is(.counts, .left-out, .more)")]
		.filter(seen).flatMap((n) => boxes(n).map((box) => ({n, box})));
	// A shape leaves the edges of its square free.
	const drawn = [...map.querySelectorAll(".point .shape, .hex, .halo .tried, .halo .mark")]
		.filter(seen).map((n) => {
			const b = n.getBoundingClientRect(), free = n.matches(".shape") ? 2 : 0;
			return {n, box: new DOMRect(b.x + free, b.y + free, b.width - 2 * free, b.height - 2 * free)};
		});
	const meet = (a, b) => a.left < b.right - 1 && b.left < a.right - 1 && a.top < b.bottom - 1 && b.top < a.bottom - 1;
	const wrong = words.length ? [] : ["no words are seen"];
	words.forEach(({n, box}, i) => {
		for (const other of [...drawn, ...words.slice(i + 1)]) {
			if (other.n !== n && meet(box, other.box)) {
				wrong.push(said(n) + " lies on " + (other.n.getAttribute("class") ?? other.n.tagName) + " of " + said(other.n));
			}
		}
	});
	return wrong;
})()`

// uncovered waits for the map to rest, and checks that nothing covers its words.
func (w watched) uncovered(when string) {
	w.t.Helper()
	w.Wait(rested)
	if got := browser.Eval[[]string](w.Tab, coveredWords); len(got) > 0 {
		w.t.Errorf("%s: %q", when, got)
	}
}

func TestNothingLiesOnTheWordsOfTheWorld(t *testing.T) {
	t.Parallel()
	onBothScreens(t, func(t *testing.T, screen func(*browser.Tab), press func(watched, string)) {
		s := newSite(t, time.Hour)
		s.busy()
		signals := s.change("signals", "Turn the signals green at night")
		s.finish(&taskv1.FinishRequest{Lease: signals, Result: &taskv1.FinishRequest_Failure{Failure: &taskv1.Failure{
			Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "the signals cannot be reached",
		}}})

		w := watch(t, s.URL+"/overview")
		screen(w.Tab)
		load(w.Tab, `location.assign("/world")`)
		w.Wait(`document.querySelectorAll(".point.placed.failed").length === 1 && ` + rested)
		w.uncovered("at first")

		before := browser.Eval[int](w.Tab, `document.querySelectorAll(".point.placed").length`)
		s.submit(nil, "lamps", tt.Look("rail"))
		w.Wait(fmt.Sprintf(`document.querySelectorAll(".point.placed").length === %d && `, before+1) + rested)
		w.uncovered("after a new task")

		press(w, `.region[data-root="maps"] h2 a`)
		w.Wait(lookedAt)
		press(w, "[data-everything]")
		w.Wait(allShown)
		w.uncovered("after a request was opened and closed")
	})
}

func TestATitleOfOneLineAndOneOfThreeHaveTheirRoom(t *testing.T) {
	t.Parallel()
	onBothScreens(t, func(t *testing.T, screen func(*browser.Tab), _ func(watched, string)) {
		s := newSite(t, time.Hour)
		s.change("short", "Bells")
		s.change("long", "Keep the titles of the world view inside their cells, and let one tap open them.")

		w := watch(t, s.URL+"/overview")
		screen(w.Tab)
		load(w.Tab, `location.assign("/world")`)
		w.Wait(`document.querySelectorAll(".point.placed").length === 2 && ` + rested)
		// Neither is cut, and each takes its lines.
		w.Wait(`(() => {
			const lines = (root) => {
				const a = document.querySelector('.region[data-root="' + root + '"] h2 a');
				return a.title ? 0 : a.firstChild.textContent.split("\n").length;
			};
			return lines("short") === 1 && lines("long") === 3;
		})()`)
		w.uncovered("with titles of one line and three")
	})
}
