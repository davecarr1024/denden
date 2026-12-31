//go:build integration

package pages_test

import (
	"fmt"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

const (
	boxed = "wish-aaaaaaaaaaaaaaaaaaaaaaaaaa"
	run   = "https://github.com/example/bells/actions/runs/1"
)

// records runs a task of a request under a contract, to the value that it returns.
func (s *site) records(owner *taskv1.Lease, key, name string, input, value proto.Message) {
	s.t.Helper()
	s.submit(owner, key, tt.Any(name, input))
	s.gives(s.at(name), value)
}

// bringsThings is a request from the box with two rounds of checks, a pull request
// and a landing. The second check's address is not an https one.
func (s *site) bringsThings() {
	s.t.Helper()
	s.bringsThingsAs(boxed)
}

// bringsThingsAs is such a request under any key. It returns the lease of its
// root, under which more can be recorded.
func (s *site) bringsThingsAs(request string) *taskv1.Lease {
	s.t.Helper()
	root := s.change(request, "<b>Ring</b> a bell")
	// The contracts take a verdict only about the head that was checked, a pull
	// request only for that head, and a landing only of its commit.
	commit := strings.Repeat("0123456789", 4)
	head := &changev1.Head{Repository: &changev1.Repository{Commit: commit}}
	first := &changev1.Checked{Result: changev1.Checked_RESULT_FAILED, RunUrl: run, Log: "The bell is mute."}
	second := &changev1.Checked{Head: head, Result: changev1.Checked_RESULT_PASSED, RunUrl: "http://ci.example/runs/2"}
	pull := &changev1.PullRequest{Number: 267, Url: "https://github.com/example/bells/pull/267", Head: head}
	s.records(root, "check-1", publish.CheckChange.Name, &changev1.CheckChangeRequest{}, first)
	s.records(root, "check-2", publish.CheckChange.Name, &changev1.CheckChangeRequest{Head: head}, second)
	s.records(root, "open", publish.OpenChange.Name,
		&changev1.OpenChangeRequest{Patch: &changev1.Patch{Title: "Ring a bell"}, Checked: second}, pull)
	s.records(root, "land", publish.LandChange.Name,
		&changev1.LandChangeRequest{PullRequest: pull}, &changev1.Landing{Commit: commit})
	return root
}

// thingBy is a selector of the thing that stands by a task of the request.
func thingBy(key string) string {
	if key != "" {
		key = "/" + key
	}
	return fmt.Sprintf(`.thing[data-beside="%s%s"]`, boxed, key)
}

func TestThingsOutsideComeInWhenARequestIsLookedAtClosely(t *testing.T) {
	t.Parallel()
	for name, screen := range map[string]func(*browser.Tab){"desk": onADesk, "phone": onAPhone} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newSite(t, time.Hour)
			s.bringsThings()
			w := watch(t, s.URL+"/overview")
			screen(w.Tab)
			load(w.Tab, `location.assign("/world")`)
			press := w.Click
			if name == "phone" {
				press = w.Tap
			}
			w.Wait(`document.querySelectorAll(".point.placed").length === 5 && ` + rested)
			// At the whole map there is a mark, and no name or place for a thing.
			w.Wait(`document.querySelectorAll(".thing").length === 5 &&
				[...document.querySelectorAll(".thing, .thing strong, .tie")].every((n) => !n.checkVisibility())`)
			w.Wait(fmt.Sprintf(`document.querySelector('[data-task="%s/open"] .mark').textContent === "1" &&
				document.querySelector('[data-task="%s/open"] .select').textContent.includes("1 thing outside Denden")`, boxed, boxed))

			press(w.Middle(`.region h2 a`))
			w.Wait(`[...document.querySelectorAll(".region.near .thing")].filter((n) => n.checkVisibility()).length === 5 && ` + rested)
			w.Wait(`[...document.querySelectorAll(".thing")].every((thing) => {
				const a = thing.getBoundingClientRect();
				return [...document.querySelectorAll(".point .shape")].every((shape) => {
					const b = shape.getBoundingClientRect();
					return a.right <= b.left || b.right <= a.left || a.bottom <= b.top || b.bottom <= a.top;
				});
			})`)
			for key, called := range map[string]string{
				"check-1": "GitHub's check: failed", "check-2": "GitHub's check: passed",
				"open": "Pull request 267", "land": "Commit 0123456 on main", "": "Request from the box",
			} {
				w.Wait(fmt.Sprintf(`document.querySelector('%s strong').textContent === %q`, thingBy(key), called))
			}

			// A link is followed by what the page asks for, without leaving for it.
			browser.Eval[any](w.Tab, `addEventListener("click", (event) => {
				const link = event.target.closest("a.details");
				if (link) { event.preventDefault(); window.led = link.target + " " + link.href; }
			}, true)`)
			press(w.Middle(thingBy("check-1") + " .shape"))
			w.inspects("A run of GitHub's check. It failed.", "The bell is mute.", "Made by the task")
			w.Wait(`document.querySelector("body > aside").getAnimations().length === 0 && ` + rested)
			press(w.Middle("#inspect a.details"))
			w.Wait(fmt.Sprintf(`window.led === %q`, "_blank "+run))

			w.click(thingBy("check-2") + " a")
			w.inspects("It passed.", "Made by the task", "Given to the task")
			w.Wait(`!document.querySelector("#inspect a.details")`)
			w.click(thingBy("open") + " a")
			w.inspects("A pull request", "Ring a bell", "Given to the task")
			w.click(thingBy("") + " a")
			w.inspects("It came from the box.", "<b>Ring</b> a bell")
			w.Wait(`!document.querySelector("#inspect b")`)
		})
	}
}

