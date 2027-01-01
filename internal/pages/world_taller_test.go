//go:build integration

package pages_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/davecarr1024/denden/internal/testkit/browser"
)

// A phone's window gets taller and shorter by itself, as its bars slide away or
// its keyboard closes.
func TestTheRequestThatWasGoneToStaysWhenTheWindowGetsTaller(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	w := s.cites(
		"atomic-workers", "documents", "internationalization", "leases-and-late-workers",
		"how-results-are-reused", "what-holds-work-back", "stand-ins-and-real-places", "mixed-versions",
		"withdrawn-values", "lost-answers", "secrets-in-logs", "stricter-contracts", "known-traps",
		"layers-point-down", "containers", "authority", "responsibilities", "one-job-each",
		"the-contract-rule", "safety",
	)
	const (
		height = `room(document.querySelector(".viewport")).height`
		kept   = `closer() && view.scale === 1 && !!document.querySelector(".region.near")`
		named  = `[...document.querySelectorAll(".region.near .point strong")]
			.filter((name) => name.checkVisibility() && name.offsetWidth > 1).map((name) => name.closest(".point").dataset.task)`
	)
	if !browser.Eval[bool](w.Tab, kept) {
		t.Fatal("the request was not gone to on a map that is not made larger")
	}
	before := browser.Eval[int](w.Tab, height)
	steps := browser.Eval[[]string](w.Tab, named)
	if len(steps) == 0 {
		t.Fatal("no step is named")
	}
	// The last stays taller, so that the way back finds another room.
	for _, taller := range []int{3, 0, 60, 0, 60} {
		w.Phone(390, int64(844+taller))
		w.Wait(fmt.Sprintf(`%s === %d && `, height, before+taller) + rested)
		if !browser.Eval[bool](w.Tab, kept) {
			t.Fatalf("%d pixels taller, the request was left", taller)
		}
		now := browser.Eval[[]string](w.Tab, named)
		for _, step := range steps {
			if !slices.Contains(now, step) {
				t.Errorf("%d pixels taller, %s is no longer named", taller, step)
			}
		}
	}

	w.Tap(w.Middle(".everything a"))
	w.Wait(`!closer() && !document.querySelector(".region.near") && arranged.height === ` + height + ` && ` + rested)
	w.fitted()
}
