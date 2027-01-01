//go:build integration

package pages_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/publish"
	reviewing "github.com/davecarr1024/denden/internal/review"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

// rounds adds so many steps under a request. After each seven comes one that owns
// those that follow, as the next round of a change does.
func (s *site) rounds(request string, steps int) {
	s.t.Helper()
	owner := s.change(request, "Keep the "+request+" lamps lit until the last train has left")
	round := []tt.Work{
		tt.Any(develop.WriteChange.Name, &changev1.WriteChangeRequest{}),
		tt.Any(publish.CheckChange.Name, &changev1.CheckChangeRequest{}),
		tt.Any(publish.CheckChange.Name, &changev1.CheckChangeRequest{}),
		tt.Any(reviewing.FindDefects.Name, &reviewv1.FindDefectsRequest{}),
		tt.Any(reviewing.FindSimplifications.Name, &reviewv1.FindSimplificationsRequest{}),
		tt.Any(reviewing.FindDefects.Name, &reviewv1.FindDefectsRequest{}),
		tt.Any(publish.CheckChange.Name, &changev1.CheckChangeRequest{}),
	}
	// The request itself is the first step.
	for i := 1; i < steps; i++ {
		if i%8 != 0 {
			s.submit(owner, fmt.Sprint("step-", i), round[i%8-1])
			continue
		}
		// A next step may ask for all that a round does, which a draft may not. It
		// is the only one that is ready, and so the one that is taken.
		s.submit(owner, fmt.Sprint("next-", i), tt.Any(develop.NextStep.Name, &changev1.NextStepRequest{}))
		owner = s.at(develop.NextStep.Name)
	}
}

// wayTo is JavaScript for where a finger goes to a request: its name where that
// is seen, and else an empty place within its outline.
const wayTo = `((root) => {
	const name = document.querySelector('.region[data-root="' + root + '"] h2 > a:first-child');
	const b = name.getBoundingClientRect();
	const middle = {X: b.x + b.width / 2, Y: b.y + b.height / 2};
	if (b.width > 2 && name.contains(document.elementFromPoint(middle.X, middle.Y))) return middle;
	const canvas = document.querySelector(".canvas").getBoundingClientRect();
	const paths = [...document.querySelectorAll(".outlines path")];
	const path = paths.find((p) => p.dataset.of === root);
	const box = path.getBoundingClientRect();
	for (let y = box.top + 4; y < box.bottom; y += 5) {
		for (let x = box.left + 4; x < box.right; x += 5) {
			const at = document.elementFromPoint(x, y);
			if (!at?.closest(".viewport") || at.closest("a")) continue;
			const point = new DOMPoint((x - canvas.left) / view.scale, (y - canvas.top) / view.scale);
			if (paths.find((p) => p.isPointInFill(point)) === path) return {X: x, Y: y};
		}
	}
	return middle;
})(%q)`

// wrongAboveSteps is JavaScript for what is wrong with the title of a request
// that was gone to: where it stands, and what of its steps and lines meets it.
const wrongAboveSteps = `((root) => {
	const region = document.querySelector('.region[data-root="' + root + '"]');
	const range = document.createRange();
	range.selectNodeContents(region.querySelector("h2 > a:first-child").firstChild);
	const title = [...range.getClientRects()].filter((r) => r.width > 1);
	if (!title.length) return ["the title is not seen"];
	const wrong = [];
	const link = document.querySelector(".everything a").getBoundingClientRect();
	for (const line of title) {
		if (line.left < -1 || line.right > innerWidth + 1 || line.top < -1 || line.bottom > innerHeight + 1) {
			wrong.push("the title is not within the window");
		}
		if (line.left < link.right && link.left < line.right && line.top < link.bottom - 1 && link.top < line.bottom) {
			wrong.push("the title meets Show everything");
		}
	}
	const {left, right, top, bottom} = extents.get(root);
	const seen = room(document.querySelector(".viewport"));
	const head = region.querySelector("h2").getBoundingClientRect().top;
	// The map goes no farther up than to where it ends at the foot of the window.
	const foot = document.querySelector(".canvas").getBoundingClientRect().top + reached().bottom * view.scale;
	const viewport = document.querySelector(".viewport");
	const inside = viewport.getBoundingClientRect().top + parseFloat(getComputedStyle(viewport).paddingTop);
	const ends = head > link.bottom + 4 && Math.abs(foot - inside - seen.height) <= 2;
	if (Math.min(seen.width / (right - left), seen.height / (bottom - top)) < 1 && Math.abs(head - link.bottom - 4) > 2 && !ends) {
		wrong.push("the title is not at the top: " + head + ", the link ends at " + link.bottom);
	}
	const end = Math.max(...title.map((line) => line.bottom));
	for (const n of region.querySelectorAll(".point .shape, .point strong")) {
		const b = n.getBoundingClientRect();
		if (b.width > 2 && b.top < end - 1) wrong.push("a step is not below the title: " + n.closest(".point").dataset.task);
	}
	for (const path of document.querySelectorAll('.wires a[data-of="' + root + '"] path:not(.hit, .head)')) {
		for (let i = 0; i <= 200; i++) {
			const p = path.getPointAtLength(path.getTotalLength() * i / 200).matrixTransform(path.getScreenCTM());
			if (title.some((r) => p.x > r.left && p.x < r.right && p.y > r.top && p.y < r.bottom)) {
				wrong.push("a line runs through the title");
				break;
			}
		}
	}
	return wrong;
})(%q)`