// bringsIn drags the closer map towards something until a reader sees all of it,
// or the map goes no farther.
func (w watched) bringsIn(selector string) {
	w.t.Helper()
	seen := fmt.Sprintf(`(() => {
		const thing = document.querySelector('%s');
		const b = thing.getBoundingClientRect(), s = thing.querySelector(".shape").getBoundingClientRect();
		const frame = document.querySelector(".viewport").getBoundingClientRect();
		return b.width > 0 && b.left >= frame.left && b.right <= frame.right && b.top >= frame.top &&
			b.bottom <= Math.min(frame.bottom, innerHeight) &&
			thing.contains(document.elementFromPoint(s.x + s.width / 2, s.y + s.height / 2));
	})()`, selector)
	const moved = `document.querySelector(".canvas").style.transform`
	from := browser.Point{X: 180, Y: 320}
	for range 10 {
		if browser.Eval[bool](w.Tab, seen) {
			break
		}
		// No farther than it takes, since the things are those of the request
		// nearest the middle of the window.
		way := browser.Eval[browser.Point](w.Tab, fmt.Sprintf(`(() => {
			const b = document.querySelector('%s').getBoundingClientRect();
			const frame = document.querySelector(".viewport").getBoundingClientRect();
			const by = (length) => Math.max(-150, Math.min(150, length));
			const over = (low, high, from, to) => low < from ? from - low + 30 : high > to ? to - high - 30 : 0;
			const x = over(b.left, b.right, frame.left, frame.right);
			const y = over(b.top, b.bottom, frame.top, Math.min(frame.bottom, innerHeight));
			// One that is within the window, and yet not seen, lies under something.
			if (!x && !y) {
				return {X: by(frame.x + frame.width / 2 - b.x - b.width / 2), Y: by(frame.y + frame.height / 2 - b.y - b.height / 2)};
			}
			return {X: by(x), Y: by(y)};
		})()`, selector))
		// A finger that hardly moves taps.
		if math.Hypot(way.X, way.Y) < 20 {
			break
		}
		before := browser.Eval[string](w.Tab, moved)
		w.Swipe(from, from.By(way.X, way.Y))
		if browser.Eval[string](w.Tab, moved) == before {
			break
		}
	}
	w.Wait(seen)
}

