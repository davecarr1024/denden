//go:build integration

package pages_test

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
)

func TestAPhoneShowsWhyNothingRunsUntilARequestBegins(t *testing.T) {
	t.Parallel()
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
		return lines.length === 4 && scrollY === 0 && lines.every((line) => {
			const at = line.getBoundingClientRect();
			return at.height > 0 && at.left >= 0 && at.right <= innerWidth && at.bottom <= innerHeight;
		});
	})()`)

	world.set(noon.Add(time.Second), ended, running("new"))
	w.Wait(`!!document.querySelector('.point.placed[data-task="new"]') && !document.querySelector(".nothing")`)
}
