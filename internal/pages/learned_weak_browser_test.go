//go:build integration

package pages_test

import (
	"net/http/httptest"
	"testing"

	"github.com/davecarr1024/denden/internal/testkit/browser"
)

func TestAShortSentenceReadsWholeOnAScreen(t *testing.T) {
	t.Parallel()
	for name, phone := range map[string]bool{"by touch on a phone": true, "by mouse on a desktop": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			a := archived(
				past{day: noon, files: files("AGENTS.md", "## Rule\n")},
				past{day: noon, files: files("AGENTS.md", "## Rule\n\n- **Quiet.** These are no decisions.\n")},
			)
			server := httptest.NewServer(archiveHandler(a, 0))
			t.Cleanup(server.Close)
			tab := browser.Open(t, server.URL+"/knowledge")
			const line = `[data-fold="learned 2 AGENTS.md"]`
			if phone {
				tab.Phone(390, 844)
			} else {
				tab.Resize(1440, 900)
			}
			tab.Wait(`!!document.querySelector('` + line + `') && !document.querySelector('` + line + `').open &&
				document.querySelector('` + line + ` summary').innerText.startsWith("Quiet. These are no decisions.")`)
			if phone {
				browser.Eval[bool](tab, `(document.querySelector('`+line+` summary').scrollIntoView({block: "center"}), true)`)
				tab.Tap(tab.Middle(line + " summary"))
			} else {
				clickOn(tab, line+" summary")
			}
			tab.Wait(`document.querySelector('` + line + `').open && document.querySelector('` + line + ` p').checkVisibility() &&
				document.querySelector('` + line + ` p').innerText === "Quiet. These are no decisions." &&
				document.documentElement.scrollWidth <= window.innerWidth`)
		})
	}
}