// wrongAside is JavaScript for what is wrong with the requests that stepped back,
// and with those that did not.
const wrongAside = `(() => {
	// How strongly something is seen: pale is a factor on what holds it.
	const opacity = (n) => {
		let seen = 1;
		for (; n; n = n.parentElement) {
			const style = getComputedStyle(n);
			seen *= +style.opacity;
			for (const [, part] of style.filter.matchAll(/opacity\(([\d.]+)\)/g)) seen *= +part;
		}
		return seen;
	};
	const wrong = [];
	for (const region of document.querySelectorAll(".region")) {
		const root = region.dataset.root;
		const path = document.querySelector('.outlines path[data-of="' + root + '"]');
		const points = [...region.querySelectorAll(".point .select")];
		if (!region.classList.contains("aside")) {
			if (points.some((p) => opacity(p) < 1) || opacity(path) < 1) wrong.push(root + " is pale");
			continue;
		}
		if (points.some((p) => opacity(p) > .3)) wrong.push(root + " has steps that are not pale");
		if ([...region.querySelectorAll(".point strong, .point .sign, h2 > a:first-child")].some((n) => opacity(n))) {
			wrong.push(root + " shows names");
		}
		if ([...region.querySelectorAll("h2 .stands")].some((n) => opacity(n) < 1)) wrong.push(root + " has a pale word");
		if (path.matches(".waits, .wrong") !== (opacity(path) === 1)) wrong.push(root + " has the wrong strength of outline");
		for (const shape of region.querySelectorAll(".point .shape")) {
			const b = shape.getBoundingClientRect();
			const at = document.elementFromPoint(b.x + b.width / 2, b.y + b.height / 2);
			if (shape.closest(".point").contains(at)) wrong.push(root + " has a step that can be tapped");
		}
	}
	return wrong;
})()`

// paleStep is JavaScript for a step of a request that stepped back that is seen with
// nothing to tap over it, and where it is, or else a place outside the window. A
// browser takes a finger to a link that is close by, so of all such steps it is
// the one that is farthest from any. It also says which request a tap there goes
// to: one that did not step back, where its outline is there too, and else that of
// the step.
const paleStep = `(() => {
	let found = {At: {X: -1, Y: -1}, Task: "", Own: "", Goes: ""}, most = -1;
	const canvas = document.querySelector(".canvas").getBoundingClientRect();
	const over = (x, y) => {
		const point = new DOMPoint((x - canvas.left) / view.scale, (y - canvas.top) / view.scale);
		return [...document.querySelectorAll(".outlines path:not(.aside)")].find((p) => p.isPointInFill(point))?.dataset.of;
	};
	const linked = (x, y) => !!document.elementFromPoint(x, y)?.closest("a");
	for (const shape of document.querySelectorAll(".region.aside .point .shape")) {
		const b = shape.getBoundingClientRect();
		const x = b.x + b.width / 2, y = b.y + b.height / 2;
		if (!document.elementFromPoint(x, y)?.closest(".viewport") || linked(x, y)) continue;
		let clear = 0;
		while (clear < 32 && Array.from({length: 24}, (_, i) => i * Math.PI / 12).every((angle) =>
			!linked(x + (clear + 4) * Math.cos(angle), y + (clear + 4) * Math.sin(angle)))) clear += 4;
		if (clear > most) {
			most = clear;
			const own = shape.closest(".region").dataset.root;
			found = {At: {X: x, Y: y}, Task: shape.closest(".point").dataset.task, Own: own, Goes: over(x, y) ?? own};
		}
	}
	return found;
})()`

