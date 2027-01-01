//go:build integration

package pages_test

import (
	"context"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/plans"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
	"github.com/davecarr1024/denden/internal/trouble"
)

// unseenMarks is JavaScript for what is wrong with the words that mark cells:
// one that is not seen, is too small to read, or lies on a shape, a mark, other
// words or a control.
const unseenMarks = `(() => {
	const seen = (n) => n.checkVisibility({checkOpacity: true}) && n.getBoundingClientRect().width > 2;
	const boxes = (n) => {
		if (!n.matches("h2 > a:first-child")) return [n.getBoundingClientRect()];
		// Each line of a title.
		const range = document.createRange();
		range.selectNodeContents(n.firstChild);
		return [...range.getClientRects()];
	};
	const others = [...document.querySelectorAll(
		".point .shape, .point strong, .point .sign, .hex, .halo .tried, .halo .mark, " +
		".region h2 > a:first-child, .region h2 :is(.stands, .counts, .left-out, .more), #waits a, .key, #den")]
		.filter(seen).flatMap((n) => boxes(n).filter((b) => b.width > 2).map((box) => ({n, box})));
	const meet = (a, b) => a.left < b.right - 2 && b.left < a.right - 2 && a.top < b.bottom - 2 && b.top < a.bottom - 2;
	const wrong = [];
	for (const word of document.querySelectorAll(".region h2 .stands")) {
		const said = word.closest(".region").dataset.root + ": " + word.textContent;
		const at = word.getBoundingClientRect();
		const top = document.elementFromPoint(at.left + at.width / 2, at.top + at.height / 2);
		if (!seen(word) || at.height < 8 || at.left < 0 || at.right > innerWidth || !word.contains(top)) {
			wrong.push(said + " is not seen");
		}
		for (const {n, box} of others) {
			if (n !== word && meet(at, box)) {
				wrong.push(said + " lies on " + (n.getAttribute("class") ?? n.tagName) + " " + n.textContent.trim());
			}
		}
	}
	return wrong;
})()`

// elevenRequests serves a world of eleven requests, of which one waits for the
// owner. Another is in trouble until its case is over.
func elevenRequests(t *testing.T) (url string, over *atomic.Bool) {
	t.Helper()
	s := newSite(t, time.Hour)
	s.submit(nil, "ask", tt.Review("draft"))
	s.change("lamps", "Light the lamps at dusk")
	for i, title := range []string{
		"Ring softly", "Find the bell", "Show the next train", "Name each platform on the board",
		"Tell the owner when a build fails", "Keep the titles inside their own cells",
		"Let one tap open the whole story", "Sweep the hall", "Paint the signs blue",
	} {
		s.change(fmt.Sprint("request-", i), title)
	}

	over = &atomic.Bool{}
	noticed := func(context.Context) (trouble.Report, error) {
		report := trouble.Report{Looked: time.Now()}
		if !over.Load() {
			report.Cases = []trouble.Open{{Title: "The lamps are stuck", Task: "lamps"}}
		}
		return report, nil
	}
	api := pages.API{Tasks: s.tasks, Knowledge: s.items, Views: s.views, Trouble: noticed}
	api.Plans = plans.NewService(dbtest.New(t), slog.New(slog.DiscardHandler))
	server := httptest.NewServer(pages.Handler(api, "denden", "", nil))
	t.Cleanup(server.Close)
	return server.URL + "/world", over
}

// bothMarked is JavaScript for whether the world of eleven requests is drawn
// with its two marks.
const bothMarked = `document.querySelectorAll(".point.placed").length === 11 &&
	document.querySelector('.region[data-root="ask"] h2 .stands')?.textContent === "Waits for you" &&
	document.querySelector('.region[data-root="lamps"] h2 .stands')?.textContent === "In trouble" &&
	document.querySelectorAll(".region h2 .stands").length === 2 && ` + rested

