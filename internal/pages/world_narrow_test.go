//go:build integration

package pages_test

import (
	"fmt"
	"testing"
	"time"

	driftv1 "github.com/davecarr1024/denden/gen/denden/drift/v1"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

func TestTheWorldDoesNotCutOffWhatIsLeftOutOfANarrowRequest(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	s.submit(nil, "plan", tt.Any("denden.drift.v1.DriftService.WriteReport",
		&driftv1.WriteReportRequest{Evidence: &driftv1.Remembered{Refs: manyRefs(21)}}))
	s.takeUnder("ann", "denden.drift.v1.DriftService.WriteReport")
	w := watch(t, s.URL+"/world")
	// The name of a request is as wide as the cells that it stands over, which
	// may be only one.
	w.Wait(`(() => {
		const name = document.querySelector(".region.placed h2");
		if (!name) return false;
		name.style.maxWidth = "60px";
		const note = name.querySelector(".left-out");
		return getComputedStyle(name).overflowX === "visible" && note.scrollWidth <= note.clientWidth &&
			note.getBoundingClientRect().right > name.getBoundingClientRect().right;
	})()`)
}

func TestTheWorldGivesThePlaceOfWhatFallsOutToWhatComesIn(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	const (
		check    = "denden.drift.v1.DriftService.CheckDrift"
		remember = "denden.drift.v1.DriftService.Remember"
		report   = "denden.drift.v1.DriftService.WriteReport"
	)
	s.submit(nil, "plan", tt.Any(check, &driftv1.CheckDriftRequest{}))
	plan := s.takeUnder("ann", check)
	s.submit(plan, "remember", tt.Any(remember, &driftv1.RememberRequest{}))
	refs := manyRefs(21)
	s.submit(plan, "report", tt.Any(report, &driftv1.WriteReportRequest{Evidence: &driftv1.Remembered{Refs: refs}}))
	remembering := s.takeUnder("bob", remember)
	s.takeUnder("cat", report)
	w := watch(t, s.URL+"/world")
	w.Wait(`document.querySelectorAll(".point.known.placed").length === 20`)
	place := func(item int) string {
		return fmt.Sprintf(`(() => { const n = document.querySelector('.point.placed[data-task="known:plan:facts/item-%d@1"]'); return n ? n.offsetLeft + "," + n.offsetTop : "" })()`, item)
	}
	const outline = `document.querySelector(".outlines path").getAttribute("d")`
	left, around := browser.Eval[string](w.Tab, place(19)), browser.Eval[string](w.Tab, outline)

	// The earlier task stores the version that was left out, so another falls out.
	s.gives(remembering, &driftv1.Remembered{Refs: refs[20:]})
	w.Wait(fmt.Sprintf(`%s === %q && %s === ""`, place(20), left, place(19)))
	if got := browser.Eval[string](w.Tab, outline); got != around {
		t.Errorf("the request changed its outline from %s to %s", around, got)
	}
}