// tapPale taps a step of a request that stepped back, and checks that it is not
// chosen, and which request is then looked at. A step of the request that is
// looked at may be close enough to be chosen instead: that request then stays,
// and its inspector is closed again.
func (w watched) tapPale(looked string) {
	w.t.Helper()
	pale := browser.Eval[struct {
		At              browser.Point
		Task, Own, Goes string
	}](w.Tab, paleStep)
	if pale.At.X < 0 {
		w.t.Fatal("no step of a request that stepped back is seen")
	}
	// A tap on empty space may change nothing, so the click itself is waited for.
	w.Wait(`(() => {
		window.heard = false;
		addEventListener("click", () => { window.heard = true; }, {capture: true, once: true});
		return true;
	})()`)
	w.Tap(pale.At)
	w.Wait(`window.heard && ` + rested)
	chosen := browser.Eval[string](w.Tab, `document.querySelector("body > aside").classList.contains("closed")
		? "" : new URL(location).searchParams.get("id")`)
	goes := pale.Goes
	if chosen != "" {
		goes = looked
		of := browser.Eval[string](w.Tab, fmt.Sprintf(
			`document.querySelector('.point[data-task="' + %q + '"]')?.closest(".region").dataset.root ?? ""`, chosen))
		if of == pale.Own {
			w.t.Errorf("a tap chose %s, of %s, which stepped back", chosen, of)
		}
	}
	if got := browser.Eval[string](w.Tab, `view.root ?? ""`); got != goes {
		w.t.Errorf("after a tap on %s, %q is looked at, not %q", pale.Task, got, goes)
	}
	if chosen == "" {
		return
	}
	// It slides in, and is tapped where it comes to rest.
	w.Wait(`document.querySelector("body > aside").getAnimations().length === 0`)
	w.Tap(w.Middle(`body > aside [data-panel="close"]`))
	w.Wait(`document.querySelector("body > aside").classList.contains("closed") && ` + rested)
}

// paleOverlap is JavaScript for an empty place that is inside both the outline of
// the request that is looked at and that of one that stepped back, or else a
// place outside the window. The pale outline is put first in the document, so
// that it is the one that a tap would find first.
const paleOverlap = `((looked) => {
	const canvas = document.querySelector(".canvas").getBoundingClientRect();
	const frame = document.querySelector(".viewport").getBoundingClientRect();
	const mine = document.querySelector('.outlines path[data-of="' + looked + '"]');
	const empty = (x, y) => {
		const at = document.elementFromPoint(x, y);
		return !!at?.closest(".viewport") && !at.closest("a, summary");
	};
	for (const path of document.querySelectorAll(".outlines path.aside")) {
		for (let y = frame.top + 24; y < Math.min(frame.bottom, innerHeight) - 24; y += 6) {
			for (let x = 12; x < innerWidth - 12; x += 6) {
				const point = new DOMPoint((x - canvas.left) / view.scale, (y - canvas.top) / view.scale);
				if (!path.isPointInFill(point) || !mine.isPointInFill(point) || !empty(x, y)) continue;
				if (![8, 16, 24].every((far) => Array.from({length: 16}, (_, i) => i * Math.PI / 8).every((angle) =>
					!document.elementFromPoint(x + far * Math.cos(angle), y + far * Math.sin(angle))?.closest("a")))) continue;
				path.parentElement.prepend(path);
				return {X: x, Y: y};
			}
		}
	}
	return {X: -1, Y: -1};
})(%q)`