func TestAPhoneShowsWhichRequestWaitsAndWhichIsInTrouble(t *testing.T) {
	t.Parallel()
	url, over := elevenRequests(t)

	// The color of the outline of a request.
	const stroke = `getComputedStyle(document.querySelector('.outlines path[data-of="%s"]')).stroke`
	open := func() watched {
		t.Helper()
		w := watch(t, url)
		w.Phone(390, 844)
		// The map is drawn smaller.
		w.Wait(`arranged?.width < 390 && whole.scale < 1 && ` + bothMarked)
		return w
	}
	w := open()
	if got := browser.Eval[[]string](w.Tab, unseenMarks); len(got) > 0 {
		t.Errorf("the words: %q", got)
	}
	colors := map[string]bool{}
	for _, root := range []string{"ask", "lamps", "request-0"} {
		colors[browser.Eval[string](w.Tab, fmt.Sprintf(stroke, root))] = true
	}
	if len(colors) != 3 {
		t.Errorf("the outlines have the colors %v, want one for each state", colors)
	}
	w.Tap(w.Middle(`.region[data-root="lamps"] h2 .stands`))
	w.Arrives("/trouble")

	w = open()
	over.Store(true)
	w.Wait(`!document.querySelector('.region[data-root="lamps"] h2 .stands') &&
		!document.querySelector(".outlines path.wrong") && !!document.querySelector(".outlines path.waits")`)
	w.Wait(rested)
	w.Tap(w.Middle(`.region[data-root="ask"] h2 .stands`))
	w.Arrives("/for-you")
}

func TestAMouseFollowsTheWordOfAMarkedRequestAndStillOpensItsName(t *testing.T) {
	t.Parallel()
	url, _ := elevenRequests(t)

	open := func() watched {
		t.Helper()
		w := watch(t, url)
		onADesk(w.Tab)
		w.Wait(`document.querySelector(".canvas").clientWidth > 1000 && ` + bothMarked)
		return w
	}
	w := open()
	if got := browser.Eval[[]string](w.Tab, unseenMarks); len(got) > 0 {
		t.Errorf("the words: %q", got)
	}
	w.Click(w.Middle(`.region[data-root="lamps"] h2 .stands`))
	w.Arrives("/trouble")

	w = open()
	w.Click(w.Middle(`.region[data-root="ask"] h2 .stands`))
	w.Arrives("/for-you")

	w = open()
	w.Click(w.Middle(`.region[data-root="lamps"] h2 > a:first-child`))
	w.Wait(`location.pathname === "/world" && !!document.querySelector('.region.near[data-root="lamps"]') && ` + rested)
}

// underTheLink is JavaScript for the lines of the name of the request that meet
// the link back to the whole map.
const underTheLink = `(() => {
	const link = document.querySelector(".everything a").getBoundingClientRect();
	const range = document.createRange();
	range.selectNodeContents(document.querySelector('.region[data-root="lamps"] h2 > a:first-child').firstChild);
	return [...range.getClientRects()].filter((line) => line.width > 1 && line.left < link.right &&
		link.left < line.right && line.top < link.bottom && link.top < line.bottom)
		.map((line) => "a line at " + Math.round(line.top) + ", the link ends at " + Math.round(link.bottom));
})()`

