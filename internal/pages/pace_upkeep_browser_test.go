//go:build integration

package pages_test

import (
	"fmt"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

func TestAPhoneSeesADayFullOfUpkeepWhole(t *testing.T) {
	t.Parallel()
	h := holding{}
	h.since("ask", 3*time.Hour, true)
	for i := range 250 {
		h.upkept(fmt.Sprintf("upkeep-%d", i), time.Duration(i)*5*time.Minute)
	}
	h.over("long", 40*time.Hour, 30*time.Hour)
	server := httptest.NewServer(pages.Handler(around(limitingOf(&h)), "denden", "", (&servertest.Logs{}).Logger()))
	t.Cleanup(server.Close)

	tab := browser.Open(t, server.URL+"/bootstrap")
	tab.Phone(390, 844)
	tab.Wait(`(() => {
		const lost = document.querySelector("#pace .lost");
		return !!lost && lost.textContent.includes("you: 3 h 0 min in 1 request") &&
			!lost.textContent.includes("read yet") &&
			document.documentElement.scrollWidth <= innerWidth;
	})()`)
	reach(tab, tab.Tap, `#pace .advice a[href="/for-you"]`)
	tab.Arrives("/for-you")
}
