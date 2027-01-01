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

	tab := browser.Open(t, server.URL+"/bootstrap")
	tab.Phone(390, 844)
	reach(tab, tab.Tap, `#now > details > summary`)
	// Both lists show the title, and neither it nor the page is wider than its room.
	tab.Wait(fmt.Sprintf(`["#now-open li", "#now-ended li"].every((selector) => {
			const line = document.querySelector(selector);
			return !!line && line.checkVisibility() && line.textContent.includes(%q) &&
				line.scrollWidth <= line.clientWidth;
		}) && document.documentElement.scrollWidth <= 390`, title[:40]))
}
