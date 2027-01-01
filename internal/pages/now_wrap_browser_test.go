//go:build integration

package pages_test

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/testkit/browser"
)

func TestALongTitleWrapsInWhatIsHappeningNow(t *testing.T) {
	t.Parallel()
	title := strings.Repeat("W", 60)
	f := newFiltering()
	f.proposing(t, "open", title, checking())
	f.over(&taskv1.Task{
		Id: "ended", Contract: propose.Propose.Name, State: taskv1.State_STATE_CANCELLED,
		Input: packed(t, &proposalv1.ProposeRequest{Wish: title}),
	}, time.Hour)
	server := httptest.NewServer(pages.Handler(around(f), "denden", "", nil))
	t.Cleanup(server.Close)

	for screen, width := range map[string]int64{"phone": 390, "desktop": 1440} {
		t.Run(screen, func(t *testing.T) {
			tab := browser.Open(t, server.URL+"/changes")
			press := tab.Click
			if screen == "phone" {
				tab.Phone(width, 844)
				press = tab.Tap
			} else {
				tab.Resize(width, 900)
			}
			reach(tab, press, `main a[href="/bootstrap"]`)
			tab.Arrives("/bootstrap")
			reach(tab, press, `#now > details > summary`)
			tab.Wait(fmt.Sprintf(`["#now-open li", "#now-ended li"].every((selector) => {
				const line = document.querySelector(selector);
				return !!line && line.checkVisibility() && line.textContent.includes(%q) &&
					line.scrollWidth <= line.clientWidth;
			}) && document.documentElement.scrollWidth <= %d`, title[:40], width))
		})
	}
}
