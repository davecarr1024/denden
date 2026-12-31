//go:build integration

package pages_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/durationpb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

// onBothScreens runs a test by mouse at a desk and by touch on a phone.
func onBothScreens(t *testing.T, run func(t *testing.T, screen func(*browser.Tab), press func(watched, string))) {
	t.Helper()
	t.Run("desk", func(t *testing.T) {
		t.Parallel()
		run(t, onADesk, func(w watched, selector string) { w.Click(w.Middle(selector)) })
	})
	t.Run("phone", func(t *testing.T) {
		t.Parallel()
		run(t, onAPhone, func(w watched, selector string) { w.Tap(w.Middle(selector)) })
	})
}

// planned claims a task under a plan, once it can be taken.
func (s *site) planned(worker string) *taskv1.Lease {
	s.t.Helper()
	return s.plannedUnder(worker, look)
}

// plannedUnder is planned for a task of any contract.
func (s *site) plannedUnder(worker, contract string) *taskv1.Lease {
	s.t.Helper()
	var lease *taskv1.Lease
	eventually.Within(s.t, limit, "the pause before another try to end", func() error {
		claimed, err := s.tasks.Claim(s.t.Context(), connect.NewRequest(&taskv1.ClaimRequest{
			Worker: worker, Offers: []*taskv1.Offer{{
				Contract: contract, ContractVersion: 1, Implementation: "pen", ImplementationVersion: "v2", Quota: "pen-plan",
			}},
		}))
		if err != nil {
			return err
		}
		if lease = claimed.Msg.Lease; lease == nil {
			return errors.New("there is no task yet")
		}
		return nil
	})
	return lease
}

func TestATaskThatWasTriedMoreThanOnceSaysSo(t *testing.T) {
	t.Parallel()
	onBothScreens(t, func(t *testing.T, screen func(*browser.Tab), press func(watched, string)) {
		s := newSite(t, time.Hour)
		// Each still runs, and so has its name. Each is taken before the next is
		// there, so that no claim finds another.
		s.submit(nil, "three", tt.Look("rail"))
		for range 2 {
			s.finish(&taskv1.FinishRequest{
				Lease:  s.planned("ann"),
				Result: &taskv1.FinishRequest_RetryBecause{RetryBecause: "the pen broke"},
			})
		}
		s.planned("ann")
		s.submit(nil, "refused", tt.Look("road"))
		s.finish(&taskv1.FinishRequest{Lease: s.planned("bob"), Result: &taskv1.FinishRequest_Postpone{Postpone: &taskv1.Postponement{
			Delay: durationpb.New(time.Millisecond), WaitingFor: "the limit to reset", QuotaLimited: true,
		}}})
		s.planned("bob")
		s.submit(nil, "one", tt.Look("sea"))
		s.planned("cat")

		w := watch(t, s.URL+"/overview")
		screen(w.Tab)
		load(w.Tab, `location.assign("/world")`)
		w.Wait(`document.querySelectorAll(".point.placed").length === 3 && ` + rested)
		for task, mark := range map[string]string{"three": "3×", "refused": "2×"} {
			// The mark is at the upper left of its shape, on no name and no sign,
			// and a screen reader is told in words.
			w.Wait(fmt.Sprintf(`(() => {
				const point = document.querySelector('.point[data-task="%s"]'), tried = point.querySelector(".tried");
				const a = tried.getBoundingClientRect(), b = point.querySelector(".shape").getBoundingClientRect();
				return tried.checkVisibility() && tried.textContent === %q && a.right < b.x + b.width / 2 && a.top < b.y &&
					point.querySelector(".select").textContent.includes(%q) &&
					[...document.querySelectorAll(".point strong, .point .sign, .region h2 a")].every((words) => {
						const c = words.getBoundingClientRect();
						return a.right <= c.left || c.right <= a.left || a.bottom <= c.top || c.bottom <= a.top;
					});
			})()`, task, mark, mark[:1]+" tries"))
		}
		w.Wait(`!document.querySelector('.point[data-task="one"] .tried') &&
			!document.querySelector('.point[data-task="one"] .select').textContent.includes("tries")`)

		open := func(task string) {
			t.Helper()
			press(w, fmt.Sprintf(`.point[data-task="%s"] .shape`, task))
			w.Wait(fmt.Sprintf(`document.querySelector("#inspect h3")?.textContent === %q &&
				document.querySelector("body > aside").getAnimations().length === 0 && `, task) + rested)
		}
		listed := func(heading string, count int) {
			t.Helper()
			w.Wait(fmt.Sprintf(`[...document.querySelectorAll("#inspect h4")].some((h) => h.textContent === %q) &&
				[...document.querySelectorAll("#inspect p")].filter((p) => p.textContent.startsWith("#")).length === %d`, heading, count))
		}
		shut := func() {
			t.Helper()
			press(w, `body > aside [data-panel="close"]`)
			w.Wait(`document.querySelector("body > aside").classList.contains("closed") && ` + rested)
		}
		open("three")
		listed("Tries", 3)
		w.inspects("#1 · failed: the pen broke", "#2 · failed: the pen broke", "#3 · active", "pen v2", "took ")
		shut()
		open("refused")
		listed("Tries", 2)
		w.inspects("#1 · postponed, because the plan was used up: the limit to reset", "#2 · active")
		w.Wait(`!document.getElementById("inspect").innerText.includes("failed")`)
		shut()
		open("one")
		listed("Attempts", 1)
	})
}

