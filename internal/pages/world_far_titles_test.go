//go:build integration

package pages_test

import (
	"fmt"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

// illTitled is JavaScript for what is wrong with the titles of a map that is
// drawn smaller: one that is not there, lies on a shape, a mark or another
// title, or is cut although its shapes could stand a line lower in its cell.
const illTitled = `(() => {
	const map = document.querySelector(".canvas");
	const at = map.getBoundingClientRect();
	const scale = at.width / map.offsetWidth;
	const meets = (a, b) => a.left < b.right - .5 && b.left < a.right - .5 && a.top < b.bottom - .5 && b.top < a.bottom - .5;
	const marks = [...map.querySelectorAll(".point .shape, .halo .mark, .hex")]
		.map((n) => n.getBoundingClientRect()).filter((b) => b.width > 1);
	const wrong = [], titles = [];
	for (const name of map.querySelectorAll(".region h2")) {
		const region = name.parentElement, root = region.dataset.root, link = name.querySelector("a");
		if (name.matches(".unnamed, .nameless")) {
			wrong.push(root + " is not named");
			continue;
		}
		const range = document.createRange();
		range.selectNodeContents(link.firstChild);
		const lines = [...range.getClientRects()].filter((line) => line.width > 1);
		if (lines.some((line) => marks.some((mark) => meets(line, mark)))) wrong.push(root + " lies on a shape or mark");
		if (lines.some((line) => titles.some((other) => meets(line, other)))) wrong.push(root + " lies on a title");
		titles.push(...lines);
		const rows = link.firstChild.textContent.split("\n").length;
		if (!link.title || rows === 3) continue;
		const path = map.querySelector('.outlines path[data-of="' + root + '"]');
		const line = link.offsetHeight / rows;
		if ([...region.querySelectorAll(".point .shape")].every((shape) => {
			const b = shape.getBoundingClientRect();
			return [b.left, b.right].every((x) => path.isPointInFill(
				new DOMPoint((x - at.left) / scale, (b.bottom - at.top) / scale + line)));
		})) wrong.push(root + " is cut above free room: " + link.firstChild.textContent);
	}
	return wrong;
})()`

// noSmaller is JavaScript for whether the map is arranged with shapes at least
// as large as where titles get no more room than at full size.
const noSmaller = `(() => {
	const anew = () => {
		arranged = undefined;
		place();
		return [arranged.level, arranged.fit];
	};
	const [level, fit] = anew();
	const own = farHeading;
	farHeading = (region) => heading(region);
	const [plainLevel, plainFit] = anew();
	farHeading = own;
	anew();
	return level <= plainLevel && fit >= plainFit - 1e-9;
})()`

func TestTheTitlesOfASmallerMapHaveTheRoomThatThereIs(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	titles := []string{
		"Ring softly", "Find the bell", "Show the next train", "Name each platform on the board",
		"Tell the owner when a build fails", "Keep the titles inside their own cells",
		"Let one tap open the whole story", "Count what waits for the owner each morning",
		"Sweep the hall", "Paint the signs blue", "Warn riders about late trains",
	}
	add := func(i int, title string, parts int) {
		key := fmt.Sprint("request-", i)
		lease := s.change(key, title)
		for part := range parts {
			s.submit(lease, fmt.Sprint("part-", part), tt.Draft(fmt.Sprint(key, "-", part)))
		}
	}
	for i, title := range titles {
		parts := 8
		if i >= 8 {
			parts = 0
		}
		add(i, title, parts)
	}
	w := watch(t, s.URL+"/world")
	w.Phone(390, 844)
	check := func(points int) {
		t.Helper()
		w.Wait(fmt.Sprintf(`arranged?.width < 390 && !!document.querySelector(".canvas.far") &&
			document.querySelectorAll(".point.placed").length === %d && `, points) + rested)
		if got := browser.Eval[[]string](w.Tab, illTitled); len(got) > 0 {
			t.Errorf("with %d tasks: %q", points, got)
		}
		if got := browser.Eval[int](w.Tab, outside); got != 0 {
			t.Errorf("with %d tasks, %d requests and shapes reach out of the window", points, got)
		}
		if !browser.Eval[bool](w.Tab, noSmaller) {
			t.Errorf("with %d tasks, the shapes are smaller for the titles", points)
		}
		w.Wait(rested)
	}
	check(75)
	add(len(titles), "Light the lamps at dusk", 0)
	check(76)

	w.Resize(1440, 900)
	w.Wait(`arranged?.width > 1000 && document.querySelectorAll(".point.placed").length === 76 && ` + rested)
	w.Wait(`[...document.querySelectorAll(".region h2")].every((name) =>
		!name.matches(".unnamed, .nameless") && !name.querySelector("a").title)`)
}

func TestAHeldRequestKeepsItsWordWhereNamesOverlap(t *testing.T) {
	t.Parallel()
	s, api := heldSite(t)
	s.submit(nil, "also", tt.Look("bell"))
	s.submit(nil, "other", tt.Look("lamp"))
	s.must(s.tasks.Hold(t.Context(), "job", 0, "ann"))
	s.must(s.tasks.Hold(t.Context(), "also", 0, "ann"))
	server := httptest.NewServer(pages.Handler(api, "denden", "", nil))
	t.Cleanup(server.Close)

	w := watch(t, server.URL+"/world")
	w.Phone(390, 844)
	w.Wait(`arranged?.width < 390 && document.querySelectorAll(".region.placed h2 .held").length === 2 && ` + rested)
	// All requests are put in one place, on a map that is drawn smaller. A new
	// reading draws the map at its own scale again, so this is done in one step
	// with the look at the names.
	w.Wait(`(() => {
		const middle = arranged.centres.get("job");
		for (const root of arranged.centres.keys()) arranged.centres.set(root, middle);
		whole.scale = .5;
		apply();
		return document.querySelector('.region[data-root="other"] h2').matches(".unnamed") &&
			[...document.querySelectorAll(".region h2 .held")].every((word) =>
				word.offsetWidth > 1 && getComputedStyle(word.closest("h2")).opacity !== "0");
	})()`)
}