// bringsInSide drags the closer map until one side of an outline is within the
// room of the map, which is inside the padding of its window, or the map goes no
// farther. It drags no farther than that takes: far enough towards a neighbour,
// the things are those of the neighbour.
func (w watched) bringsInSide(outline, side string) {
	w.t.Helper()
	// How far the map has yet to move, and nothing once the side is seen.
	short := fmt.Sprintf(`(() => {
		const o = %s.getBoundingClientRect(), viewport = document.querySelector(".viewport");
		const f = viewport.getBoundingClientRect(), style = getComputedStyle(viewport);
		const by = {left: Math.max(0, f.left + parseFloat(style.paddingLeft) - o.left),
			right: Math.min(0, f.right - parseFloat(style.paddingRight) - o.right),
			bottom: Math.min(0, f.bottom - parseFloat(style.paddingBottom) - o.bottom)}[%q];
		const way = Math.abs(by) <= 2 ? 0 : Math.sign(by) * Math.min(150, Math.abs(by) + 30);
		return %[2]q === "bottom" ? {X: 0, Y: way} : {X: way, Y: 0};
	})()`, outline, side)
	moved := `document.querySelector(".canvas").style.transform`
	from := browser.Point{X: 180, Y: 320}
	for range 10 {
		way := browser.Eval[browser.Point](w.Tab, short)
		if way == (browser.Point{}) {
			break
		}
		before := browser.Eval[string](w.Tab, moved)
		w.Swipe(from, from.By(way.X, way.Y))
		if browser.Eval[string](w.Tab, moved) == before {
			break
		}
	}
	w.Wait(fmt.Sprintf(`(({X, Y}) => !X && !Y)(%s)`, short))
}

func TestEveryThingOfTheLowestRequestIsWithinReachOfAFinger(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	// The requests are alike, so that the lowest has all of it, whichever that is.
	for _, key := range []string{"first", "second", "third"} {
		s.bringsThingsAs(key)
	}
	w := watch(t, s.URL+"/overview")
	w.Phone(360, 640)
	load(w.Tab, `location.assign("/world")`)
	w.Wait(`document.querySelectorAll(".point.placed").length === 15 && ` + rested)
	lowest := browser.Eval[string](w.Tab, `(() => {
		const bottom = (path) => path.getBBox().y + path.getBBox().height;
		return [...document.querySelectorAll(".outlines path")].sort((a, b) => bottom(b) - bottom(a))[0].dataset.of;
	})()`)
	region := fmt.Sprintf(`.region[data-root="%s"]`, lowest)
	near := fmt.Sprintf(`[...document.querySelectorAll('%s .thing')].filter((n) => n.checkVisibility()).length === 5 && `, region) + rested
	goThere := func() {
		t.Helper()
		w.Tap(w.Middle(region + " h2 a"))
		w.Wait(near)
	}
	// Goes there from the whole map, wherever the map was moved to before.
	goAnew := func() {
		t.Helper()
		// A map that was not made larger is whole again once the panel is closed.
		if browser.Eval[bool](w.Tab, `!document.querySelector(".everything").hidden`) {
			w.Tap(w.Middle(".everything a"))
		}
		w.Wait(`document.querySelector(".everything").hidden && ` + rested)
		goThere()
	}

	for _, key := range []string{"", "/check-1", "/check-2", "/open", "/land"} {
		goAnew()
		thing := fmt.Sprintf(`.thing[data-beside="%s%s"]`, lowest, key)
		w.bringsIn(thing)
		w.Tap(w.Middle(thing + " .shape"))
		w.Wait(fmt.Sprintf(`!document.querySelector("body > aside").classList.contains("closed") &&
			document.querySelector("#inspect h3")?.textContent === document.querySelector('%s strong').textContent &&
			document.querySelector("body > aside").getAnimations().length === 0 && `, thing) + rested)
		w.Tap(w.Middle(`body > aside [data-panel="close"]`))
		w.Wait(`document.querySelector("body > aside").classList.contains("closed") && ` + rested)
	}

	goAnew()
	places := fmt.Sprintf(`[...document.querySelectorAll('%s .thing')].map((n) => n.style.left + " " + n.style.top).join()`, region)
	before := browser.Eval[string](w.Tab, places)
	for _, apart := range [][2]float64{{60, 100}, {100, 70}} {
		w.Pinch(w.Middle(fmt.Sprintf(`.point[data-task="%s"] .shape`, lowest)), apart[0], apart[1])
		w.Wait(near)
		if after := browser.Eval[string](w.Tab, places); after != before {
			t.Errorf("a pinch moved the things from %s to %s", before, after)
		}
	}
}

