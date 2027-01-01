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

// factsTime and factsDate are JavaScript for the time and the day at which the
// facts on the page were asked for, as the reader's clock shows them.
const (
	factsTime = `new Date(current).toLocaleTimeString([], {hour: "numeric", minute: "2-digit"})`
	factsDate = `new Date(current).toLocaleDateString()`
)

// aDayPasses moves the page's clock on, so that its facts are from yesterday.
const aDayPasses = `(() => { const now = Date.now; Date.now = () => now() + 24 * 3600e3 })()`

// followNav opens a page, and from there follows a link of the navigation as a
// reader of that screen does: on a phone it is in the menu. It returns the tab
// and the width of its screen.
func followNav(t *testing.T, url, path string, screen func(*browser.Tab), press func(watched, string)) (*browser.Tab, int) {
	t.Helper()
	w := watched{browser.Open(t, url), t}
	screen(w.Tab)
	width := 1440
	if browser.Eval[bool](w.Tab, `document.querySelector('`+menuButton+`').checkVisibility()`) {
		width = 390
		press(w, menuButton)
		w.Wait(menuOpen)
	}
	press(w, fmt.Sprintf(`nav [href=%q]`, path))
	w.Arrives(path)
	return w.Tab, width
}

func TestOldFactsNameTheirTime(t *testing.T) {
	t.Parallel()
	onBothScreens(t, func(t *testing.T, screen func(*browser.Tab), press func(watched, string)) {
		s := newSite(t, time.Hour)
		tab, width := followNav(t, s.URL+"/overview", "/execution", screen, press)
		const line = `document.getElementById("old").innerText`
		const fresh = `!document.body.classList.contains("old") && ` + line + ` === ""`
		tab.Wait(fresh)

		s.broken.Store(true)
		tab.Wait(line + " === `These facts are old: they are from ${" + factsTime + "}.`")

		// A day later, the same facts are from yesterday.
		browser.Eval[any](tab, aDayPasses)
		tab.Wait(line + `.startsWith("These facts are old: they are from ") && ` +
			line + `.includes(` + factsDate + `) && ` + line + `.includes(` + factsTime + `)`)
		if !browser.Eval[bool](tab, fmt.Sprintf(`document.getElementById("old").checkVisibility() && document.documentElement.scrollWidth <= %d`, width)) {
			t.Error("the line is not seen, or widens the page")
		}

		s.broken.Store(false)
		tab.Wait(fresh)
	})
}

func TestTheWorldNamesTheTimeOfOldFacts(t *testing.T) {
	t.Parallel()
	onBothScreens(t, func(t *testing.T, screen func(*browser.Tab), press func(watched, string)) {
		// Something failed and two wait, so that the counts are long.
		s := asked(t, "a", "b")
		s.submit(nil, "job", tt.Look("rail"))
		s.finish(&taskv1.FinishRequest{Lease: s.claim("ann"), Result: &taskv1.FinishRequest_Failure{Failure: &taskv1.Failure{
			Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "No rail.",
		}}})
		tab, width := followNav(t, s.URL+"/overview", "/world", screen, press)
		const sentence = `document.querySelector(".glance .stale").textContent`
		const short = `document.querySelector("header .now .stale")?.textContent`
		const unnamed = sentence + ` === "These facts are old: how things are now is not known." && ` + short + ` === "Old facts: "`
		// The whole of a part stands inside the line of the bar, and none of it is
		// cut off, neither by the line nor by what holds the part.
		seen := func(part string) string {
			return fmt.Sprintf(`(() => { const bar = document.querySelector("header .now"), box = bar.getBoundingClientRect();
				const node = bar.querySelector(%q), holder = node.closest(".stale, .how"), parts = [...node.getClientRects()];
				return bar.checkVisibility() && holder.scrollHeight <= holder.clientHeight + 1 && parts.length > 0 &&
					parts.every((p) => p.left >= box.left - 1 && p.right <= box.right + 1 &&
						p.top >= box.top - 1 && p.bottom <= box.bottom + 1) })()`, part)
		}
		timeSeen, countsSeen := seen("[data-since]"), seen(".how")
		const counts = `document.querySelector("header .now .how")?.textContent === "0 running, 1 failed, 2 wait for you"`
		tab.Wait(counts)
		tab.Wait(`!document.body.classList.contains("old") && ` + unnamed)

		s.broken.Store(true)
		tab.Wait(sentence + " === `These facts are old, from ${" + factsTime + "}: how things are now is not known.` && " +
			short + " === `Old facts, from ${" + factsTime + "}: `")
		tab.Wait(timeSeen + " && " + countsSeen)

		// With the date it is longer. It is still seen, and so are the counts.
		browser.Eval[any](tab, aDayPasses)
		tab.Wait(short + `.includes(` + factsDate + `) && ` + short + `.includes(` + factsTime + `)`)
		tab.Wait(timeSeen + " && " + countsSeen + " && " + counts)
		if !browser.Eval[bool](tab, fmt.Sprintf(`document.documentElement.scrollWidth <= %d`, width)) {
			t.Error("the time widens the page")
		}

		s.broken.Store(false)
		tab.Wait(`!document.body.classList.contains("old") && ` + unnamed)
	})
}