func TestTheNameOfARequestThatIsGoneToStandsClearOfShowEverything(t *testing.T) {
	t.Parallel()
	// Wide letters, and so three lines on a phone.
	const title = "MOW MY WHOLE MEADOW, MEND THE WINDMILL, AND WARM MUGS OF COCOA FOR EVERY WORKMAN"
	for name, asks := range map[string]bool{"with a question": true, "without a question": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newSite(t, time.Hour)
			// The first request has the top of the map.
			lease := s.change("lamps", title)
			for part := range 9 {
				s.submit(lease, fmt.Sprint("part-", part), tt.Draft(fmt.Sprint("lamp ", part)))
			}
			if asks {
				s.submit(nil, "ask", tt.Review("draft"))
			}
			w := watch(t, s.URL+"/world")
			w.Phone(390, 844)
			w.Wait(fmt.Sprintf(`arranged?.width < 390 && !!document.querySelector("#waits") === %t &&
				document.querySelectorAll('.region[data-root="lamps"] .point.placed').length === 10 && `, asks) + rested)
			w.Tap(w.Middle(`.region[data-root="lamps"] h2 > a:first-child`))
			w.Wait(`!document.querySelector(".everything").hidden &&
				!!document.querySelector('.region.near[data-root="lamps"]') && ` + rested)
			check := func(when string) {
				t.Helper()
				if got := browser.Eval[[]string](w.Tab, underTheLink); len(got) > 0 {
					t.Errorf("%s, the name meets the link: %q", when, got)
				}
			}
			check("after the tap")
			// As each new reading does, which must not move the name back.
			browser.Eval[any](w.Tab, `resize()`)
			w.Wait(rested)
			check("after a new look at the room")
			said := browser.Eval[string](w.Tab, `document.querySelector('.region[data-root="lamps"] h2 > a:first-child').firstChild.textContent`)
			if strings.Count(said, "\n") < 2 {
				t.Errorf("the name has not three lines: %q", said)
			}
		})
	}
}

// stepsBelow is JavaScript for what of the steps of the request ends below the
// window.
const stepsBelow = `(() => {
	const end = Math.min(innerHeight, document.querySelector(".viewport").getBoundingClientRect().bottom);
	return [...document.querySelectorAll('.region[data-root="lamps"] .point :is(.shape, strong, .sign)')]
		.filter((n) => n.getBoundingClientRect().width > 2 && n.getBoundingClientRect().bottom > end + 1)
		.map((n) => n.closest(".point").dataset.task + " ends at " + Math.round(n.getBoundingClientRect().bottom));
})()`

func TestAQuestionThatArrivesLeavesTheNameOfTheRequestClear(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	lease := s.change("lamps", "MOW MY WHOLE MEADOW, MEND THE WINDMILL, AND WARM MUGS OF COCOA FOR EVERY WORKMAN")
	for part := range 5 {
		s.submit(lease, fmt.Sprint("part-", part), tt.Draft(fmt.Sprint("lamp ", part)))
	}
	w := watch(t, s.URL+"/world")
	w.Phone(390, 844)
	w.Wait(`document.querySelectorAll('.region[data-root="lamps"] .point.placed').length === 6 && ` + rested)
	w.Tap(w.Middle(`.region[data-root="lamps"] h2 > a:first-child`))
	w.Wait(`!document.querySelector(".everything").hidden &&
		!!document.querySelector('.region.near[data-root="lamps"]') && ` + rested)
	check := func(when string) {
		t.Helper()
		if got := browser.Eval[[]string](w.Tab, underTheLink); len(got) > 0 {
			t.Errorf("%s, the name meets the link: %q", when, got)
		}
		if got := browser.Eval[[]string](w.Tab, stepsBelow); len(got) > 0 {
			t.Errorf("%s, steps are below the window: %q", when, got)
		}
	}
	check("after the tap")

	s.submit(nil, "ask", tt.Review("draft"))
	w.Wait(`!!document.querySelector("#waits") && !!document.querySelector('.region.near[data-root="lamps"]') && ` + rested)
	check("with a question that arrived")
}

func TestTheMapSaysInAFewWordsThatTroubleIsNotKnown(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	s.submit(nil, "job", tt.Look("rail"))
	stale := func(context.Context) (trouble.Report, error) {
		return trouble.Report{Looked: time.Now(), Stale: true}, nil
	}
	api := pages.API{Tasks: s.tasks, Knowledge: s.items, Views: s.views, Trouble: stale}
	api.Plans = plans.NewService(dbtest.New(t), slog.New(slog.DiscardHandler))
	server := httptest.NewServer(pages.Handler(api, "denden", "", nil))
	t.Cleanup(server.Close)
	w := watch(t, server.URL+"/world")
	w.Phone(390, 844)
	// Seen on the map, and not in the line for what waits.
	w.Wait(`(() => {
		const said = document.querySelector(".unsure");
		if (!said?.checkVisibility() || document.querySelector("#waits")) return false;
		const box = said.getBoundingClientRect();
		return box.width > 2 && box.right <= innerWidth && box.height < 30;
	})()`)
}

