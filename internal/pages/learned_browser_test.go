//go:build integration

package pages_test

import (
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/davecarr1024/denden/internal/testkit/browser"
)

func TestWhatWasLearnedOpensInPlaceAndStaysOpen(t *testing.T) {
	t.Parallel()
	for name, phone := range map[string]bool{"by touch on a phone": true, "by mouse on a desktop": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var versions []past
			for i := range 3 {
				versions = append(versions, past{day: noon, files: files("AGENTS.md",
					fmt.Sprintf("## Rule\n\nStep %d with %0200d.\n", i, 0))})
			}
			a := archived(versions...)
			a.latest.Store(2)
			server := httptest.NewServer(archiveHandler(a, 0))
			t.Cleanup(server.Close)
			tab := browser.Open(t, server.URL+"/knowledge")
			if phone {
				tab.Phone(390, 844)
			} else {
				tab.Resize(1440, 900)
			}
			const (
				line   = `[data-fold="learned 2 AGENTS.md"]`
				record = `[data-fold="stored record"]`
				within = `document.documentElement.scrollWidth <= window.innerWidth`
				opened = `document.querySelector('` + line + `').open && document.querySelector('` + line + ` p').checkVisibility() &&
					document.querySelector('` + record + `').open && document.querySelector('[data-item]').checkVisibility()`
			)
			tab.Wait(`!!document.querySelector('` + line + `') && !document.querySelector('` + line + `').open &&
				!document.querySelector('` + record + `').open && ` + within)
			// The line says what is new, and in small where.
			tab.Wait(`(() => { const summary = document.querySelector('` + line + ` summary'), small = summary.querySelector("small");
				return summary.innerText.startsWith("Step 1 with") && small.checkVisibility() && small.innerText === "Changed rule, in Rule" &&
					parseFloat(getComputedStyle(small).fontSize) < parseFloat(getComputedStyle(summary).fontSize) })()`)
			for _, summary := range []string{line + " summary", record + " summary"} {
				if phone {
					browser.Eval[bool](tab, `(document.querySelector('`+summary+`').scrollIntoView({block: "center"}), true)`)
					tab.Tap(tab.Middle(summary))
				} else {
					clickOn(tab, summary)
				}
			}
			tab.Wait(opened + ` && ` + within)

			// What was opened stays open when the page is read again.
			a.latest.Store(3)
			tab.Wait(`!!document.querySelector('[data-fold="learned 3 AGENTS.md"]') &&
				!document.querySelector('[data-fold="learned 3 AGENTS.md"]').open && ` + opened + ` && ` + within)
		})
	}
}
