//go:build integration

package pages_test

import (
	"testing"
	"time"

	"github.com/davecarr1024/denden/internal/testkit/browser"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

func TestEachRunningStepHasItsOwnLineOnAPhone(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	for _, id := range []string{"one", "two", "three"} {
		s.submit(nil, id, tt.Look(id))
		s.claim("ann")
	}
	tab := browser.Open(t, s.URL+"/execution")
	tab.Phone(390, 844)
	const line = `#outside details[data-fold="now two 1"]`
	tab.Wait(`(() => { const all = [...document.querySelectorAll("#outside details")];
		return all.length === 3 && all.every((d) => !d.open && d.querySelector("summary").innerText.startsWith("ann: ")) })()`)
	reach(tab, tab.Tap, line+" summary")
	// The line opens to its own step alone.
	const alone = `(() => { const open = [...document.querySelectorAll("#outside details[open]")];
		return open.length === 1 && open[0].dataset.fold === "now two 1" &&
			open[0].querySelectorAll('a[href^="/task?"]').length === 1 && !!open[0].querySelector('a[href="/task?id=two"]') &&
			document.documentElement.scrollWidth <= innerWidth })()`
	tab.Wait(alone)

	s.submit(nil, "other", tt.Look("other"))
	s.claim("bob")
	tab.Wait(`!!document.querySelector('#outside details[data-fold="now other 1"]') && ` + alone)
}

func TestWhatIsOpenedOnExecutionStaysOpen(t *testing.T) {
	t.Parallel()
	for name, hand := range hands {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newSite(t, time.Hour)
			s.submit(nil, "plan", tt.Look("rail"))
			s.claim("ann")
			tab := browser.Open(t, s.URL+"/execution")
			hand.screen(tab)
			choose := func(selector string) {
				t.Helper()
				reach(tab, func(at browser.Point) { hand.choose(tab, at) }, selector)
			}
			const line = `#outside details[data-fold="now plan 1"]`
			// The tables are folded, and the way to Tasks is not.
			tab.Wait(`!!document.querySelector('` + line + `') && !document.querySelector('` + line + `').open &&
				!document.querySelector("#input details").open && !document.querySelector("#timeline details").open &&
				document.querySelector('main a[href="/tasks"]').checkVisibility()`)
			choose(line + " summary")
			tab.Wait(`(() => { const d = document.querySelector('` + line + `');
				return d.open && d.innerText.includes("attempt 1") && d.innerText.includes("pen v2") &&
					!!d.querySelector('a[href="/task?id=plan"]') })()`)
			choose("#input summary")
			choose("#timeline summary")
			// On a phone each row is a block, and nothing scrolls sideways.
			display := "table-cell"
			if name == "phone" {
				display = "block"
			}
			tab.Wait(`["#workers td", "#runs td"].every((cell) => getComputedStyle(document.querySelector(cell)).display === "` + display + `") &&
				document.documentElement.scrollWidth <= innerWidth`)

			s.submit(nil, "other", tt.Look("sea"))
			s.claim("bob")
			tab.Wait(`!!document.querySelector('#outside details[data-fold="now other 1"]') &&
				document.querySelector('` + line + `').open && !document.querySelector('#outside details[data-fold="now other 1"]').open &&
				document.querySelector("#input details").open && document.querySelector("#timeline details").open`)
			choose(line + ` a[href="/world?id=plan"]`)
			tab.Arrives("/world")
		})
	}
}