// workAndQuiet serves a world with two requests at work and two of which nothing
// runs, one quiet and one held. A step also runs of one that waits for the owner
// and of one in trouble.
func workAndQuiet(t *testing.T) string {
	t.Helper()
	s := newSite(t, time.Hour)
	for _, key := range []string{"job", "more", "stuck"} {
		s.submit(nil, key, tt.Look("rail"))
		s.claim("ann")
	}
	s.submit(nil, "ask", tt.Look("rail"))
	s.submit(s.claim("ann"), "asked", tt.Review("draft"))
	for _, key := range []string{"idle", "held"} {
		s.submit(nil, key, tt.Draft(key))
	}
	s.must(s.tasks.Hold(t.Context(), "held", 0, "ann"))
	noticed := func(context.Context) (trouble.Report, error) {
		return trouble.Report{Looked: time.Now(), Cases: []trouble.Open{{Title: "It is stuck", Task: "stuck"}}}, nil
	}
	api := pages.API{Tasks: s.tasks, Knowledge: s.items, Views: s.views, Trouble: noticed, Holdings: s.tasks.Holdings}
	api.Plans = plans.NewService(dbtest.New(t), slog.New(slog.DiscardHandler))
	server := httptest.NewServer(pages.Handler(api, "denden", "", nil))
	t.Cleanup(server.Close)
	return server.URL + "/world"
}

// breathing is JavaScript for the requests whose outlines breathe.
const breathing = `document.getAnimations().filter((a) => a.animationName === "breathe-line")
	.map((a) => a.effect.target.dataset.of).sort().join()`

// still is JavaScript for whether neither an outline nor a halo breathes.
const still = `document.getAnimations().every((a) => !["breathe", "breathe-line"].includes(a.animationName))`

func TestTheOutlineOfARequestAtWorkBreathesAndAQuietOneIsDimmer(t *testing.T) {
	t.Parallel()
	url := workAndQuiet(t)
	for name, screen := range map[string]func(watched){
		"phone":   func(w watched) { w.Phone(390, 844) },
		"desktop": func(w watched) { onADesk(w.Tab) },
	} {
		t.Run(name, func(t *testing.T) {
			w := watch(t, url)
			screen(w)
			w.Wait(`document.querySelectorAll(".point.placed").length === 7 && ` + rested)
			// What waits or is in trouble does not breathe, also while it runs.
			w.Wait(`document.querySelector('.outlines path[data-of="ask"]').matches(".runs.waits") &&
				document.querySelector('.outlines path[data-of="stuck"]').matches(".runs.wrong")`)
			w.Wait(breathing + ` === "job,more"`)
			// The line itself gets weaker, and not both at the same moment.
			w.Wait(`+getComputedStyle(document.querySelector('.outlines path[data-of="job"]')).strokeOpacity < .8`)
			// Each change paints the map anew, so there are few, and all outlines
			// change at the same ones.
			if !browser.Eval[bool](w.Tab, `(() => {
				const breaths = document.getAnimations().filter((a) => a.animationName === "breathe-line");
				const delays = breaths.map((a) => a.effect.getTiming().delay);
				const step = 3600 / 2 / 12;
				return new Set(delays).size === 2 &&
					delays.every((d) => Math.abs((d - delays[0]) / step - Math.round((d - delays[0]) / step)) < .01) &&
					breaths.every((a) => getComputedStyle(a.effect.target).animationTimingFunction === "steps(12)");
			})()`) {
				t.Error("the outlines breathe in step, or not in steps that they share")
			}
			// A new drawing goes on with the breath by the clock of the page. It is
			// drawn where a breath that began anew would be far from that.
			w.Wait(`(() => {
				const at = document.timeline.currentTime % 3600;
				if (at < 1000 || at > 2600) return false;
				window.before = document.querySelector('.outlines path[data-of="job"]');
				place();
				return true;
			})()`)
			w.Wait(`(() => {
				const path = document.querySelector('.outlines path[data-of="job"]');
				const breath = path.getAnimations().find((a) => a.animationName === "breathe-line");
				if (path === window.before || breath?.currentTime == null) return false;
				const off = breath.currentTime - breath.effect.getTiming().delay - document.timeline.currentTime;
				return Math.abs(((off % 3600) + 5400) % 3600 - 1800) < 400;
			})()`)
			for _, root := range []string{"job", "more", "ask", "idle", "stuck", "held"} {
				got := browser.Eval[[]float64](w.Tab, fmt.Sprintf(`(() => {
					const root = %q, region = document.querySelector('.region[data-root="' + root + '"]');
					return [region.querySelector(".point .shape"), region.querySelector("h2"),
						document.querySelector('.outlines path[data-of="' + root + '"]')]
						.map((n, i) => +getComputedStyle(n)[i === 2 ? "strokeOpacity" : "opacity"]);
				})()`, root))
				shape, title, line := got[0], got[1], got[2]
				if dimmed := root == "idle"; (shape < 1) != dimmed || title != 1 {
					t.Errorf("%s has its shape at %v and its title at %v", root, shape, title)
				}
				// The strength of a line that breathes changes.
				if root != "job" && root != "more" && (line < 1) != (root == "idle") {
					t.Errorf("%s has its outline at %v", root, line)
				}
			}
		})
	}
}

