//go:build integration

package pages_test

import (
	"context"
	"log/slog"
	"maps"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/plans"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
	"github.com/davecarr1024/denden/internal/trouble"
)

// ofAProject serves a world with four requests at work, of which one waits for
// the owner and one is in trouble, and two of which nothing runs.
func ofAProject(t *testing.T) (*site, string) {
	t.Helper()
	s := newSite(t, time.Hour)
	for _, key := range []string{"job", "more", "stuck"} {
		s.submit(nil, key, tt.Look("rail"))
		s.claim("ann")
	}
	s.submit(nil, "ask", tt.Look("rail"))
	s.submit(s.claim("ann"), "asked", tt.Review("draft"))
	for _, key := range []string{"idle", "later"} {
		s.submit(nil, key, tt.Draft(key))
	}
	noticed := func(context.Context) (trouble.Report, error) {
		return trouble.Report{Looked: time.Now(), Cases: []trouble.Open{{Title: "It is stuck", Task: "stuck"}}}, nil
	}
	api := pages.API{Tasks: s.tasks, Knowledge: s.items, Views: s.views, Trouble: noticed, Holdings: s.tasks.Holdings}
	api.Plans = plans.NewService(dbtest.New(t), slog.New(slog.DiscardHandler))
	server := httptest.NewServer(pages.Handler(api, "denden", "", nil))
	t.Cleanup(server.Close)
	return s, server.URL + "/world"
}

const (
	// drawnMap is JavaScript for how the map is drawn just now.
	drawnMap = `document.querySelector(".canvas").style.transform`
	// farthestOut is JavaScript for whether the map is as far out as it goes,
	// and still.
	farthestOut = `document.querySelector(".canvas").classList.contains("farther") && ` +
		`+document.querySelector(".canvas").style.getPropertyValue("--away") === .42 && ` + rested
	// seenFarOut is JavaScript for whether the project's name and line are seen,
	// all of them in the window, and what waits or is in trouble stands out while
	// the names of the requests are faded.
	seenFarOut = `(() => {
		const opacity = (s) => +getComputedStyle(document.querySelector(s)).opacity;
		const within = (s) => {
			const n = document.querySelector(s), b = n.getBoundingClientRect();
			return n.checkVisibility() && opacity(s) === 1 && b.left >= 0 && b.top >= 0 && b.right <= innerWidth && b.bottom <= innerHeight;
		};
		// The width in the window, with the transform of the canvas.
		const strong = (of) => {
			const style = getComputedStyle(document.querySelector('.outlines path[data-of="' + of + '"]'));
			const drawn = new DOMMatrix(document.querySelector(".canvas").style.transform).a;
			return parseFloat(style.strokeWidth) * drawn > 3.4 && style.vectorEffect === "non-scaling-stroke";
		};
		return location.pathname === "/world" && within(".project-name") && within(".project-line") &&
			document.querySelector(".project-name").innerText === "Denden" &&
			document.querySelector(".project-line").innerText === "4 requests at work · 1 waits for you · 1 in trouble" &&
			strong("ask") && strong("stuck") && opacity('.region[data-root="job"] h2 > a') === 0 &&
			!!document.querySelector("#waits a")?.checkVisibility();
	})()`
)

// signWidth is how wide the sign of the question is in the window.
func signWidth(w watched) float64 {
	return browser.Eval[float64](w.Tab, `document.querySelector(".point.asks .halo").getBoundingClientRect().width`)
}

