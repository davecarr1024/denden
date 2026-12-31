//go:build integration

package pages_test

import (
	"fmt"
	"net/http/httptest"
	"testing"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/testkit/browser"
)

// reach brings what a selector names into view and presses it.
func reach(tab *browser.Tab, press func(browser.Point), selector string) {
	browser.Eval[bool](tab, fmt.Sprintf(`(document.querySelector(%q).scrollIntoView({block: "center"}), true)`, selector))
	press(tab.Middle(selector))
}

func TestALineLeadsToItsDetails(t *testing.T) {
	t.Parallel()
	f := newFiltering()
	f.tasks = append(f.tasks, asking(t, "change", "A change", taskv1.State_STATE_READY))
	f.proposing(t, "wish", "A wish", checking())
	server := httptest.NewServer(pages.Handler(around(f), "denden", "", nil))
	t.Cleanup(server.Close)

	for _, screen := range []string{"mouse", "finger"} {
		tab := browser.Open(t, server.URL+"/bootstrap")
		press := tab.Click
		if screen == "finger" {
			tab.Phone(390, 844)
			press = tab.Tap
		} else {
			tab.Resize(1280, 800)
		}
		reach(tab, press, `#now > details > summary`)
		reach(tab, press, `#now-open a[href="#change-change"]`)
		tab.Wait(`location.hash === "#change-change" && document.querySelector("#change-change").getBoundingClientRect().top < innerHeight`)
		reach(tab, press, `#now-open a[href="/task?id=wish"]`)
		tab.Arrives("/task")
	}
}

func TestWhatComesNextOpensForItsReason(t *testing.T) {
	t.Parallel()
	knowledge := standingOf(t, nextText)
	api := around(checked{changing{tree: []*taskv1.Task{}}, knowledge})
	api.Knowledge = knowledge
	server := httptest.NewServer(pages.Handler(api, "denden", "", nil))
	t.Cleanup(server.Close)

	for _, screen := range []string{"mouse", "finger"} {
		tab := browser.Open(t, server.URL+"/bootstrap")
		press := tab.Click
		if screen == "finger" {
			tab.Phone(390, 844)
			press = tab.Tap
		} else {
			tab.Resize(1280, 800)
		}
		const shown = `document.querySelector("#next li p").checkVisibility()`
		reach(tab, press, "#next > details > summary")
		tab.Wait(`document.querySelector("#next li summary").checkVisibility()`)
		if browser.Eval[bool](tab, shown) {
			t.Errorf("%s: the reason shows before its title is pressed", screen)
		}
		reach(tab, press, "#next li summary")
		tab.Wait(shown)
	}
}