func TestTheKeyboardGoesToTheCloseLinkWhenItsCaseEnds(t *testing.T) {
	t.Parallel()
	url, over := elevenRequests(t)

	w := watch(t, url)
	onADesk(w.Tab)
	w.Wait(`document.querySelectorAll(".point.placed").length === 11 && ` + rested)
	w.Click(w.Middle(`.point[data-task="lamps"] .shape`))
	const link = `document.querySelector('#inspect .in-trouble a[href="/trouble"]')`
	w.Wait(`!!` + link + ` && ` + rested)
	w.Wait(`(() => { ` + link + `.focus(); return document.activeElement === ` + link + ` })()`)

	over.Store(true)
	w.Wait(`!document.querySelector("#inspect .in-trouble")`)
	if !browser.Eval[bool](w.Tab, `document.activeElement.matches('body > aside [data-panel="close"]')`) {
		t.Errorf("the keyboard went to %q", browser.Eval[string](w.Tab, `document.activeElement.tagName`))
	}
}

func TestNoOutlineBreathesWithOldFactsOrLessMotion(t *testing.T) {
	t.Parallel()
	url := workAndQuiet(t)

	w := watch(t, url)
	w.Wait(breathing + ` === "job,more"`)
	// A page that is hidden does not ask, and so its facts are old.
	browser.Eval[any](w.Tab, `Object.defineProperty(document, "hidden", { get: () => window.away });
		window.away = true; document.dispatchEvent(new Event("visibilitychange"))`)
	w.Wait(dark + " && " + still)
	browser.Eval[any](w.Tab, `window.away = false; document.dispatchEvent(new Event("visibilitychange"))`)
	w.Wait(breathing + ` === "job,more"`)

	w.ReduceMotion()
	w.Wait(still)
}

func TestTheKeyboardStaysOnItsLinkWhenACaseComesToTheInspector(t *testing.T) {
	t.Parallel()
	url, over := elevenRequests(t)
	over.Store(true)

	w := watch(t, url)
	onADesk(w.Tab)
	w.Wait(`document.querySelectorAll(".point.placed").length === 11 && ` + rested)
	w.Click(w.Middle(`.point[data-task="lamps"] .shape`))
	const link = `document.querySelector("#inspect a.details")`
	w.Wait(`!!` + link + ` && ` + rested)
	w.Wait(`(() => { ` + link + `.focus(); return document.activeElement === ` + link + ` })()`)

	over.Store(false)
	w.Wait(`!!document.querySelector("#inspect .in-trouble")`)
	if !browser.Eval[bool](w.Tab, `document.activeElement === `+link) {
		t.Errorf("the keyboard went to %q", browser.Eval[string](w.Tab, `document.activeElement.textContent`))
	}
}