// outAndBack goes from the whole map to the farthest view and back with the
// movement, sees a reading arrive far out, and taps on a request and beside it.
func outAndBack(t *testing.T, w watched, s *site, out, in func(), tap func(string)) {
	t.Helper()
	w.Wait(`document.querySelectorAll(".point.placed").length === 7 && ` + rested)
	home := browser.Eval[string](w.Tab, drawnMap)
	atHome := `!document.querySelector(".canvas").classList.contains("farther") && ` +
		`!document.querySelector(".project").checkVisibility() && ` + rested
	before := browser.Eval[map[string]string](w.Tab, places)
	asking := signWidth(w)

	out()
	w.Wait(farthestOut + " && " + seenFarOut)
	w.stayed(before)
	if far := signWidth(w); far < asking-1 || far > asking+1 {
		t.Errorf("the sign of the question is %v wide far out, and %v on the whole map", far, asking)
	}
	in()
	w.Wait(atHome + " && " + drawnMap + " === `" + home + "`")
	w.stayed(before)

	out()
	w.Wait(farthestOut)
	s.submit(nil, "new", tt.Look("rail"))
	w.Wait(`!!document.querySelector('.point.placed[data-task="new"]') && ` + farthestOut)
	now := browser.Eval[map[string]string](w.Tab, places)
	delete(now, "new")
	if !maps.Equal(now, before) {
		t.Errorf("a reading far out moved the tasks from %v to %v", before, now)
	}

	tap(`.point[data-task="job"] .shape`)
	w.Wait(`!!document.querySelector('.region.near[data-root="job"]') && !document.querySelector(".canvas.farther") && ` + rested)
	w.Press("\u001b") // Closes the inspector,
	w.Wait(`!!document.querySelector("body > aside.closed")`)
	w.Press("\u001b") // and then goes back.
	w.Wait(allShown)

	out()
	w.Wait(farthestOut)
	tap(".project-name")
	w.Wait(atHome)
}

func TestFingersLetTheWorldZoomOutToItsProjectAndBack(t *testing.T) {
	t.Parallel()
	s, url := ofAProject(t)
	w := watch(t, url)
	w.Phone(390, 844)
	pinch := func(from, to float64) func() {
		return func() { w.Pinch(w.Middle(".viewport"), from, to) }
	}
	outAndBack(t, w, s, pinch(300, 40), pinch(100, 239), func(on string) { w.Tap(w.Middle(on)) })
}

func TestTheWheelLetsTheWorldZoomOutToItsProjectAndBack(t *testing.T) {
	t.Parallel()
	s, url := ofAProject(t)
	w := watch(t, url)
	w.Resize(1440, 900)
	wheel := func(notches int, down float64) func() {
		return func() {
			at := w.Middle(".viewport")
			for range notches {
				w.Wheel(at, down)
			}
		}
	}
	outAndBack(t, w, s, wheel(5, 100), wheel(4, -100), func(on string) { w.Click(w.Middle(on)) })
}

func TestKeysZoomOutAndBackWithoutAPointer(t *testing.T) {
	t.Parallel()
	_, url := ofAProject(t)
	w := watch(t, url)
	w.Resize(1440, 900)
	const atWhole = `!document.querySelector(".canvas.farther") && ` + rested
	w.Wait(`document.querySelectorAll(".point.placed").length === 7 && ` + rested)
	w.Press("-")
	w.Wait(farthestOut)
	w.Press("+")
	w.Wait(atWhole)

	// With reduced motion it is there at once. Escape comes back too.
	w.ReduceMotion()
	w.Press("-")
	w.Wait(farthestOut)
	w.Press("\u001b")
	w.Wait(atWhole)
}

// clearWords is JavaScript for whether the words for what waits and what is in
// trouble lie within the window, over no other word that is seen.
const clearWords = `(() => {
	const seen = (node) => {
		if (!node.checkVisibility()) return false;
		for (let n = node; n; n = n.parentElement) {
			const style = getComputedStyle(n);
			if (+style.opacity < .05 || style.clipPath === "inset(50%)") return false;
			if (style.overflow === "hidden" && n.offsetWidth <= 1) return false;
		}
		return !/^rgba\(.*, 0\)$/.test(getComputedStyle(node).color);
	};
	const words = [];
	const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
	for (let text; (text = walker.nextNode());) {
		if (!text.textContent.trim() || !seen(text.parentElement)) continue;
		const range = document.createRange();
		range.selectNodeContents(text);
		for (const box of range.getClientRects()) words.push({of: text.parentElement, box});
	}
	return [["ask", "Waits for you"], ["stuck", "In trouble"]].every(([root, said]) => {
		const link = document.querySelector('.region[data-root="' + root + '"] a.stands');
		const own = words.filter((word) => word.of === link);
		return link.textContent === said && own.length > 0 && own.every(({box}) =>
			box.left >= 0 && box.top >= 0 && box.right <= innerWidth && box.bottom <= innerHeight &&
			words.every((other) => other.of === link || other.box.right <= box.left || other.box.left >= box.right ||
				other.box.bottom <= box.top || other.box.top >= box.bottom));
	});
})()`

