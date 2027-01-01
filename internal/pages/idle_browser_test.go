//go:build integration

package pages_test

import (
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	"github.com/davecarr1024/denden/internal/pages"
)

func TestAPhoneShowsWhyNothingRunsUntilARequestBegins(t *testing.T) {
	builtFrom(t) // So that there is a box to point at.
	ended := endedWith(t, "job", time.Hour, "Show on the map of a phone what each request came to, and why",
		&changev1.Developed{Landing: &changev1.Landing{Commit: strings.Repeat("a", 40)}})
	world := &clocked{}
	world.set(noon, ended)
	w := served(t, world, &atomic.Bool{})
	w.Phone(390, 844)

	// What ended last, why nothing follows, what Denden chose, and how work
	// begins are all in the window, without scrolling.
	w.Wait(`(() => {
		const lines = [...document.querySelectorAll(".nothing .fresh p")];
		return lines.length === 4 && scrollY === 0 && lines.some((line) => line.innerText === "No request is open.") && lines.every((line) => {
			const at = line.getBoundingClientRect();
			return at.height > 0 && at.left >= 0 && at.right <= innerWidth && at.bottom <= innerHeight;
		});
	})()`)

	world.set(noon.Add(time.Second), ended, running("new"))
	w.Wait(`!!document.querySelector('.point.placed[data-task="new"]') && !document.querySelector(".nothing")`)
}

func TestTheLastRequestOfAnIdleWorldOpensByTouchAndByMouse(t *testing.T) {
	t.Parallel()
	world := &clocked{}
	// A short title, so that the link is on one line and its middle is on it.
	world.set(noon, endedWith(t, "job", time.Hour, "Add a map", &changev1.Developed{}))
	server := httptest.NewServer(pages.Handler(around(recorded{clocked: world}), "denden", "", nil))
	t.Cleanup(server.Close)
	const link = `.nothing .fresh a[href="/task?id=job"]`
	// The line shows once the reading is confirmed as live.
	const shown = `!!document.querySelector('` + link + `')?.checkVisibility()`

	phone := watch(t, server.URL+"/world")
	phone.Phone(390, 844)
	phone.Wait(shown)
	phone.Tap(phone.Middle(link))
	phone.Arrives("/task")

	desktop := watch(t, server.URL+"/world")
	desktop.Wait(shown)
	desktop.Click(desktop.Middle(link))
	desktop.Arrives("/task")
}
