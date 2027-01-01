//go:build integration

package pages_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/davecarr1024/denden/internal/testkit/browser"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

// redrawn is JavaScript that draws the map anew with its places and names, after
// something was moved on it.
const redrawn = `(() => { labelled = undefined; place(); return true; })()`

// besideLamps is JavaScript that puts the request that waits right of the one
// that is looked at, clear of it, at the height of the word for the state of a
// step. It returns the step.
const besideLamps = `(() => {
	const point = scene.regions.find((one) => one.root === "lamps").own.at(-1);
	const sign = point.node.querySelector(".sign");
	arranged.centres.set("ask", {x: extents.get("lamps").right + cell("ask").rx + 40,
		y: point.y - point.radius + sign.offsetTop + sign.offsetHeight / 2});
	return point.task;
})()`

// movesWord is JavaScript that moves the word of that step to the middle of the
// request that waits.
const movesWord = `((task) => {
	const point = scene.regions.find((one) => one.root === "lamps").own.find((each) => each.task === task);
	const sign = point.node.querySelector(".sign");
	const middle = point.x - point.node.offsetWidth / 2 + sign.offsetLeft + sign.offsetWidth / 2;
	sign.style.position = "relative";
	sign.style.left = arranged.centres.get("ask").x - middle + "px";
	window.moved = sign;
	return true;
})(%q)`

// atTheCorner is JavaScript that gives both requests straight sides, and puts the
// one that waits where only the square corners of the two would meet.
const atTheCorner = `(() => {
	const {right, bottom} = extents.get("lamps");
	const made = cell("ask");
	arranged.centres.set("ask", {x: right - 4 + made.rx, y: bottom - 4 + made.ry});
	return true;
})()`

// asideAndNamed is JavaScript for whether the request that waits stepped back,
// and how strongly its name is seen.
const asideAndNamed = `(() => {
	const region = document.querySelector('.region[data-root="ask"]');
	return [String(region.classList.contains("aside")), getComputedStyle(region.querySelector("h2 > a:first-child")).opacity];
})()`

// ontoAStep is JavaScript that moves the request that waits so that a part of its
// heading lies on the shape of a step of the one that is looked at, the step that
// is nearest to the middle of the window.
const ontoAStep = `((part) => {
	const away = (b) => Math.hypot(b.x + b.width / 2 - innerWidth / 2, b.y + b.height / 2 - innerHeight / 2);
	const shape = [...document.querySelectorAll('.region[data-root="lamps"] .point .shape')]
		.map((n) => n.getBoundingClientRect()).sort((a, b) => away(a) - away(b))[0];
	const word = document.querySelector(part).getBoundingClientRect();
	const at = arranged.centres.get("ask");
	arranged.centres.set("ask", {x: at.x + (shape.x + shape.width / 2 - word.x - word.width / 2) / view.scale,
		y: at.y + (shape.y + shape.height / 2 - word.y - word.height / 2) / view.scale});
	return true;
})(%q)`

// reachesAStep is JavaScript for whether a tap in the middle of a part of the
// page reaches a step of the request that is looked at.
const reachesAStep = `((part) => {
	const box = document.querySelector(part).getBoundingClientRect();
	const hit = document.elementFromPoint(box.x + box.width / 2, box.y + box.height / 2);
	return !!hit?.closest('.region[data-root="lamps"] .point .select');
})(%q)`

// wordOnAStep is JavaScript for whether the middle of the word of the request
// that waits, where it is tapped, lies on the shape of a step of the one that is
// looked at.
const wordOnAStep = `(() => {
	const word = document.querySelector('.region[data-root="ask"] h2 .stands').getBoundingClientRect();
	const [x, y] = [word.x + word.width / 2, word.y + word.height / 2];
	return [...document.querySelectorAll('.region[data-root="lamps"] .point .shape')]
		.map((n) => n.getBoundingClientRect())
		.some((b) => x > b.left && x < b.right && y > b.top && y < b.bottom);
})()`

func TestARequestThatIsLookedAtGivesWayOnlyWhereItIsDrawn(t *testing.T) {
	t.Parallel()
	for window, screen := range map[string]func(*browser.Tab){
		"390 by 844":  onAPhone,
		"1440 by 900": onADesk,
	} {
		t.Run(window, func(t *testing.T) {
			t.Parallel()
			s := newSite(t, time.Hour)
			lease := s.change("lamps", "Light the lamps at dusk")
			for part := range 3 {
				s.submit(lease, fmt.Sprint("part-", part), tt.Draft(fmt.Sprint("lamp ", part)))
			}
			s.submit(nil, "ask", tt.Review("draft"))
			w := watch(t, s.URL+"/overview")
			screen(w.Tab)
			load(w.Tab, `location.assign("/world")`)
			w.Wait(`document.querySelectorAll(".region.placed").length === 2 && !!document.querySelector("#waits") && ` + rested)
			press := w.Click
			if window == "390 by 844" {
				press = w.Tap
			}
			press(w.Middle(`.region[data-root="lamps"] h2 > a:first-child`))
			w.Wait(`!!document.querySelector('.region.near[data-root="lamps"]') && ` + rested)
			redraw := func() {
				t.Helper()
				browser.Eval[bool](w.Tab, redrawn)
				w.Wait(rested)
			}
			// The first drawing while closer keeps the places, which then stay as
			// they are given.
			redraw()
			expect := func(when string, aside bool) {
				t.Helper()
				got := browser.Eval[[]string](w.Tab, asideAndNamed)
				name := "1"
				if aside {
					name = "0"
				}
				if got[0] != fmt.Sprint(aside) || got[1] != name {
					t.Errorf("%s, stepped back and the strength of the name: %q", when, got)
				}
			}

			// A word that was moved over a neighbour makes it step back.
			step := browser.Eval[string](w.Tab, besideLamps)
			redraw()
			expect("beside", false)
			browser.Eval[bool](w.Tab, fmt.Sprintf(movesWord, step))
			redraw()
			expect("under a word", true)
			browser.Eval[bool](w.Tab, `(window.moved.removeAttribute("style"), true)`)

			// A neighbour in a rounded corner keeps its names.
			browser.Eval[bool](w.Tab, `(cell("lamps").round = cell("ask").round = false, true)`)
			redraw()
			browser.Eval[bool](w.Tab, atTheCorner)
			redraw()
			expect("in a rounded corner", false)

			// The name of a neighbour that lies on a step lets a tap through to it.
			const name = `.region[data-root="ask"] h2 > a:first-child`
			browser.Eval[bool](w.Tab, fmt.Sprintf(ontoAStep, name))
			redraw()
			expect("with its name on a step", true)
			if !browser.Eval[bool](w.Tab, fmt.Sprintf(reachesAStep, name)) {
				t.Error("the name of the request that waits takes the tap from a step")
			}

			// The word of a neighbour that a step covers still leads on.
			const word = `.region[data-root="ask"] h2 .stands`
			browser.Eval[bool](w.Tab, fmt.Sprintf(ontoAStep, word))
			redraw()
			expect("under a step", true)
			if !browser.Eval[bool](w.Tab, wordOnAStep) {
				t.Fatal("the word of the request that waits lies on no step")
			}
			press(w.Middle(word))
			w.Arrives("/for-you")
		})
	}
}