func TestAnOutlineThatReachesPastTheMapIsWithinReachOfAFinger(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	root := s.bringsThingsAs(boxed)
	// With the five above, twenty things: at three abreast they are taller than
	// the room of so short a window, so that their outline has to reach past it.
	for i := 3; i <= 17; i++ {
		s.records(root, fmt.Sprintf("check-%d", i), publish.CheckChange.Name, &changev1.CheckChangeRequest{},
			&changev1.Checked{Result: changev1.Checked_RESULT_PASSED, RunUrl: fmt.Sprintf("%s%d", run, i)})
	}
	w := watch(t, s.URL+"/overview")
	w.Phone(360, 400)
	load(w.Tab, `location.assign("/world")`)
	w.Wait(`document.querySelectorAll(".point.placed").length === 20 && ` + rested)
	w.Tap(w.Middle(".region h2 a"))
	w.Wait(`[...document.querySelectorAll(".region.near .thing")].filter((n) => n.checkVisibility()).length === 20 && ` + rested)

	// The outline that holds its things reaches past all that was arranged, and the
	// map can be moved until that side of it is seen.
	outline := fmt.Sprintf(`document.querySelector('.outlines path[data-of="%s"]')`, boxed)
	past := browser.Eval[bool](w.Tab, fmt.Sprintf(`(() => {
		const b = %s.getBBox();
		return b.y + b.height > document.querySelector(".canvas").offsetHeight;
	})()`, outline))
	if !past {
		t.Fatal("the outline stays within the arrangement, so the test does not try the bound")
	}
	w.bringsInSide(outline, "bottom")
}

func TestTheWorldSaysWhereATextCameFromAndCountsWhatItLeavesOut(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	comment := s.change("ask-7", "Ring twice")
	// A verdict, a pull request and a landing that name nothing make no thing.
	s.records(comment, "open", publish.OpenChange.Name,
		&changev1.OpenChangeRequest{Checked: &changev1.Checked{}}, &changev1.PullRequest{})
	s.records(comment, "land", publish.LandChange.Name, &changev1.LandChangeRequest{},
		&changev1.Landing{Reasons: []string{"not yet"}})
	// A thing shows only the beginning of a long text.
	start := strings.Repeat("ding ", 16)
	s.records(comment, "check", publish.CheckChange.Name, &changev1.CheckChangeRequest{},
		&changev1.Checked{Result: changev1.Checked_RESULT_FAILED, Log: start + "dong"})
	many := s.change("many", "Ring often")
	for i := range 21 {
		s.records(many, fmt.Sprintf("check-%d", i), publish.CheckChange.Name, &changev1.CheckChangeRequest{},
			&changev1.Checked{Result: changev1.Checked_RESULT_PASSED, RunUrl: fmt.Sprintf("%s%d", run, i)})
	}
	s.expect("/world", http.StatusOK, "Comment on GitHub", "It came from a comment on GitHub.",
		"Request, source unknown", "2 things outside Denden not drawn", start+"…")
}
