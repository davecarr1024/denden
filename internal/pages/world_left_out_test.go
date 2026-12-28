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
	w := watch(t, s.URL+"/world")

	// Each request has its own limit, and no line leads to what is not drawn.
	for root, leftOut := range map[string]string{
		"fits":   "",
		"given":  "3 knowledge versions not drawn",
		"stored": "1 knowledge version not drawn",
	} {
		region := fmt.Sprintf(`.region.placed[data-root="%s"]`, root)
		w.Wait(fmt.Sprintf(`document.querySelectorAll('%s .point.known.placed').length === 20`, region))
		w.Wait(fmt.Sprintf(`(document.querySelector('%s .left-out')?.textContent ?? "") === %q`, region, leftOut))
	}
	w.Wait(`document.querySelectorAll(".wires a.given").length === 40 && document.querySelectorAll(".wires a.stored").length === 20`)
}
