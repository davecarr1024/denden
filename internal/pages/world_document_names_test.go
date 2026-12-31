//go:build integration

package pages_test

import (
	"fmt"
	"testing"
	"time"

	driftv1 "github.com/davecarr1024/denden/gen/denden/drift/v1"
	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

// brokenOrCovering is JavaScript for what is wrong with the names on the
// request that is looked at closely: a word that is broken other than after a
// hyphen, and a name that lies on a shape, a mark or another name.
const brokenOrCovering = `(() => {
	const seen = (n) => n.checkVisibility() && n.offsetWidth > 1;
	const rects = (node) => {
		const range = document.createRange();
		range.selectNodeContents(node);
		return [...range.getClientRects()];
	};
	const names = [...document.querySelectorAll(".region.near .point strong, .region.near .point .sign, .thing strong")].filter(seen);
	const drawn = [...document.querySelectorAll(".point .shape, .point .mark, .point .tried, .hex, .thing .shape")]
		.concat(names).filter(seen).map((n) => ({n, box: n.getBoundingClientRect()}))
		.concat([...document.querySelectorAll(".region h2 a")].filter(seen).flatMap((n) => rects(n.firstChild).map((box) => ({n, box}))));
	const meets = (a, b) => a.left < b.right - 1 && b.left < a.right - 1 && a.top < b.bottom - 1 && b.top < a.bottom - 1;
	return names.flatMap((name) => {
		const text = name.firstChild, box = name.getBoundingClientRect();
		const wrong = drawn.filter((other) => other.n !== name && meets(box, other.box))
			.map((other) => text.data + " lies on " + (other.n.getAttribute("class") || other.n.tagName) + " " + other.n.textContent);
		// A part that is cut with "…" is still on one line.
		for (const part of text.data.matchAll(/[^\s-]+-*|-+/g)) {
			const range = document.createRange();
			range.setStart(text, part.index);
			range.setEnd(text, part.index + part[0].length);
			if (new Set([...range.getClientRects()].filter((r) => r.width > 1).map((r) => Math.round(r.top))).size > 1) {
				wrong.push("broken: " + part[0] + " of " + text.data);
			}
		}
		return wrong;
	});
})()`

func TestTheNamesOfDocumentsAreNeverBrokenAndLieOnNothing(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	const (
		check  = "denden.drift.v1.DriftService.CheckDrift"
		report = "denden.drift.v1.DriftService.WriteReport"
	)
	documents := []string{
		"atomic-workers", "documents", "internationalization", "leases-and-late-workers",
		"how-results-are-reused", "what-holds-work-back", "stand-ins-and-real-places", "mixed-versions",
		"withdrawn-values", "lost-answers", "secrets-in-logs", "stricter-contracts", "known-traps",
		"layers-point-down", "containers", "authority", "responsibilities", "one-job-each",
		"the-contract-rule", "safety",
	}
	s.submit(nil, "plan", tt.Any(check, &driftv1.CheckDriftRequest{}))
	plan := s.takeUnder("ann", check)
	for i, document := range documents {
		s.submit(plan, fmt.Sprint("report-", i), tt.Any(report, &driftv1.WriteReportRequest{
			Evidence: &driftv1.Remembered{Refs: []*knowledgev1.Ref{{Item: "docs/" + document, Version: 1}}},
		}))
	}
	w := watch(t, s.URL+"/world")
	w.Phone(390, 844)
	w.Wait(`arranged?.width < 390 && document.querySelectorAll(".point.placed").length === 41 && ` + rested)
	w.Tap(w.Middle(".region h2 a"))
	w.Wait(`!!document.querySelector(".region.near") && ` + rested)

	// The scales only grow, because a step back to the whole map's leaves it.
	for _, scale := range []float64{1, 1.1, 1.25, 2} {
		browser.Eval[bool](w.Tab, fmt.Sprintf(`(look(Math.max(view.scale, %v), view.x, view.y, view.root), true)`, scale))
		w.Wait(rested)
		if got := browser.Eval[[]string](w.Tab, brokenOrCovering); len(got) > 0 {
			t.Errorf("at %v: %q", scale, got)
		}
		// A name that is cut or left out is still all there to be read.
		if got := browser.Eval[[]string](w.Tab, `[...document.querySelectorAll(".point.known strong")]
			.filter((name) => name.textContent !== (name.dataset.name ?? name.textContent) ||
				getComputedStyle(name).visibility !== "visible" || getComputedStyle(name).display === "none")
			.map((name) => name.textContent)`); len(got) > 0 {
			t.Errorf("at %v, not read aloud: %q", scale, got)
		}
	}
	w.Wait(`[...document.querySelectorAll(".region.near .point.known.stepped strong")].some((name) => name.offsetWidth > 1)`)
}

// middlemost is JavaScript for the task whose shape is nearest to a point in the
// upper middle of the map.
const middlemost = `(() => {
	const map = document.querySelector(".viewport").getBoundingClientRect();
	const away = (point) => {
		const b = point.querySelector(".shape").getBoundingClientRect();
		return Math.hypot(b.left + b.width / 2 - map.left - map.width / 2, b.top + b.height / 2 - map.top - map.height / 3);
	};
	return [...document.querySelectorAll(".point:not(.asks, .known)")].sort((a, b) => away(a) - away(b))[0].dataset.task;
})()`

// placesElsewhere is JavaScript for where the tasks stand of the requests that
// are not looked at closely.
const placesElsewhere = `Object.fromEntries([...document.querySelectorAll(".region:not(.near) .point")].map((n) =>
	[n.dataset.task, n.offsetLeft + "," + n.offsetTop]))`

func TestAPinchPastFullSizeAndATapSelectTheShapeUnderTheFinger(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	titles := []string{
		"Ring softly", "Find the bell", "Show the next train", "Name each platform on the board",
		"Tell the owner when a build fails", "Keep the titles inside their own cells",
		"Let one tap open the whole story", "Count what waits for the owner each morning",
		"Sweep the hall", "Paint the signs blue", "Warn riders about late trains",
	}
	for i, title := range titles {
		key := fmt.Sprint("request-", i)
		lease := s.change(key, title)
		for part := range 6 {
			s.submit(lease, fmt.Sprint("part-", part), tt.Draft(fmt.Sprint(key, "-", part)))
		}
	}
	w := watch(t, s.URL+"/world")
	w.Phone(390, 844)
	w.Wait(`arranged?.width < 390 && !!document.querySelector(".canvas.far") &&
		document.querySelectorAll(".point.placed").length === 77 && ` + rested)

	factor := 1.5 / browser.Eval[float64](w.Tab, "view.scale")
	w.Pinch(w.Middle(".viewport"), 300/factor, 300)
	w.Wait(`view.scale > 1 && zooming === undefined && !document.querySelector(".canvas.far") && ` + rested)
	under := browser.Eval[string](w.Tab, middlemost)
	w.Tap(w.Middle(fmt.Sprintf(`.point[data-task="%s"] .shape`, under)))
	// The map chooses a task by itself, so the inspector also has to be open.
	w.Wait(fmt.Sprintf(`!document.querySelector("body > aside").classList.contains("closed") &&
		document.querySelector(".point.chosen")?.dataset.task === %q && `, under) + rested)

	before := browser.Eval[map[string]string](w.Tab, placesElsewhere)
	s.change("request-late", "Light the lamps at dusk")
	w.Wait(`document.querySelectorAll(".region.placed").length === 12 && ` + rested)
	after := browser.Eval[map[string]string](w.Tab, placesElsewhere)
	for id, place := range before {
		if after[id] != place {
			t.Errorf("%s moved from %s to %s", id, place, after[id])
		}
	}
}