func TestWhatIsHeldAndWaitsOrIsInTroubleIsReadAndTappedFarOut(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	s.submit(nil, "stuck", tt.Look("rail"))
	s.claim("ann")
	s.submit(nil, "ask", tt.Look("rail"))
	s.submit(s.claim("ann"), "asked", tt.Review("draft"))
	s.must(s.tasks.Hold(t.Context(), "ask", 0, "ann"))
	noticed := func(context.Context) (trouble.Report, error) {
		return trouble.Report{Looked: time.Now(), Cases: []trouble.Open{{Title: "It is stuck", Task: "stuck"}}}, nil
	}
	api := pages.API{Tasks: s.tasks, Knowledge: s.items, Views: s.views, Trouble: noticed, Holdings: s.tasks.Holdings}
	api.Plans = plans.NewService(dbtest.New(t), slog.New(slog.DiscardHandler))
	server := httptest.NewServer(pages.Handler(api, "denden", "", nil))
	t.Cleanup(server.Close)

	for _, word := range []struct{ root, leads string }{{"ask", "/for-you"}, {"stuck", "/trouble"}} {
		for _, phone := range []bool{true, false} {
			w := watch(t, server.URL+"/world")
			if phone {
				w.Phone(390, 844)
			} else {
				w.Resize(1440, 900)
			}
			w.Wait(`document.querySelectorAll(".region.placed").length === 2 && ` + rested)
			if phone {
				w.Pinch(w.Middle(".viewport"), 300, 40)
			} else {
				at := w.Middle(".viewport")
				for range 5 {
					w.Wheel(at, 100)
				}
			}
			w.Wait(farthestOut + " && " + clearWords)
			on := w.Middle(`.region[data-root="` + word.root + `"] a.stands`)
			if phone {
				w.Tap(on)
			} else {
				w.Click(on)
			}
			w.Arrives(word.leads)
		}
	}
}

func TestASmallTurnLeavesTheMapWholeAndSeveralAddUp(t *testing.T) {
	t.Parallel()
	_, url := ofAProject(t)
	w := watch(t, url)
	w.Resize(1440, 900)
	w.Wait(`document.querySelectorAll(".point.placed").length === 7 && ` + rested)
	// The test says when the movement comes to rest, however busy the machine is.
	browser.Eval[any](w.Tab, holdingFingers)
	const far = `!!document.querySelector(".canvas.farther")`
	at := w.Middle(".viewport")
	w.Wheel(at, 2)
	w.Wait(far)
	if browser.Eval[bool](w.Tab, `(paused(), `+far+`)`) {
		t.Error("one small turn, come to rest, left the map farther out than whole")
	}
	for range 4 {
		w.Wheel(at, 2)
	}
	w.Wait(`+document.querySelector(".canvas").style.getPropertyValue("--away") < .93`)
	if !browser.Eval[bool](w.Tab, `(paused(), `+far+`)`) {
		t.Error("several small turns in one movement did not lead farther out")
	}
}

func TestTheTiniestTurnsAddUp(t *testing.T) {
	t.Parallel()
	_, url := ofAProject(t)
	w := watch(t, url)
	w.Resize(1440, 900)
	w.Wait(`document.querySelectorAll(".point.placed").length === 7 && ` + rested)
	// As small as a slow trackpad sends them, each far less than a hundredth.
	browser.Eval[any](w.Tab, `(() => {
		for (let i = 0; i < 100; i++) {
			document.querySelector(".viewport").dispatchEvent(
				new WheelEvent("wheel", {deltaY: .05, bubbles: true, cancelable: true}));
		}
	})()`)
	w.Wait(`!!document.querySelector(".canvas.farther") && ` +
		`+document.querySelector(".canvas").style.getPropertyValue("--away") < .96`)
}