// wrongAtACorner is JavaScript for what is wrong when a round outline reaches
// towards the corner of a neighbour's cell: at a corner of the square around the
// circle, but outside the circle, the neighbour stays as it is.
const wrongAtACorner = `(() => {
	const [looked, other] = scene.regions.map((one) => one.root);
	const region = document.querySelector('.region[data-root="' + other + '"]');
	const at = arranged.centres.get(other), made = cell(other), was = made.round;
	const steps = (by) => {
		region.classList.remove("aside");
		const r = 100, x = at.x - made.rx - by * r, y = at.y - made.ry - by * r;
		stepBack(looked, {left: x - r, right: x + r, top: y - r, bottom: y + r}, true);
		return region.classList.contains("aside");
	};
	const wrong = [];
	for (const round of [true, false]) {
		made.round = round;
		if (!steps(0)) wrong.push("a covered neighbour stays, round: " + round);
		if (steps(.9)) wrong.push("a neighbour outside the circle steps back, round: " + round);
	}
	made.round = was;
	document.querySelectorAll(".aside").forEach((n) => n.classList.remove("aside"));
	return wrong;
})()`

// keyboardSees is JavaScript for whether a step of a request that stepped back is
// seen at full strength while the keyboard is on it.
const keyboardSees = `(() => {
	const link = document.querySelector(".region.aside .point .select");
	link.focus({preventScroll: true});
	const full = getComputedStyle(link).opacity === "1" && getComputedStyle(link.querySelector("strong")).opacity === "1";
	link.blur();
	return full;
})()`

// staysAtTheTop checks, of a request that was gone to and does not fit, that its
// title does not jump when only the height of the window changes, and that a drag
// down leaves no empty band above the map.
func (w watched) staysAtTheTop() {
	w.t.Helper()
	if !browser.Eval[bool](w.Tab, `(() => {
		const {left, right, top, bottom} = extents.get(view.root);
		const seen = room(document.querySelector(".viewport"));
		return Math.min(seen.width / (right - left), seen.height / (bottom - top)) < 1;
	})()`) {
		w.t.Fatal("the request fits the window")
	}
	const title = `document.querySelector(".region.near h2").getBoundingClientRect().top`
	before := browser.Eval[float64](w.Tab, title)
	for _, height := range []int64{784, 844} {
		w.Phone(390, height)
		w.Wait(rested)
		if now := browser.Eval[float64](w.Tab, title); now < before-1 || now > before+1 {
			w.t.Errorf("at a height of %d, the title moved from %f to %f", height, before, now)
		}
	}
	from := browser.Eval[browser.Point](w.Tab, `({X: innerWidth / 2,
		Y: document.querySelector(".viewport").getBoundingClientRect().top + 60})`)
	for range 3 {
		w.Swipe(from, browser.Point{X: from.X, Y: 820})
		w.Wait(rested)
	}
	if !browser.Eval[bool](w.Tab, `document.querySelector(".canvas").getBoundingClientRect().top +
		reached().top * view.scale <= document.querySelector(".everything a").getBoundingClientRect().bottom + 5`) {
		w.t.Error("a drag down leaves an empty band above the map")
	}
}

