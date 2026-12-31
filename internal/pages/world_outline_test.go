//go:build integration

package pages_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/davecarr1024/denden/internal/testkit/browser"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

// A request with more named tasks than a phone is wide enough to hold in a round
// cluster still holds them all, and an ended one is named or counted.
func TestTheWorldHoldsAndNamesWhatIsInACrowdedPhone(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	s.submit(nil, "done", tt.Draft("done"))
	s.returns(s.take("ann"), "done")
	s.submit(nil, "plan", tt.Draft("plan"))
	plan := s.take("ann")
	for i := range 35 {
		s.submit(plan, fmt.Sprintf("part-%d", i), tt.Draft(fmt.Sprint(i)))
		s.take("bob")
	}
	w := watch(t, s.URL+"/world")
	w.Resize(390, 800)
	w.Wait(`document.querySelector(".canvas").dataset.size === "3" && document.querySelector(".canvas").clientWidth < 390 && ` + rested)

	// How many shapes have a corner outside the outline of their request. A
	// request that is not drawn has no outline.
	const loose = `(() => {
		const canvas = document.querySelector(".canvas").getBoundingClientRect();
		const drawn = ` + scale + `;
		return [...document.querySelectorAll(".region:not(.beyond) .point .shape")].filter((n) => {
			const root = n.closest(".region").dataset.root;
			const outline = [...document.querySelectorAll(".outlines path")].find((p) => p.dataset.of === root);
			const b = n.getBoundingClientRect();
			return [[b.left, b.top], [b.right, b.top], [b.left, b.bottom], [b.right, b.bottom]].some(([x, y]) =>
				!outline.isPointInFill(new DOMPoint((x - canvas.left) / drawn, (y - canvas.top) / drawn)));
		}).length;
	})()`
	if got := browser.Eval[int](w.Tab, loose); got != 0 {
		t.Errorf("%d shapes are not within their request", got)
	}
	// The ended one takes only room that is left, and is else counted.
	w.Wait(`document.querySelector('.region[data-root="done"] h2').getBoundingClientRect().width > 1 ||
		document.querySelector(".unshown").textContent === "1 ended request not drawn"`)
}