func TestEnterOnAStepFarOutLeavesItBesideThePanel(t *testing.T) {
	t.Parallel()
	_, url := ofAProject(t)
	w := watch(t, url)
	w.Phone(390, 844)
	w.Wait(`document.querySelectorAll(".point.placed").length === 7 && ` + rested)
	w.Press("-")
	w.Wait(farthestOut)
	// The lowest step, which the panel would cover.
	task := browser.Eval[string](w.Tab, `(() => {
		const bottom = (a) => a.getBoundingClientRect().bottom;
		const [lowest] = [...document.querySelectorAll(".region .point:not(.asks) > a")].sort((a, b) => bottom(b) - bottom(a));
		lowest.focus();
		return lowest.parentElement.dataset.task;
	})()`)
	w.Press("\r")
	w.Wait(`(() => {
		const panel = document.querySelector("body > aside:not(.closed)");
		const shape = document.querySelector('.point[data-task="` + task + `"] .shape').getBoundingClientRect();
		return !!panel && !document.querySelector(".canvas.farther") && shape.top >= 0 &&
			shape.bottom <= panel.getBoundingClientRect().top;
	})() && ` + rested)
}

// An older server, as during an upgrade, sends a map without a project.
func TestAMapWithoutAProjectDoesNotZoomOut(t *testing.T) {
	t.Parallel()
	_, url := ofAProject(t)
	w := watch(t, url)
	w.Resize(1440, 900)
	w.Wait(`document.querySelectorAll(".point.placed").length === 7 && ` + rested)
	// In one script, so that no reading brings the project back in between.
	if !browser.Eval[bool](w.Tab, `(() => {
		document.querySelector(".project").remove();
		document.body.dispatchEvent(new KeyboardEvent("keydown", {key: "-", bubbles: true}));
		return !document.querySelector(".canvas.farther");
	})()`) {
		t.Error("a map without a project zoomed out past the whole")
	}
}

func TestALongProjectsLineStaysInAPhonesWindow(t *testing.T) {
	t.Parallel()
	_, url := ofAProject(t)
	w := watch(t, url)
	w.Phone(390, 844)
	w.Wait(`document.querySelectorAll(".point.placed").length === 7 && ` + rested)
	w.Pinch(w.Middle(".viewport"), 300, 40)
	w.Wait(farthestOut)
	// As long as with old and incomplete facts, and more.
	browser.Eval[any](w.Tab, `document.querySelector(".project-line").append(" · and much more that has to be said")`)
	w.Wait(`(() => {
		const box = document.querySelector(".project-line").getBoundingClientRect();
		return box.left >= 0 && box.right <= innerWidth;
	})()`)
}

// holdingFingers keeps the page from seeing that fingers are lifted, until
// liftingFingers, lets the pause of a zoom pass only when the test calls paused,
// and the two minutes without input only when it calls lapse.
const holdingFingers = `(() => {
	window.held = [];
	for (const type of ["pointerup", "pointercancel"]) {
		addEventListener(type, event => {
			if (!event.isTrusted) return;
			held.push(event.pointerId);
			event.stopImmediatePropagation();
		}, true);
	}
	const set = window.setTimeout.bind(window);
	window.setTimeout = (run, delay, ...rest) => {
		if (run.name !== "endZoom" && run.name !== "rest") return set(run, delay, ...rest);
		window[run.name === "rest" ? "lapse" : "paused"] = run;
		return 0;
	};
})()`

// liftingFingers is JavaScript that lifts the fingers that were held.
const liftingFingers = `held.forEach(pointerId =>
	document.dispatchEvent(new PointerEvent("pointerup", {pointerId, bubbles: true})))`

func TestAReadingWaitsWhileTwoFingersHoldTheMapFarOut(t *testing.T) {
	t.Parallel()
	s, url := ofAProject(t)
	w := watch(t, url)
	w.Phone(390, 844)
	w.Wait(`document.querySelectorAll(".point.placed").length === 7 && ` + rested)
	browser.Eval[any](w.Tab, holdingFingers)
	w.Pinch(w.Middle(".viewport"), 300, 40)
	w.Wait(`fingers.size === 2 && !!document.querySelector(".canvas.farther")`)
	if !browser.Eval[bool](w.Tab, `(lapse(), !!document.querySelector(".canvas.farther"))`) {
		t.Error("after two minutes, the map went back under two fingers that lie still")
	}

	s.submit(nil, "new", tt.Look("rail"))
	w.Wait(`!!waiting`)
	if !browser.Eval[bool](w.Tab, `(paused(), !!waiting && !document.querySelector('.point[data-task="new"]'))`) {
		t.Error("after the pause, a reading drew the map anew under the fingers")
	}
	browser.Eval[any](w.Tab, liftingFingers)
	w.Wait(`!!document.querySelector('.point.placed[data-task="new"]') && ` + farthestOut)
}
