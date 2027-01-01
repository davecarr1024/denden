//go:build integration

package pages_test

import (
	"testing"
	"time"

	"github.com/davecarr1024/denden/internal/testkit/browser"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

// factsTime and factsDate are JavaScript for the time and the day at which the
// facts on the page were asked for, as the reader's clock shows them.
const (
	factsTime = `new Date(current).toLocaleTimeString([], {hour: "numeric", minute: "2-digit"})`
	factsDate = `new Date(current).toLocaleDateString()`
)

func TestOldFactsNameTheirTime(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	tab := browser.Open(t, s.URL+"/overview")
	tab.Phone(390, 844)
	const line = `document.getElementById("old").innerText`
	const fresh = `!document.body.classList.contains("old") && ` + line + ` === ""`
	tab.Wait(fresh)

	s.broken.Store(true)
	tab.Wait(line + " === `These facts are old: they are from ${" + factsTime + "}.`")

	// A day later, the same facts are from yesterday.
	browser.Eval[any](tab, `(() => { const now = Date.now; Date.now = () => now() + 24 * 3600e3 })()`)
	tab.Wait(line + `.startsWith("These facts are old: they are from ") && ` +
		line + `.includes(` + factsDate + `) && ` + line + `.includes(` + factsTime + `)`)
	if !browser.Eval[bool](tab, `document.getElementById("old").checkVisibility() && document.documentElement.scrollWidth <= 390`) {
		t.Error("the line is not seen, or widens the page")
	}

	s.broken.Store(false)
	tab.Wait(fresh)
}

func TestTheWorldNamesTheTimeOfOldFacts(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	s.submit(nil, "job", tt.Look("rail"))
	s.claim("ann")
	tab := browser.Open(t, s.URL+"/world")
	tab.Phone(390, 844)
	const sentence = `document.querySelector(".glance .stale").textContent`
	const short = `document.querySelector("header .now .stale")?.textContent`
	const unnamed = sentence + ` === "These facts are old: how things are now is not known." && ` + short + ` === "Old facts: "`
	tab.Wait(`!document.body.classList.contains("old") && ` + unnamed)

	s.broken.Store(true)
	tab.Wait(sentence + " === `These facts are old, from ${" + factsTime + "}: how things are now is not known.` && " +
		short + " === `Old facts, from ${" + factsTime + "}: `")
	if !browser.Eval[bool](tab, `document.documentElement.scrollWidth <= 390`) {
		t.Error("the time widens the page")
	}

	s.broken.Store(false)
	tab.Wait(`!document.body.classList.contains("old") && ` + unnamed)
}
