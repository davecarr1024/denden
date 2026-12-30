//go:build integration

package pages_test

import (
	"net/http/httptest"
	"testing"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

func TestATapOnALineOfWhatHappensShowsItsRow(t *testing.T) {
	t.Parallel()
	scheduler := present{open: []*taskv1.Task{asking(t, "runs", "Add a bell", taskv1.State_STATE_HANDED_OFF)}}
	server := httptest.NewServer(pages.Handler(around(scheduler), "denden", "", (&servertest.Logs{}).Logger()))
	t.Cleanup(server.Close)
	tab := browser.Open(t, server.URL+"/changes")
	tab.Phone(360, 640)

	const line = `#happening a[href="#change-runs"]`
	tab.Wait(`!!document.querySelector('` + line + `')`)
	browser.Eval[bool](tab, `(document.querySelector('`+line+`').scrollIntoView({block: "center"}), true)`)
	tab.Tap(tab.Middle(line))
	tab.Wait(`(() => { const row = document.getElementById("change-runs").getBoundingClientRect();
		return location.hash === "#change-runs" && row.top < innerHeight && row.bottom > 0 })()`)
}
