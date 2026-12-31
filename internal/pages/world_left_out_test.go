//go:build integration

package pages_test

import (
	"fmt"
	"testing"
	"time"

	driftv1 "github.com/davecarr1024/denden/gen/denden/drift/v1"
	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

// manyRefs names the first versions of as many items.
func manyRefs(count int) []*knowledgev1.Ref {
	refs := make([]*knowledgev1.Ref, count)
	for i := range refs {
		refs[i] = &knowledgev1.Ref{Item: fmt.Sprintf("facts/item-%d", i), Version: 1}
	}
	return refs
}

func TestTheWorldDrawsOnlySoMuchKnowledgeInEachRequest(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	const (
		remember = "denden.drift.v1.DriftService.Remember"
		report   = "denden.drift.v1.DriftService.WriteReport"
	)
	given := func(count int) tt.Work {
		return tt.Any(report, &driftv1.WriteReportRequest{Evidence: &driftv1.Remembered{Refs: manyRefs(count)}})
	}
	s.submit(nil, "fits", given(20))
	s.submit(nil, "given", given(23))
	s.submit(nil, "stored", tt.Any(remember, &driftv1.RememberRequest{}))
	s.gives(s.takeUnder("ann", remember), &driftv1.Remembered{Refs: manyRefs(21)})
	// The two that were given knowledge are at work, and the third has just ended.
	s.takeUnder("bob", report)
	s.takeUnder("cat", report)
	w := watch(t, s.URL+"/world")
	// What has ended is drawn only where there is room left for it.
	w.Resize(1440, 1800)

	// Each request has its own limit, and no line leads to what is not drawn.
	for root, leftOut := range map[string]string{
		"fits":   "",
		"given":  "3 knowledge versions not drawn",
		"stored": "1 knowledge version not drawn",
	} {
		region := fmt.Sprintf(`.region.placed[data-root="%s"]`, root)
		w.Wait(fmt.Sprintf(`document.querySelectorAll('%s .point.known.placed').length === 20`, region))
		w.Wait(fmt.Sprintf(`(document.querySelector('%s .left-out')?.textContent ?? "") === %q`, region, leftOut))
		// A long name, the counts and the note stand above the shapes.
		w.Wait(fmt.Sprintf(`(() => {
			const region = document.querySelector('%s');
			const above = region.querySelector("h2").getBoundingClientRect().bottom;
			return %s && (!region.classList.contains("long") ||
				[...region.querySelectorAll(".shape")].every((n) => n.getBoundingClientRect().top >= above - 2));
		})()`, region, rested))
	}
	w.Wait(`document.querySelectorAll(".wires a.given").length === 40 && document.querySelectorAll(".wires a.stored").length === 20`)
}

func TestTheWorldPulsesNoOldLineOfKnowledgeThatItComesToDraw(t *testing.T) {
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
	last := `.point.known.placed[data-task="known:plan:facts/item-20@1"]`
	w.Wait(fmt.Sprintf(`document.querySelectorAll(".wires a.given").length === 20 && !document.querySelector('%s')`, last))

	// The earlier task stores what the later one was given all along.
	s.gives(remembering, &driftv1.Remembered{Refs: refs[20:]})
	w.Wait(fmt.Sprintf(`!!document.querySelector('%s') && !!document.querySelector(".wires a.stored")`, last))
	w.Wait(`!!document.querySelector('.wires a.given[href="#given:known:plan:facts/item-20@1:plan/report"]')`)
	w.expectPulses("stored:plan/remember:known:plan:facts/item-20@1")
}
