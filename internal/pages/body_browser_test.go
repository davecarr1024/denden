//go:build integration

package pages_test

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/plans"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

const (
	// nothingOnAnother is JavaScript for whether no request lies on the body of
	// the project, and none on another, as they are arranged.
	nothingOnAnother = `(() => {
		const all = scene.regions.map(({root}) => ({...arranged.centres.get(root), ...arranged.radii.get(root)}));
		const {x, y, r} = arranged.core;
		all.push({x, y, rx: r, ry: r, round: true});
		return all.every((a, i) => all.slice(i + 1).every((b) => a.round && b.round
			? Math.hypot(a.x - b.x, a.y - b.y) >= a.rx + b.rx
			: Math.abs(a.x - b.x) >= a.rx + b.rx || Math.abs(a.y - b.y) >= a.ry + b.ry));
	})()`
	// goalAt is JavaScript for where the middle of the body is in the window.
	goalAt = `(() => {
		const box = document.querySelector(".core .goal").getBoundingClientRect();
		return [box.x + box.width / 2, box.y + box.height / 2];
	})()`
	// stemsFromBranches is JavaScript for whether a request chosen from a row has
	// a stem that begins at the edge of the end of its branch, drawn below all
	// ends, branches and the center, and one by hand has none.
	stemsFromBranches = `(() => {
		const ends = [...document.querySelectorAll(".core .end")];
		const stem = (id) => document.querySelector('.core .stem[data-of="' + id + '"]');
		const below = (node) => [...document.querySelectorAll(".core :is(.branch, circle, text)")]
			.every((other) => node.compareDocumentPosition(other) & Node.DOCUMENT_POSITION_FOLLOWING);
		return ends.length === 7 && !stem("job-0") && [1, 2].every((row) => {
			const path = stem("next-" + row + "-change");
			if (!path) return false;
			const [x, y] = path.getAttribute("d").slice(1).split("Q")[0].split(" ").map(Number);
			const end = ends[row - 1];
			const far = Math.hypot(x - end.getAttribute("cx"), y - end.getAttribute("cy"));
			return Math.abs(far - end.getAttribute("r")) < .1 && below(path);
		});
	})()`
	// panelHas is JavaScript for whether the open panel has this heading.
	panelHas = `document.querySelector("body > aside:not(.closed) #inspect h3")?.textContent === `
	// idleAboveTheBody is JavaScript for whether the words that nothing runs and
	// why are seen above the body, apart from it.
	idleAboveTheBody = `(() => {
		const words = document.querySelector(".map .idle");
		const circles = [...document.querySelectorAll(".core circle")];
		if (!words?.checkVisibility() || !words.innerText.includes("Nothing running") || circles.length !== 8) return false;
		const box = words.getBoundingClientRect();
		return box.height > 20 && box.top >= 0 && circles.every((c) => {
			const at = c.getBoundingClientRect();
			return at.width > 0 && at.top >= box.bottom && at.bottom <= innerHeight;
		});
	})()`
)

// worldWithAPlan serves the world over a plan of seven rows, with so many
// requests, the first two of which were chosen from the first two rows. They are
// there once arrived says so.
func worldWithAPlan(t *testing.T, requests int) (string, *atomic.Bool) {
	t.Helper()
	order, stands := planOrderHead, planStandsHead
	for i := range 7 {
		order += fmt.Sprintf("| %d. A row of the plan %d | It delivers thing %d. | Try. |\n", i+1, i+1, i+1)
		stands += fmt.Sprintf("| %d. Row %d | | A step that is under way | |\n", i+1, i+1)
	}
	work := plannedWork{arrived: &atomic.Bool{}}
	for i := range min(requests, 2) {
		work.chose(t, fmt.Sprintf("next-%d", i+1), "A chosen request", quoting("roadmap.md", fmt.Sprintf("It delivers thing %d.", i+1)))
	}
	for i := range max(requests-2, 0) {
		work.open = append(work.open, asking(t, fmt.Sprintf("job-%d", i), "By hand", taskv1.State_STATE_READY))
	}
	work.open, work.later = nil, work.open
	return namedServer(t, pagesOfWork(planDocuments(t, order, stands), work)), work.arrived
}

