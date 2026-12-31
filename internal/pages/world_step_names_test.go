//go:build integration

package pages_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

// wronglyNamed is JavaScript for what is wrong with the names of the steps of
// the request that is looked at closely. A name that is cut is wrong unless it
// is the one that may be.
const wronglyNamed = `((mayBeCut) => {
	const region = document.querySelector(".region.near");
	if (!region) return ["no request is looked at closely"];
	const seen = (n) => n.checkVisibility() && n.getBoundingClientRect().width > 1;
	const rects = (node) => {
		const range = document.createRange();
		range.selectNodeContents(node);
		return [...range.getClientRects()];
	};
	const drawn = [...document.querySelectorAll(".point .shape, .point .mark, .point .tried, .point strong, .point .sign, .hex, .thing .shape, .thing strong")]
		.filter(seen).map((n) => ({n, box: n.getBoundingClientRect()}))
		.concat([...document.querySelectorAll(".region h2 a")].filter(seen).flatMap((n) => rects(n.firstChild).map((box) => ({n, box}))));
	const meets = (a, b) => a.left < b.right - 1 && b.left < a.right - 1 && a.top < b.bottom - 1 && b.top < a.bottom - 1;
	return [...region.querySelectorAll(".point:not(.known)")].flatMap((point) => {
		const name = point.querySelector("strong"), text = name.firstChild, wrong = [];
		if (!seen(name)) return ["not seen: " + text.data];
		const box = name.getBoundingClientRect();
		for (const other of drawn) {
			if (other.n !== name && meets(box, other.box)) wrong.push(text.data + " lies on " + (other.n.className || other.n.tagName) + " " + other.n.textContent);
		}
		if (text.data.startsWith(mayBeCut) && mayBeCut) return wrong;
		if (text.data.includes("…") || name.scrollHeight > name.clientHeight + 1 || name.scrollWidth > name.clientWidth + 1) wrong.push("cut: " + text.data);
		if (box.height > 2.6 * parseFloat(getComputedStyle(name).fontSize) * new DOMMatrix(getComputedStyle(document.querySelector(".canvas")).transform).a) wrong.push("over two lines: " + text.data);
		for (const word of text.data.matchAll(/\S+/g)) {
			const range = document.createRange();
			range.setStart(text, word.index);
			range.setEnd(text, word.index + word[0].length);
			if (range.getClientRects().length > 1) wrong.push("broken: " + word[0]);
		}
		return wrong;
	});
})(%q)`

// crowds adds so many requests of so many steps that the map has no room to
// name every step.
func (s *site) crowds(requests, steps int) {
	s.t.Helper()
	for i := range requests {
		s.submit(nil, fmt.Sprintf("crowd-%d", i), tt.Draft(fmt.Sprint("crowd", i)))
	}
	for i := range requests {
		lease := s.take("ann")
		for j := range steps {
			s.submit(lease, fmt.Sprint("part-", j), tt.Draft(fmt.Sprint(i, "-", j)))
		}
	}
}

// looksAt goes to the request from the box, by its name, or on a map that is
// drawn smaller by one of its shapes, and closes what that opens.
func (w watched) looksAt(press func(watched, string)) {
	w.t.Helper()
	if browser.Eval[bool](w.Tab, `!!document.querySelector(".canvas.far")`) {
		press(w, fmt.Sprintf(`.point[data-task="%s/open"] .shape`, boxed))
		w.Wait(`!document.querySelector("body > aside").classList.contains("closed") && ` + rested)
		w.Press("\u001b")
		w.Wait(`!!document.querySelector("body > aside.closed") && ` + rested)
	} else {
		press(w, fmt.Sprintf(`.region[data-root="%s"] h2 a`, boxed))
	}
	w.Wait(`!!document.querySelector(".region.near") && ` + rested)
}

// lookingAtSteps shows a crowded map with a request of five steps, and the step
// that is added to it, if any.
func lookingAtSteps(t *testing.T, name string, screen func(*browser.Tab), add ...tt.Work) (watched, func(tt.Work)) {
	t.Helper()
	s := newSite(t, time.Hour)
	root := s.bringsThingsAs(boxed)
	for i, work := range add {
		s.submit(root, fmt.Sprint("added-", i), work)
	}
	if name == "phone" {
		s.crowds(6, 11)
	} else {
		s.crowds(16, 14)
	}
	w := watch(t, s.URL+"/overview")
	screen(w.Tab)
	load(w.Tab, `location.assign("/world")`)
	w.Wait(`!!document.querySelector(".point.nameless") && ` + rested)
	return w, func(work tt.Work) { s.submit(root, "extra", work) }
}

func TestEveryStepThatIsLookedAtCloselyHasItsWholeName(t *testing.T) {
	t.Parallel()
	for name, screen := range map[string]func(*browser.Tab){"desk": onADesk, "phone": onAPhone} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w, comes := lookingAtSteps(t, name, screen)
			press := func(w watched, selector string) { w.Click(w.Middle(selector)) }
			if name == "phone" {
				press = func(w watched, selector string) { w.Tap(w.Middle(selector)) }
			}
			check := func(when string) {
				t.Helper()
				if got := browser.Eval[[]string](w.Tab, fmt.Sprintf(wronglyNamed, "")); len(got) > 0 {
					t.Errorf("%s: %q", when, got)
				}
			}
			before := browser.Eval[map[string]string](w.Tab, places)
			w.looksAt(press)
			check("at first")
			press(w, "[data-everything]")
			w.Wait(`!document.querySelector(".viewport.closer") && !document.querySelector(".point.stepped") && ` + rested)
			w.stayed(before)

			w.looksAt(press)
			comes(tt.Any(publish.CheckChange.Name, &changev1.CheckChangeRequest{}))
			w.Wait(fmt.Sprintf(`!!document.querySelector('.region.near [data-task="%s/extra"]') && `, boxed) + rested)
			check("with a new step")
		})
	}
}

func TestAStepNamedByOneVeryLongWordStaysInTwoLines(t *testing.T) {
	t.Parallel()
	word := "Pneumono" + strings.Repeat("ultramicroscopic", 10)
	w, _ := lookingAtSteps(t, "phone", onAPhone, tt.Any(publish.CheckChange.Name, &changev1.CheckChangeRequest{}))
	w.looksAt(func(w watched, selector string) { w.Tap(w.Middle(selector)) })
	// A step is named after its contract, and no contract has such a name. So the
	// page is given it, and draws its map with it anew.
	browser.Eval[bool](w.Tab, fmt.Sprintf(`(() => {
		const name = document.querySelector('[data-task="%s/added-0"] strong');
		name.textContent = name.dataset.name = %q;
		document.dispatchEvent(new Event("pagechange"));
		return true;
	})()`, boxed, word))
	w.Wait(rested)
	if got := browser.Eval[[]string](w.Tab, fmt.Sprintf(wronglyNamed, "Pneumono")); len(got) > 0 {
		t.Errorf("%q", got)
	}
	// All of it is there for a mouse that rests on it and a screen reader.
	w.Wait(fmt.Sprintf(`(() => {
		const link = document.querySelector('[data-task="%s/added-0"] .select'), name = link.querySelector("strong");
		return name.textContent === %q && link.title === %[2]q &&
			name.offsetHeight <= 2.6 * parseFloat(getComputedStyle(name).fontSize);
	})()`, boxed, word))
}
