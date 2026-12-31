//go:build integration

package pages_test

import (
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

// The map of the world fills the window, and the page under it never scrolls.

const (
	inspectorShown = `!!document.querySelector("body > aside:not(.closed)") &&
		document.querySelector("body > aside").getAnimations().length === 0`
	inspectorGone = `!!document.querySelector("body > aside.closed") && !history.state?.panel && ` + rested
	legendOpen    = `document.querySelector(".key").open`
	part          = `[data-task="plan/part"] .shape`
	// uncovered is whether what is selected is seen beside the inspector.
	uncovered = `(() => { const b = document.querySelector('` + part + `').getBoundingClientRect();
		const at = document.elementFromPoint(b.x + b.width / 2, b.y + b.height / 2);
		return !!at?.closest('[data-task="plan/part"]') })()`
	// filled is whether the map has four fifths of a window that cannot scroll.
	filled = `document.querySelector(".map").getBoundingClientRect().height >= .8 * innerHeight &&
		document.documentElement.scrollHeight <= innerHeight && document.documentElement.scrollWidth <= innerWidth`
)

func TestTheMapFillsTheWindow(t *testing.T) {
	t.Parallel()
	for name, screen := range map[string]func(*browser.Tab){
		"desk":     func(tab *browser.Tab) { tab.Resize(1280, 800) },
		"upright":  func(tab *browser.Tab) { tab.Phone(360, 640) },
		"sideways": func(tab *browser.Tab) { tab.Phone(640, 360) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := inHand(t, screen)
			desk := name == "desk"
			choose := w.Tap
			if desk {
				choose = w.Click
			}
			w.Wait(filled)
			w.seesWhatRuns()

			// A drag at the whole map gives, and comes back.
			at := w.Middle(".viewport")
			drag := func(to browser.Point) {
				if desk {
					w.Drag(at.X, at.Y, to.X, to.Y)
				} else {
					w.Swipe(at, to)
				}
			}
			w.keepsPage("a drag of the whole map", func() { drag(at.By(60, 60)) })
			w.Wait(allShown + ` && document.querySelector(".canvas").style.translate === ""`)

			w.keepsPage("zooming", func() {
				if desk {
					w.Wheel(at, -100)
				} else {
					w.Pinch(at, 60, 150)
				}
				w.Wait(lookedAt)
			})
			before := browser.Eval[string](w.Tab, placed)
			w.keepsPage("a drag of a closer map", func() {
				drag(at.By(-60, -40))
				w.Wait(placed + ` !== ` + "`" + before + "`")
			})
			w.selectsNothing("a drag")
			choose(w.Middle("[data-everything]"))
			w.Wait(allShown)

			// Each way of closing the inspector leaves nothing selected.
			open := func() {
				choose(w.Middle(part))
				w.Wait(inspectorShown)
				w.inspects("plan/part")
				w.Wait(uncovered)
				w.Wait(`document.activeElement.dataset.panel === "close" && history.state?.panel`)
			}
			closed := func() {
				w.Wait(inspectorGone + ` && !document.querySelector(".point.chosen")`)
			}
			open()
			choose(w.Middle(`[data-panel="close"]`))
			closed()
			open()
			w.Press("\u001b")
			closed()
			open()
			browser.Eval[any](w.Tab, `history.back()`)
			closed()
			if !desk {
				open()
				head := w.Middle("body > aside h2")
				w.Swipe(head, head.By(0, 100))
				closed()
			}

			// Only one panel is open at a time.
			choose(w.Middle(".key summary"))
			w.Wait(legendOpen + ` && history.state?.panel`)
			w.Press("\u001b")
			w.Wait(`!` + legendOpen + ` && !history.state?.panel`)
			open()
			choose(w.Middle(`[popovertarget="menu"]`))
			w.Wait(`document.getElementById("menu").matches(":popover-open") && !!document.querySelector("body > aside.closed")`)
			w.fits("the menu")
		})
	}
}

func TestAnOpenInspectorScrollsAloneAndOutlastsAReading(t *testing.T) {
	t.Parallel()
	w := inHand(t, func(tab *browser.Tab) { tab.Resize(1280, 300) })
	w.Click(w.Middle(part))
	w.Wait(inspectorShown)
	// Its text can be selected, and a new reading leaves it alone.
	browser.Eval[any](w.Tab, `(() => {
		getSelection().selectAllChildren(document.querySelector("#inspect h3"));
		window.kept = document.querySelector("#inspect h3");
	})()`)
	w.Wait(rested)
	before := browser.Eval[string](w.Tab, placed)
	w.keepsPage("a turn of the wheel over the inspector", func() {
		w.Wheel(w.Middle("body > aside"), 100)
		w.Wait(`document.querySelector("body > aside").scrollTop > 0`)
	})
	if after := browser.Eval[string](w.Tab, placed); after != before {
		t.Errorf("the map behind the inspector moved from %s to %s", before, after)
	}
	browser.Eval[any](w.Tab, `(window.read = performance.now(), true)`)
	w.Wait(`performance.getEntriesByType("resource").filter((r) => r.initiatorType === "fetch" && r.startTime > read).length > 1`)
	w.Wait(inspectorShown + ` && kept.isConnected && getSelection().toString() === "plan/part" &&
		document.querySelector("body > aside").scrollTop > 0`)
}

