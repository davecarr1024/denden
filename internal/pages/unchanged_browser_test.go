//go:build integration

package pages_test

import (
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/testkit/browser"
)

func TestTheRequestsWithoutAChangeOpenByHandAndStayOpen(t *testing.T) {
	t.Parallel()
	for _, screen := range []string{"mouse", "finger"} {
		t.Run(screen, func(t *testing.T) {
			t.Parallel()
			book := changeBook{}
			// The line at the top of the page names the first request listed, and does
			// not wrap one long word. So that one has a short name.
			book.add(t, pastChange{id: "short", state: taskv1.State_STATE_SUCCEEDED, pull: true, asked: 2 * time.Hour, ended: 30 * time.Minute})
			book.add(t, pastChange{
				id: "a_request_with_a_long_name_that_no_phone_can_show_in_one_line", state: failedState, asked: 2 * time.Hour, ended: time.Hour,
			})
			// A lesson that arrives later makes the page read anew.
			grown := &atomic.Bool{}
			api := lessonAPI(book, lessonShelf{lessons: []keptLesson{{file: "x.go", recorded: []time.Duration{time.Hour}}}})
			api.Knowledge = growingShelf{api.Knowledge, grown}
			server := httptest.NewServer(lessonPages(api))
			t.Cleanup(server.Close)

			tab := browser.Open(t, server.URL+"/bootstrap")
			press := tab.Click
			if screen == "finger" {
				tab.Phone(390, 844)
				press = tab.Tap
			} else {
				tab.Resize(1280, 800)
			}
			const part = `document.querySelector("#unchanged details")`
			tab.Wait(`!!` + part + ` && !` + part + `.open`)
			reach(tab, press, `#unchanged summary`)
			tab.Wait(part + `.open && ` + part + `.querySelector("li").checkVisibility() && ` +
				`[...` + part + `.querySelectorAll("*")].every((n) => n.scrollWidth <= n.clientWidth || n.clientWidth === 0)`)

			grown.Store(true)
			tab.Wait(`document.querySelectorAll("#lessons li").length === 1 && ` + part + `.open`)
		})
	}
}
