//go:build integration

package pages_test

import (
	"fmt"
	"testing"
	"time"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

// crossing is JavaScript for each line of a title, or of what stands below it,
// that has a corner outside the outline that is drawn, and for each title that
// is neither shown in full nor said in full.
const crossing = `((titles) => {
	const map = document.querySelector(".canvas");
	const at = map.getBoundingClientRect();
	const scale = at.width / map.offsetWidth;
	return [...map.querySelectorAll(".region h2")].filter((n) => getComputedStyle(n).opacity !== "0").flatMap((name) => {
		const root = name.parentElement.dataset.root;
		const path = map.querySelector('.outlines path[data-of="' + root + '"]');
		const link = name.querySelector("a");
		const wrong = [];
		// Without the ID that a screen reader is told where two names are the same.
		const said = link.title || link.firstChild.textContent.replace(/\s+/g, " ").trim();
		if (!titles.includes(said)) wrong.push(root + " says " + said);
		for (const part of [link, ...name.querySelectorAll(".counts")]) {
			if (part.offsetWidth <= 1 || !part.firstChild) continue;
			const range = document.createRange();
			range.selectNodeContents(part.firstChild);
			for (const line of range.getClientRects()) {
				if (line.width <= 1) continue;
				const outside = [line.left, line.right].some((x) => [line.top, line.bottom].some((y) =>
					!path.isPointInFill(new DOMPoint((x - at.left) / scale, (y - at.top) / scale))));
				if (outside) wrong.push(root + " crosses its outline with " + part.textContent);
			}
		}
		return wrong;
	});
})`

// seenBeside is JavaScript for whether the shape of a task, and the name below
// it, are within the window of the map and clear of the inspector.
func seenBeside(task string) string {
	return fmt.Sprintf(`(() => {
		const frame = document.querySelector(".viewport").getBoundingClientRect();
		const aside = document.querySelector("body > aside:not(.closed)")?.getBoundingClientRect();
		const point = document.querySelector('.point[data-task="%s"]');
		return !!aside && [point.querySelector(".shape"), point.querySelector("strong")].every((part) => {
			const b = part.getBoundingClientRect();
			return b.width > 1 && b.left >= frame.left - 1 && b.right <= frame.right + 1 && b.top >= frame.top - 1 &&
				b.bottom <= frame.bottom + 1 && (b.right <= aside.left + 1 || b.bottom <= aside.top + 1);
		});
	})()`, task)
}

func TestTheTitlesOfTheWorldStandWithinTheirCells(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	titles := []string{
		"Ring the bell softly",
		"Tell the owner when a build fails, and say which one did it.",
		"Keep the titles of the world view inside their cells, and let one tap open them.",
	}
	for i, title := range titles {
		for _, tasks := range []int{1, 6} {
			key := fmt.Sprintf("title-%d-%d", i, tasks)
			s.submit(nil, key, tt.Any(develop.DevelopChange.Name, &changev1.DevelopChangeRequest{
				Request: &changev1.ChangeRequest{Text: title},
			}))
			lease := s.takeUnder("ann", develop.DevelopChange.Name)
			for part := range tasks - 1 {
				s.submit(lease, fmt.Sprint("part-", part), tt.Draft(fmt.Sprint(key, part)))
			}
		}
	}
	w := watch(t, s.URL+"/world")
	quoted := fmt.Sprintf(`["%s", "%s", "%s"]`, titles[0], titles[1], titles[2])
	check := func(window string) {
		t.Helper()
		w.Wait(`document.querySelectorAll(".point.placed").length === 21 && ` + rested)
		if got := browser.Eval[[]string](w.Tab, crossing+"("+quoted+")"); len(got) > 0 {
			t.Errorf("in the window of %s: %q", window, got)
		}
	}
	w.Resize(1440, 900)
	w.Wait(`arranged?.width > 1000`)
	check("1440 by 900")
	w.Phone(360, 640)
	w.Wait(`arranged?.width < 360`)
	check("360 by 640")
}