func TestTheSelectedTaskKeepsItsMarkWhereNamesAreHidden(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	// Much work, so that a phone hides the names. Two parts of the first request
	// were tried twice, and wait.
	// Each request is taken before any has parts, which a claim could find.
	var leases []*taskv1.Lease
	for i := range 4 {
		request := fmt.Sprint("request-", i)
		s.submit(nil, request, tt.Draft(request))
		leases = append(leases, s.take("ann"))
	}
	for i, lease := range leases {
		if i == 0 {
			for _, part := range []string{"one", "two"} {
				// A draft, which has no effects, may ask only for work without any.
				s.submit(lease, part, tt.Draft(part))
				s.finish(&taskv1.FinishRequest{
					Lease:  s.plannedUnder("bob", draft),
					Result: &taskv1.FinishRequest_RetryBecause{RetryBecause: "the pen broke"},
				})
				s.finish(&taskv1.FinishRequest{Lease: s.plannedUnder("bob", draft), Result: &taskv1.FinishRequest_Postpone{Postpone: &taskv1.Postponement{
					Delay: durationpb.New(time.Hour), WaitingFor: "rain",
				}}})
			}
		}
		for j := range 30 {
			s.submit(lease, fmt.Sprint("part-", j), tt.Draft(fmt.Sprint(i, "-", j)))
		}
	}

	w := watch(t, s.URL+"/overview")
	onAPhone(w.Tab)
	load(w.Tab, `location.assign("/world?id=request-0/one")`)
	w.Wait(`document.querySelectorAll(".point.placed").length === 126 && ` + rested)
	w.Wait(`(() => {
		const point = (task) => document.querySelector('.point[data-task="request-0/' + task + '"]');
		const hidden = (task) => point(task).querySelector("strong").getBoundingClientRect().width <= 1;
		const mark = point("one").querySelector(".tried"), other = point("two").querySelector(".tried");
		return point("one").classList.contains("chosen") && hidden("one") && hidden("two") &&
			mark.checkVisibility() && mark.textContent === "2×" && mark.getBoundingClientRect().height >= 12 &&
			other.textContent === "2×" && !other.checkVisibility();
	})()`)

	// The legend says what the mark and the hollow shape mean.
	w.Tap(w.Middle(".key summary"))
	w.Wait(`(() => { const said = [...document.querySelectorAll(".legend li")].map((li) => li.innerText.replace(/\s+/g, ""));
		return said.includes("2×neededmorethanonetry") && said.includes("‖heldup") && !said.join().includes("blocked") })()`)
}

