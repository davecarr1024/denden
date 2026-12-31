//go:build integration

package pages_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/davecarr1024/denden/internal/testkit/browser"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

// crossing is JavaScript for the lines of names of requests that are not wholly
// within their outlines.
const crossing = `(() => {
	const canvas = document.querySelector(".canvas").getBoundingClientRect();
	const drawn = ` + scale + `;
	return [...document.querySelectorAll(".region:not(.alone, .beyond) h2:not(.unnamed) a")].flatMap((name) => {
		const root = name.closest(".region").dataset.root;
		const outline = [...document.querySelectorAll(".outlines path")].find((p) => p.dataset.of === root);
		const text = document.createRange();
		text.selectNodeContents(name.firstChild);
		return [...text.getClientRects()].filter((b) =>
			[[b.left, b.top], [b.right, b.top], [b.left, b.bottom], [b.right, b.bottom]].some(([x, y]) =>
				!outline.isPointInFill(new DOMPoint((x - canvas.left) / drawn, (y - canvas.top) / drawn))))
			.map(() => root + ": " + name.firstChild.textContent);
	});
})()`

// titlesStayInside checks that no line of a name crosses an outline.
func (w watched) titlesStayInside(screen string) {
	w.t.Helper()
	if got := browser.Eval[[]string](w.Tab, crossing); len(got) > 0 {
		w.t.Errorf("on the %s, these lines cross their outline: %q", screen, got)
	}
}

var screens = map[string][2]int64{"desk": {1440, 900}, "phone": {360, 640}}

func TestNoTitleCrossesTheOutlineOfItsCell(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	// 20, 60 and 80 characters.
	titles := []string{
		"Tune the harbor bell",
		"Tune the harbor bell, and write down how loud it is at night",
		"Tune the harbor bell, and write down how loud it is at night and at dawn as well",
	}
	for i, title := range titles {
		s.change(fmt.Sprint("small-", i), title)
		plan := s.change(fmt.Sprint("large-", i), title)
		for j := range 5 {
			s.submit(plan, fmt.Sprint("part-", j), tt.Draft(fmt.Sprint(i, "-", j)))
		}
	}
	for screen, size := range screens {
		w := watch(t, s.URL+"/world")
		w.Resize(size[0], size[1])
		w.Wait(fmt.Sprintf(`document.querySelectorAll(".point.placed").length === 21 && document.querySelector(".canvas").clientWidth <= %d && %s`, size[0], rested))
		w.titlesStayInside(screen)
	}
}

func TestAFewRequestsShowTheirTitlesAndWhatRuns(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	s.submit(nil, "done", tt.Draft("done"))
	s.returns(s.take("ann"), "done")
	for i, title := range []string{"Tune the harbor bell", "Paint the lighthouse", "Count the gray seals"} {
		plan := s.change(fmt.Sprint("work-", i), title)
		parts := 1
		if i == 0 {
			parts = 2
		}
		for j := range parts {
			s.submit(plan, fmt.Sprint("part-", j), tt.Draft(fmt.Sprint(i, "-", j)))
		}
	}
	// Each screen has a tab, and so a time to wait, of its own.
	for screen, size := range screens {
		t.Run(screen, func(t *testing.T) {
			t.Parallel()
			w := watch(t, s.URL+"/world")
			w.Resize(size[0], size[1])
			// The one that has ended leaves after a minute, which a busy machine may take.
			w.Wait(fmt.Sprintf(`document.querySelectorAll(".point.placed").length >= 7 && document.querySelector(".canvas").clientWidth <= %d && %s`, size[0], rested))
			w.titlesStayInside(screen)
			w.Wait(`[...document.querySelectorAll(".point.lit strong")].length === 3 &&
				[...document.querySelectorAll(".point.lit strong")].every((n) => n.getBoundingClientRect().width > 1)`)
			// What has ended and had no room is not drawn at all.
			if got := browser.Eval[int](w.Tab, `(() => {
				const v = document.querySelector(".viewport").getBoundingClientRect();
				return [...document.querySelectorAll(".outlines path, .region:not(.beyond) .point .shape")].filter((n) => {
					const b = n.getBoundingClientRect();
					return b.left < v.left - 1 || b.right > v.right + 1 || b.top < v.top - 1 || b.bottom > v.bottom + 1;
				}).length;
			})()`); got != 0 {
				t.Errorf("on the %s, %d things are outside the window", screen, got)
			}
		})
	}
}

func TestTheCountOfWhatIsNotDrawnCoversNothing(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	// More have ended than a phone has room for.
	for i := range 10 {
		s.submit(nil, fmt.Sprint("done-", i), tt.Draft(fmt.Sprint("done", i)))
		s.returns(s.take("ann"), "done")
	}
	s.submit(nil, "job", tt.Draft("job"))
	s.take("bob")
	w := watch(t, s.URL+"/world")
	// A low window, so that some of them surely have no room.
	w.Resize(360, 420)
	w.Wait(`document.querySelector(".canvas").clientWidth <= 360 && ` + rested + ` && (() => {
		const count = document.querySelector(".unshown");
		if (!count?.textContent.endsWith("not drawn")) return false;
		const a = count.getBoundingClientRect();
		return a.height > 0 && a.left >= 0 && a.right <= innerWidth && a.bottom <= innerHeight &&
			[...document.querySelectorAll(".key summary, .region:not(.beyond) h2")].every((n) => {
				const b = n.getBoundingClientRect();
				return a.right <= b.left || b.right <= a.left || a.bottom <= b.top || b.bottom <= a.top;
			});
	})()`)
	// A closer map may reach to where the count stands.
	w.Wheel(w.Middle(".viewport"), -100)
	w.Wait(lookedAt + ` && getComputedStyle(document.querySelector(".unshown")).visibility === "hidden"`)
}