// namedServer serves the pages to a browser, which names nobody, as who may act
// here, as the proxy does.
func namedServer(t *testing.T, pages http.Handler) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Header.Set("Tailscale-User-Login", "ann")
		pages.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	return server.URL + "/world"
}

func TestTheBodyOfTheProjectStaysInTheMiddleOnAPhone(t *testing.T) {
	t.Parallel()
	for _, requests := range []int{2, 11} {
		bodyStays(t, requests, true)
	}
}

func TestTheBodyOfTheProjectStaysInTheMiddleOnADesktop(t *testing.T) {
	t.Parallel()
	for _, requests := range []int{2, 11} {
		bodyStays(t, requests, false)
	}
}

// bodyStays sees requests come to the body and end again.
func bodyStays(t *testing.T, requests int, touch bool) {
	t.Helper()
	url, arrived := worldWithAPlan(t, requests)
	w := watch(t, url)
	if touch {
		w.Phone(390, 844)
	} else {
		w.Resize(1440, 900)
	}
	alone := idleAboveTheBody + " && " + rested
	w.Wait(alone)
	before := browser.Eval[[]float64](w.Tab, goalAt)
	stayed := func(when string) {
		now := browser.Eval[[]float64](w.Tab, goalAt)
		if math.Abs(now[0]-before[0]) > 1.5 || math.Abs(now[1]-before[1]) > 1.5 {
			t.Errorf("%s, with %d requests, the body is at %v, and was at %v", when, requests, now, before)
		}
	}

	arrived.Store(true)
	w.Wait(fmt.Sprintf(`document.querySelectorAll(".region.placed").length === %d && `, requests) +
		nothingOnAnother + " && " + stemsFromBranches + " && " + rested)
	stayed("after requests came")

	// The address names a selected task, which these stand-ins forget as it ends.
	browser.Eval[any](w.Tab, `void history.replaceState(history.state, "", "/world")`)
	arrived.Store(false)
	w.Wait(`!document.querySelector(".region") && ` + alone)
	stayed("after the last one ended")
}

// A hand opens an end and the center, goes from a row to its request and back,
// and closes the panel again.
func TestTheBodyOpensBesideTheMap(t *testing.T) {
	t.Parallel()
	for _, touch := range []bool{true, false} {
		url, arrived := worldWithAPlan(t, 3)
		arrived.Store(true)
		w := watch(t, url)
		if touch {
			w.Phone(390, 844)
		} else {
			w.Resize(1440, 900)
		}
		press := func(selector string) {
			t.Helper()
			// Neither the map nor the panel is still on its way.
			w.Wait(rested + ` && document.getAnimations().every((a) => a.animationName !== "slide")`)
			if touch {
				w.Tap(w.Middle(selector))
			} else {
				w.Click(w.Middle(selector))
			}
		}
		const (
			second = `.branches a[data-number="2"]`
			row    = panelHas + `"2. A row of the plan 2" && location.hash === "#plan:2"`
			closed = `document.querySelector("body > aside").classList.contains("closed") && !location.hash`
		)
		w.Wait(`document.querySelectorAll(".region.placed").length === 3 && ` + rested)

		press(second)
		w.Wait(row + ` && document.querySelector(".core .chosen").dataset.plan === "plan:2"` +
			` && document.querySelector("#inspect").innerText.includes("A step that is under way")`)
		press(`#inspect a[href="#next-2-change"]`)
		w.Wait(`document.querySelector("#inspect").innerText.includes("Row of the plan: 2.")`)
		press(`#inspect a[href="#plan:2"]`)
		w.Wait(row)
		press(`body > aside [data-panel="close"]`)
		w.Wait(closed + ` && document.activeElement.matches('` + second + `')`)

		press(second)
		w.Wait(row)
		w.Press("\u001b")
		w.Wait(closed + ` && document.activeElement.matches('` + second + `')`)

		press(second)
		w.Wait(row + ` && history.state?.panel`)
		browser.Eval[any](w.Tab, `void history.back()`)
		w.Wait(closed + ` && document.activeElement.matches('` + second + `')`)

		press(`.branches .goal`)
		w.Wait(panelHas + `"The goal" && document.querySelector("#inspect").innerText.includes(` +
			`"3 requests now, 1 of them with no recorded place")`)
		// The last request ends, and the panel stays.
		arrived.Store(false)
		w.Wait(panelHas + `"The goal" && document.querySelector("#inspect").innerText.includes("0 requests now")`)

		// Loading the address anew opens it again.
		again := watch(t, url+"#plan:0")
		again.Wait(panelHas + `"The goal" && location.hash === "#plan:0"`)
	}
}