func TestTheBarSaysHowThingsAre(t *testing.T) {
	t.Parallel()
	s := asked(t)
	s.submit(nil, "job", tt.Look("rail"))
	lease := s.claim("ann")
	s.expect("/world", http.StatusOK, `class="short" href="/overview"`, "1 running")
	s.submit(nil, "a", tt.Review("draft"))
	s.expect("/world", http.StatusOK, `class="short" href="/for-you"`, "1 running, 1 waits for you")
	s.submit(nil, "b", tt.Review("draft"))
	s.expect("/world", http.StatusOK, "1 running, 2 wait for you")

	w := watch(t, s.URL+"/world")
	w.Wait(`document.querySelector("header .now").innerText === "1 running, 2 wait for you"`)

	// What failed comes first.
	s.finish(&taskv1.FinishRequest{Lease: lease, Result: &taskv1.FinishRequest_Failure{Failure: &taskv1.Failure{
		Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "No rail.",
	}}})
	w.Wait(`document.querySelector("header .now").getAttribute("href") === "/task?id=job" &&
		document.querySelector("header .now").innerText === "0 running, 1 failed, 2 wait for you"`)
}

// writtenInTheBox is whether the box holds this text, has the focus with the
// cursor at its end, and is seen: as a panel, or else in the header.
func writtenInTheBox(text string, panel bool) string {
	return fmt.Sprintf(`(() => { const form = document.getElementById("request"), box = form.querySelector("textarea");
		const at = box.getBoundingClientRect();
		return box.value === %q && document.activeElement === box &&
			box.selectionStart === box.value.length && box.selectionEnd === box.value.length &&
			form.matches(":popover-open") === %t && !!form.closest("header") && at.top >= 0 && at.bottom <= innerHeight &&
			document.elementFromPoint(at.x + at.width / 2, at.y + at.height / 2) === box })()`, text, panel)
}

func TestTheBoxStaysUnderTheHandsThatWriteInIt(t *testing.T) {
	builtFrom(t)
	world, broken := &clocked{}, &atomic.Bool{}
	world.set(noon)
	w := served(t, world, broken)
	w.Resize(1280, 800)
	w.Wait(`!!document.querySelector(".nothing") && !document.documentElement.classList.contains("mapped")`)
	entries := browser.Eval[int](w.Tab, `history.length`)

	w.Click(w.Middle("#request textarea"))
	w.Press("Half a wo")
	w.Wait(writtenInTheBox("Half a wo", false))

	world.set(noon, running("job"))
	w.Wait(`document.documentElement.classList.contains("mapped") && history.state?.panel && ` +
		writtenInTheBox("Half a wo", true))
	w.Press("rd")
	w.Wait(writtenInTheBox("Half a word", true))

	world.set(noon.Add(time.Hour), done("job", 0))
	w.Wait(`!document.documentElement.classList.contains("mapped") && !history.state?.panel && ` +
		writtenInTheBox("Half a word", false))
	w.Press(", and on")
	w.Wait(writtenInTheBox("Half a word, and on", false))
	// The one entry of the panel was made once.
	if now := browser.Eval[int](w.Tab, `history.length`); now != entries+1 {
		t.Errorf("the history has %d entries, want %d", now, entries+1)
	}
}

func TestAMapThatGoesLeavesNoPanelBehind(t *testing.T) {
	t.Parallel()
	world, broken := &clocked{}, &atomic.Bool{}
	world.set(noon, running("job"))
	w := served(t, world, broken)
	w.Resize(1280, 800)
	const words = `!history.state?.panel && !document.querySelector("body > aside") && !!document.querySelector(".nothing")`

	// The keyboard in the inspector goes to the words that nothing runs.
	w.Wait(`!!document.querySelector('.point.placed[data-task="job"]') && ` + rested)
	w.Click(w.Middle(`[data-task="job"] .shape`))
	w.Wait(inspectorShown + ` && document.activeElement.dataset.panel === "close"`)
	world.set(noon.Add(time.Hour), done("job", 0))
	w.Wait(words + ` && document.activeElement.matches(".nothing")`)

	// A legend that was open is closed when the next map comes. The address still
	// names the first task, so the scheduler goes on having it, as a real one does.
	world.set(noon.Add(time.Hour), done("job", 0), running("more"))
	w.Wait(`!!document.querySelector('.point.placed[data-task="more"]') && ` + rested)
	w.Click(w.Middle(".key summary"))
	w.Wait(legendOpen + ` && history.state?.panel`)
	world.set(noon.Add(2*time.Hour), done("job", 0), done("more", -time.Hour))
	w.Wait(words)
	world.set(noon.Add(3*time.Hour), done("job", 0), done("more", -time.Hour), running("third"))
	w.Wait(`!!document.querySelector('.point.placed[data-task="third"]') && !` + legendOpen + ` && !history.state?.panel`)
}
