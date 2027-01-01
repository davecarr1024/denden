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

// cites shows on a phone a request with one report for each document, and looks
// closely at it with a tap on its name.
func (s *site) cites(documents ...string) watched {
	s.t.Helper()
	const (
		check  = "denden.drift.v1.DriftService.CheckDrift"
		report = "denden.drift.v1.DriftService.WriteReport"
	)
	s.submit(nil, "plan", tt.Any(check, &driftv1.CheckDriftRequest{}))
	plan := s.takeUnder("ann", check)
	for i, document := range documents {
		s.submit(plan, fmt.Sprint("report-", i), tt.Any(report, &driftv1.WriteReportRequest{
			Evidence: &driftv1.Remembered{Refs: []*knowledgev1.Ref{{Item: "docs/" + document, Version: 1}}},
		}))
	}
	w := watch(s.t, s.URL+"/world")
	w.Phone(390, 844)
	w.Wait(fmt.Sprintf(`arranged?.width < 390 && document.querySelectorAll(".point.placed").length === %d && `,
		2*len(documents)+1) + rested)
	w.tapsName()
	return w
}

// tapsName goes to the first request on the map with a tap on its name. If the
// test then fails, there or later, it also says how the map was left and where
// each tap went.
func (w watched) tapsName() {
	w.t.Helper()
	browser.Eval[bool](w.Tab, `(() => {
		window.taps = [];
		for (const type of ["pointerdown", "click"]) {
			addEventListener(type, (event) => taps.push(type + " at " + event.clientX + "," + event.clientY + " on " +
				event.target.nodeName + " " + JSON.stringify(event.target.textContent.trim().slice(0, 60))), true);
		}
		return true;
	})()`)
	at := w.Middle(".region h2 a")
	// This runs before the cleanup that closes the tab, which was registered first.
	w.t.Cleanup(func() {
		if !w.t.Failed() {
			return
		}
		w.t.Logf("the name was tapped at %v; the map: %s", at, browser.Eval[string](w.Tab, `JSON.stringify({
			closer: closer(), scale: view.scale, room: room(document.querySelector(".viewport")),
			arranged: {width: arranged?.width, height: arranged?.height}, taps: window.taps})`))
	})
	w.Tap(at)
	w.Wait(`!!document.querySelector(".region.near") && ` + rested)
}

// leaveDocumentsOut is JavaScript that has the names of documents take no part
// in the search for places, until placeNames is put back.
const leaveDocumentsOut = `window.placeNames = nameSteps;
	nameSteps = (order, ...rest) => placeNames(order.filter((point) => !point.item), ...rest);
	document.dispatchEvent(new Event("pagechange"));`

func TestNoStepLosesItsNameToADocument(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	w := s.cites(
		"atomic-workers", "documents", "internationalization", "leases-and-late-workers",
		"how-results-are-reused", "what-holds-work-back", "stand-ins-and-real-places", "mixed-versions",
		"withdrawn-values", "lost-answers", "secrets-in-logs", "stricter-contracts", "known-traps",
		"layers-point-down", "containers", "authority", "responsibilities", "one-job-each",
		"the-contract-rule", "safety",
	)
	const selected = "leases-and-late"

	// The document farthest to a side gets a name nearly as wide as the window,
	// for which there is no room beside its shape. No item has such a name, so
	// the page is given it.
	long := browser.Eval[string](w.Tab, fmt.Sprintf(`(() => {
		const middle = arranged.centres.get("plan").x;
		const away = (point) => Math.abs(parseFloat(point.style.left) - middle);
		const far = [...document.querySelectorAll(".region.near .point.known")]
			.filter((point) => !point.textContent.includes(%q)).sort((a, b) => away(b) - away(a))[0];
		let word = "W";
		while (stepWords(word + "m").one <= arranged.width - 16) word += "m";
		const name = far.querySelector("strong");
		name.textContent = name.dataset.name = word;
		document.dispatchEvent(new Event("pagechange"));
		return far.dataset.task;
	})()`, selected))
	w.Wait(fmt.Sprintf(`!!document.querySelector('.point:is(.below, .unroomed)[data-task="%s"]') && `, long) + rested)

	if got := browser.Eval[[]string](w.Tab, `(() => {
		const named = () => [...document.querySelectorAll(".region.near .point:not(.known)")]
			.filter((point) => point.querySelector("strong").offsetWidth > 1).map((point) => point.dataset.task);
		`+leaveDocumentsOut+`
		const without = named();
		nameSteps = placeNames;
		document.dispatchEvent(new Event("pagechange"));
		const withThem = new Set(named());
		return without.filter((task) => !withThem.has(task));
	})()`); len(got) > 0 {
		t.Errorf("named only without documents: %q", got)
	}

	task := browser.Eval[string](w.Tab, fmt.Sprintf(`[...document.querySelectorAll(".region.near .point.known")]
		.find((point) => point.textContent.includes(%q) || point.querySelector("strong").dataset.name?.includes(%[1]q))
		.dataset.task`, selected))
	w.click(fmt.Sprintf(`.point[data-task="%s"] .select`, task))
	w.Wait(fmt.Sprintf(`(() => {
		const point = document.querySelector('.point.chosen[data-task="%s"]');
		return !!point && !point.matches(".unroomed") && point.querySelector("strong").offsetWidth > 1;
	})() && `, task) + rested)
	if got := browser.Eval[[]string](w.Tab, brokenOrCovering); len(got) > 0 {
		t.Errorf("%q", got)
	}
}

func TestADocumentNameWithoutAPlaceStaysCutBelowItsShape(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	// So few shapes are large, and all are named below themselves.
	w := s.cites("safety")
	// No item has so long a name, so the page is given it. It gets no place, as
	// if all beside shapes were taken, and nothing is below its shape. It still
	// takes part in the search, which decides whether it stays there.
	browser.Eval[bool](w.Tab, `(() => {
		const name = document.querySelector(".region.near .point.known strong");
		name.textContent = name.dataset.name = "leases-and-late-workers-and-how-results-are-reused";
		const placeNames = nameSteps;
		nameSteps = (order, taken, clear, ...rest) => placeNames(order, taken, () => false, ...rest);
		document.dispatchEvent(new Event("pagechange"));
		return true;
	})()`)
	w.Wait(`(() => {
		const point = document.querySelector(".region.near .point.known.below");
		const name = point?.querySelector("strong");
		const shape = point?.querySelector(".shape").getBoundingClientRect();
		return !!name && name.offsetWidth > 1 && name.scrollWidth > name.clientWidth &&
			getComputedStyle(name).textOverflow === "ellipsis" && name.getBoundingClientRect().top >= shape.bottom - 1;
	})() && ` + rested)
	if got := browser.Eval[[]string](w.Tab, brokenOrCovering); len(got) > 0 {
		t.Errorf("%q", got)
	}
}
