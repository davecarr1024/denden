//go:build integration

package pages_test

import (
	"net/http/httptest"
	"testing"
	"time"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/testkit/browser"
)

func TestARequestWithoutAPullRequestIsOpenedByHand(t *testing.T) {
	t.Parallel()
	for _, screen := range []string{"mouse", "finger"} {
		t.Run(screen, func(t *testing.T) {
			t.Parallel()
			book := changeBook{}
			book.add(t, pastChange{id: "old", state: taskv1.State_STATE_FAILED, asked: 3 * time.Hour, ended: 2 * time.Hour})
			shelf := lessonShelf{lessons: []keptLesson{{file: "internal/x/x.go", recorded: []time.Duration{time.Hour}}}}
			server := httptest.NewServer(lessonPages(lessonAPI(book, shelf)))
			t.Cleanup(server.Close)

			tab := browser.Open(t, server.URL+"/bootstrap")
			press := tab.Click
			if screen == "finger" {
				tab.Phone(390, 844)
				press = tab.Tap
			} else {
				tab.Resize(1280, 800)
			}
			const fold = `#lessons [data-fold="trouble without"]`
			reach(tab, press, `#lessons summary`)
			tab.Wait(`document.querySelector("#lessons details").open`)
			reach(tab, press, fold+` summary`)
			tab.Wait(`document.querySelector('` + fold + `').open && document.documentElement.scrollWidth <= innerWidth`)
			reach(tab, press, fold+` a`)
			tab.Wait(`location.pathname === "/task" && location.search === "?id=old"`)
		})
	}
}