func TestTheThingsOfAnEndedRequestAreNoLargerThanItsTasks(t *testing.T) {
	t.Parallel()
	onBothScreens(t, func(t *testing.T, screen func(*browser.Tab), press func(watched, string)) {
		s := newSite(t, time.Hour)
		s.bringsThings()
		_, err := s.tasks.Cancel(t.Context(), connect.NewRequest(&taskv1.CancelRequest{Id: boxed, Reason: "enough"}))
		s.must(err)
		s.submit(nil, "job", tt.Look("rail"))
		s.claim("ann")

		w := watch(t, s.URL+"/overview")
		screen(w.Tab)
		load(w.Tab, `location.assign("/world")`)
		w.Wait(`document.querySelectorAll(".point.placed").length === 6 && ` + rested)
		mark := fmt.Sprintf(`document.querySelector('[data-task="%s/open"] .mark')`, boxed)
		w.Wait(mark + `.checkVisibility()`)

		press(w, `.region[data-ended] h2 a`)
		w.Wait(`[...document.querySelectorAll(".region.near[data-ended] .thing")].filter((n) => n.checkVisibility()).length === 5 && ` + rested)
		w.Wait(`(() => {
			const widths = (selector) => [...document.querySelectorAll(selector)].map((n) => n.offsetWidth);
			const tasks = widths(".region[data-ended] .point .shape");
			return Math.max(...widths(".region[data-ended] .thing .shape")) <= Math.min(...tasks) &&
				Math.max(...tasks) < Math.min(...widths(".region:not([data-ended]) .point .shape"));
		})()`)
		// Beside the things their number is not shown, and is still said.
		w.Wait(fmt.Sprintf(`!%s.checkVisibility() &&
			document.querySelector('[data-task="%s/open"] .select').textContent.includes("1 thing outside Denden")`, mark, boxed))
	})
}

func TestANewTaskLeavesTheThingsWhereTheyWerePut(t *testing.T) {
	t.Parallel()
	onBothScreens(t, func(t *testing.T, screen func(*browser.Tab), press func(watched, string)) {
		s := newSite(t, time.Hour)
		root := s.bringsThingsAs(boxed)
		w := watch(t, s.URL+"/overview")
		screen(w.Tab)
		load(w.Tab, `location.assign("/world")`)
		w.Wait(`document.querySelectorAll(".point.placed").length === 5 && ` + rested)
		press(w, `.region h2 a`)
		const seen = `[...document.querySelectorAll(".region.near .thing")].filter((n) => n.checkVisibility()).length === 5 && `
		w.Wait(seen + rested)
		// Where each thing stands from its task.
		const offsets = `Object.fromEntries([...document.querySelectorAll(".thing")].map((n) => {
			const by = document.querySelector('.point[data-task="' + n.dataset.beside + '"]');
			return [n.dataset.thing, [parseFloat(n.style.left) - parseFloat(by.style.left), parseFloat(n.style.top) - parseFloat(by.style.top)]];
		}))`
		browser.Eval[any](w.Tab, `void (window.before = `+offsets+`)`)

		s.submit(root, "extra", tt.Look("rail"))
		w.Wait(`document.querySelectorAll(".point.placed").length === 6 && ` + seen + rested)
		// Each stays, unless the new task or the title has its place now.
		w.Wait(fmt.Sprintf(`(() => {
			const now = %s, extra = document.querySelector('.point[data-task="%s/extra"]'), title = document.querySelector(".region h2");
			const x = parseFloat(extra.style.left), y = parseFloat(extra.style.top);
			const bottom = parseFloat(title.style.top) + title.offsetHeight;
			let kept = 0;
			const all = [...document.querySelectorAll(".thing")].every((thing) => {
				const [was, is] = [window.before[thing.dataset.thing], now[thing.dataset.thing]];
				if (was[0] === is[0] && was[1] === is[1]) return ++kept > 0;
				const by = document.querySelector('.point[data-task="' + thing.dataset.beside + '"]');
				const cx = parseFloat(by.style.left) + was[0], cy = parseFloat(by.style.top) + was[1];
				const w = thing.offsetWidth / 2, h = thing.offsetHeight / 2;
				return cy - h < bottom || (cx - w < x + extra.offsetWidth / 2 && cx + w > x - extra.offsetWidth / 2 &&
					cy - h < y + extra.offsetHeight && cy + h > y - extra.offsetHeight);
			});
			return all && kept > 0;
		})()`, offsets, boxed))
		// The title, with the counts that it has now, lies on none of them.
		w.Wait(`(() => {
			const a = document.querySelector(".region.near h2").getBoundingClientRect();
			return [...document.querySelectorAll(".region.near .thing")].every((thing) => {
				const b = thing.getBoundingClientRect();
				return a.right <= b.left || b.right <= a.left || a.bottom <= b.top || b.bottom <= a.top;
			});
		})()`)
	})
}