func TestFarOutATapOnTheBodyOpensTheCenterAndStaysThere(t *testing.T) {
	t.Parallel()
	url, _ := worldWithAPlan(t, 0)
	w := watch(t, url)
	w.Resize(1440, 900)
	w.Wait(idleAboveTheBody + " && " + rested)
	w.Press("-")
	w.Wait(farthestOut)
	w.Click(w.Middle(`.branches a[data-number="1"]`))
	w.Wait(panelHas + `"The goal" && ` + farthestOut)
}

// A request that was not chosen from a row says so in its panel.
func TestARequestWithoutARowSaysSo(t *testing.T) {
	t.Parallel()
	url, arrived := worldWithAPlan(t, 3)
	arrived.Store(true)
	w := watch(t, url)
	w.Resize(1440, 900)
	w.Wait(`document.querySelectorAll(".region.placed").length === 3 && ` + rested)
	w.Click(w.Middle(`.point[data-task="job-0"] .shape`))
	w.Wait(`document.querySelector("body > aside:not(.closed) #inspect")?.innerText.includes("No recorded place in the plan")`)
}

func TestTheBodyAloneZoomsOutAndBack(t *testing.T) {
	t.Parallel()
	for _, touch := range []bool{true, false} {
		url, _ := worldWithAPlan(t, 0)
		w := watch(t, url)
		if touch {
			w.Phone(390, 844)
		} else {
			w.Resize(1440, 900)
		}
		w.Wait(idleAboveTheBody + " && " + rested)
		if touch {
			w.Pinch(w.Middle(".viewport"), 300, 40)
		} else {
			at := w.Middle(".viewport")
			for range 5 {
				w.Wheel(at, 100)
			}
		}
		w.Wait(farthestOut + ` && document.querySelector(".project-name").checkVisibility()`)
		if touch {
			w.Pinch(w.Middle(".viewport"), 100, 239)
		} else {
			at := w.Middle(".viewport")
			for range 4 {
				w.Wheel(at, -100)
			}
		}
		w.Wait(`!document.querySelector(".canvas.farther") && ` + idleAboveTheBody + " && " + rested)
		end := w.Middle(`.branches a[data-number="1"]`)
		if touch {
			w.Tap(end)
		} else {
			w.Click(end)
		}
		w.Wait(panelHas + `"1. A row of the plan 1" && location.pathname === "/world"`)
	}
}

// documented is a scheduler that also checked the documents of a plan.
type documented struct {
	taskv1connect.TaskServiceClient
	docs *shelf
}

func (d documented) Get(ctx context.Context, r *connect.Request[taskv1.GetRequest]) (*connect.Response[taskv1.GetResponse], error) {
	if r.Msg.Id == d.docs.checkedBy {
		return checked{shelf: d.docs}.Get(ctx, r)
	}
	return d.TaskServiceClient.Get(ctx, r)
}