func TestALargeRequestThatIsGoneToHasItsPlaceToItself(t *testing.T) {
	t.Parallel()
	for window, screen := range map[string]func(*browser.Tab){
		"390 by 844":  onAPhone,
		"1440 by 900": onADesk,
	} {
		t.Run(window, func(t *testing.T) {
			t.Parallel()
			phone := window == "390 by 844"
			s := newSite(t, time.Hour)
			regions := 4
			if !phone {
				// Four requests have so much room there that none may be covered, so
				// more stand beside them.
				s.crowds(16, 14)
				regions += 16
			}
			s.rounds("big", 23)
			s.rounds("small", 7)
			s.rounds("middle", 15)
			// One that waits for the owner.
			s.submit(s.change("asking", "Paint the signs blue"), "ask", tt.Review("draft"))
			w := watch(t, s.URL+"/overview")
			screen(w.Tab)
			load(w.Tab, `location.assign("/world")`)
			w.Wait(fmt.Sprintf(`document.querySelectorAll(".region.placed").length === %d && `, regions) + rested)
			before := browser.Eval[map[string]string](w.Tab, places)
			press := w.Click
			if phone {
				press = w.Tap
			}
			var aside, overlaps int
			var askingAside bool
			for _, request := range []string{"big", "small", "middle", "asking"} {
				press(browser.Eval[browser.Point](w.Tab, fmt.Sprintf(wayTo, request)))
				w.Wait(fmt.Sprintf(`!!document.querySelector('.region.near[data-root="%s"]') && `, request) + rested)
				check := func(what string, got []string) {
					t.Helper()
					if len(got) > 0 {
						t.Errorf("at %s, %s: %q", request, what, got)
					}
				}
				check("the title", browser.Eval[[]string](w.Tab, fmt.Sprintf(wrongAboveSteps, request)))
				var covering []string
				for _, each := range browser.Eval[[]string](w.Tab, fmt.Sprintf(wronglyNamed, "")) {
					if strings.Contains(each, " lies on ") {
						covering = append(covering, each)
					}
				}
				check("the names", covering)
				check("the others", browser.Eval[[]string](w.Tab, wrongAside))
				aside += browser.Eval[int](w.Tab, `document.querySelectorAll(".region.aside").length`)
				askingAside = askingAside || browser.Eval[bool](w.Tab, `!!document.querySelector('.region.aside[data-root="asking"]')`)
				if phone {
					if at := browser.Eval[browser.Point](w.Tab, fmt.Sprintf(paleOverlap, request)); at.X >= 0 {
						overlaps++
						w.Wait(`(() => {
							window.heard = false;
							addEventListener("click", () => { window.heard = true; }, {capture: true, once: true});
							return true;
						})()`)
						w.Tap(at)
						w.Wait(`window.heard && ` + rested)
						if got := browser.Eval[string](w.Tab, `view.root ?? ""`); got != request {
							t.Errorf("a tap where outlines overlap leads from %s to %q", request, got)
						}
					}
				}
				if request == "big" && phone {
					w.Wait(`!!document.querySelector(".region.aside")`)
					if !browser.Eval[bool](w.Tab, keyboardSees) {
						t.Error("a pale step with the keyboard is not seen at full strength")
					}
					w.staysAtTheTop()
					browser.Eval[bool](w.Tab, fmt.Sprintf(`(visit(%q), true)`, request))
					w.Wait(rested)
					w.tapPale(request)
				}
				// The tap on a pale step may have led back already.
				if browser.Eval[bool](w.Tab, `!document.querySelector(".everything").hidden`) {
					press(w.Middle(".everything a"))
				}
				w.Wait(`document.querySelector(".everything").hidden &&
					!document.querySelector(".aside, .point.stepped") &&` + rested)
				w.stayed(before)
			}
			if aside == 0 {
				t.Error("no request ever stepped back")
			}
			if got := browser.Eval[[]string](w.Tab, wrongAtACorner); len(got) > 0 {
				t.Errorf("%q", got)
			}
			if !phone {
				return
			}
			if !askingAside {
				t.Error("the request that waits never stepped back")
			}
			if overlaps == 0 {
				t.Error("no empty place is inside a pale outline and the one that is looked at")
			}

			// A first word that is wider than the window. No request has such a name,
			// so the page is given it.
			word := "W" + strings.Repeat("m", 100)
			browser.Eval[bool](w.Tab, fmt.Sprintf(`(() => {
				const link = document.querySelector('.region[data-root="big"] h2 > a:first-child');
				link.firstChild.textContent = link.dataset.name = %q;
				document.dispatchEvent(new Event("pagechange"));
				return true;
			})()`, word))
			w.Wait(rested)
			browser.Eval[bool](w.Tab, `(visit("big"), true)`)
			w.Wait(`!!document.querySelector('.region.near[data-root="big"]') && ` + rested)
			if got := browser.Eval[[]string](w.Tab, fmt.Sprintf(wrongAboveSteps, "big")); len(got) > 0 {
				t.Errorf("a title of one long word: %q", got)
			}
			w.Wait(fmt.Sprintf(`(() => {
				const link = document.querySelector('.region.near h2 > a:first-child');
				return link.firstChild.textContent.endsWith("…") && link.getAttribute("aria-label").startsWith(%q);
			})()`, word))
		})
	}
}