func TestWhatHasEndedMakesNoRunningRequestSmaller(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	s.submit(nil, "job", tt.Look("rail"))
	s.claim("ann")
	docs := planDocuments(t, planOrderText, planStandsText)
	api := pages.API{Tasks: documented{s.tasks, docs}, Knowledge: docs, Views: s.views, Holdings: s.tasks.Holdings}
	api.Plans = plans.NewService(dbtest.New(t), slog.New(slog.DiscardHandler))
	server := httptest.NewServer(pages.Handler(api, "denden", "", nil))
	t.Cleanup(server.Close)

	// How large the running request is drawn, and which of its names are seen.
	const drawn = `JSON.stringify([...document.querySelectorAll('.region[data-root="job"] :is(.shape, h2 a, .point strong, .point .sign)')]
		.map((n) => [n.textContent, Math.round(n.getBoundingClientRect().width), n.offsetWidth > 1]))`
	look := func(regions int) string {
		w := watch(t, server.URL+"/world")
		w.Phone(390, 844)
		w.Wait(fmt.Sprintf(`!!document.querySelector(".core .goal") && document.querySelectorAll(".region.placed").length === %d && `,
			regions) + nothingOnAnother + " && " + rested)
		return browser.Eval[string](w.Tab, drawn)
	}
	alone := look(1)
	for i := range 8 {
		key := fmt.Sprintf("ended-%d", i)
		// Of another name: one that two requests share is drawn with room for the
		// identifier that tells them apart.
		s.submit(nil, key, tt.Study("sea"))
		_, err := s.tasks.Cancel(t.Context(), connect.NewRequest(&taskv1.CancelRequest{Id: key, Reason: "Not wanted."}))
		s.must(err)
	}
	if among := look(9); among != alone {
		t.Errorf("among ended requests the running one is drawn as %s, and alone as %s", among, alone)
	}
}

func TestAWheelOnTheWordsThatNothingRunsZoomsTheMap(t *testing.T) {
	t.Parallel()
	url, _ := worldWithAPlan(t, 0)
	w := watch(t, url)
	w.Resize(1440, 900)
	w.Wait(idleAboveTheBody + " && " + rested)
	const opacity = `getComputedStyle(document.querySelector(".map .idle")).opacity`
	w.Wheel(w.Middle(".map .idle .nothing"), -100)
	w.Wait(`!!document.querySelector(".viewport.closer") && ` + opacity + ` === "0"`)
	w.Press("\u001b")
	w.Wait(`!document.querySelector(".viewport.closer") && ` + opacity + ` === "1" && ` + rested)
	w.Wheel(w.Middle(".map .idle .nothing"), 100)
	w.Wait(`!!document.querySelector(".canvas.farther")`)
}

func TestWithoutAPlanTheWorldHasNoBody(t *testing.T) {
	t.Parallel()
	work := plannedWork{open: []*taskv1.Task{asking(t, "job", "By hand", taskv1.State_STATE_READY)}}
	w := watch(t, namedServer(t, pagesOfWork(planDocuments(t, "## Other\n", planStandsText), work)))
	w.Wait(`!!document.querySelector(".region.placed") && !document.querySelector(".core, .branches")`)
}

// The name of the project shows before the farthest view, - goes there from
// halfway, and the word that a request waits is clear of its question.
func TestFromHalfwayTheWorldGoesOnToItsFarthestView(t *testing.T) {
	t.Parallel()
	_, url := ofAProject(t)
	w := watch(t, url)
	w.Resize(1440, 900)
	w.Wait(`document.querySelectorAll(".point.placed").length === 7 && ` + rested)
	at := w.Middle(".viewport")
	w.Wheel(at, 100)
	w.Wheel(at, 100)
	w.Wait(`+document.querySelector(".canvas").style.getPropertyValue("--away") > .6 && ` +
		`+getComputedStyle(document.querySelector(".project-name")).opacity > 0`)
	w.Press("-")
	w.Wait(farthestOut + ` && (() => {
		const word = document.querySelector('.region[data-root="ask"] a.stands').getBoundingClientRect();
		const sign = document.querySelector(".point.asks .halo").getBoundingClientRect();
		return word.bottom <= sign.top - 5 || word.top >= sign.bottom + 5;
	})()`)
}

func TestAPageThatIsShownAgainForgetsTheFingers(t *testing.T) {
	t.Parallel()
	s, url := ofAProject(t)
	w := watch(t, url)
	w.Phone(390, 844)
	w.Wait(`document.querySelectorAll(".point.placed").length === 7 && ` + rested)
	browser.Eval[any](w.Tab, holdingFingers)
	w.Pinch(w.Middle(".viewport"), 300, 40)
	w.Wait(`fingers.size === 2`)
	s.submit(nil, "new", tt.Look("rail"))
	w.Wait(`!!waiting`)
	browser.Eval[any](w.Tab, `void dispatchEvent(new PageTransitionEvent("pageshow", {persisted: true}))`)
	w.Wait(`fingers.size === 0 && !!document.querySelector('.point.placed[data-task="new"]')`)
}
