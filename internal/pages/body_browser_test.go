//go:build integration

package pages_test

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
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
	titles := make([]string, 7)
	for i := range titles {
		titles[i] = fmt.Sprintf("A row of the plan %d", i+1)
	}
	return worldWithRows(t, titles, requests)
}

// worldWithRows is worldWithAPlan with rows of these titles.
func worldWithRows(t *testing.T, titles []string, requests int) (string, *atomic.Bool) {
	t.Helper()
	order, stands := planOrderHead, planStandsHead
	for i, title := range titles {
		order += fmt.Sprintf("| %d. %s | It delivers thing %d. | Try. |\n", i+1, title, i+1)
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

// orderTitles are the titles of the rows of docs/roadmap.md.
var orderTitles = []string{
	"What is in review", "My five requests", "My stop", "States that are wrong",
	"Updates without a gap", "Planning", "One owner for each kind of state",
}

// titlesSeen is JavaScript for whether each end has the whole of its title
// beside it, seen in the window, large enough to read, and on no request, end,
// other title or word that nothing runs.
func titlesSeen() string {
	return `(() => {
		const want = ["` + strings.Join(orderTitles, `", "`) + `"];
		const box = (n) => n.getBoundingClientRect();
		const apart = (a, b) => a.right <= b.left + .5 || b.right <= a.left + .5 || a.bottom <= b.top + .5 || b.bottom <= a.top + .5;
		const shown = [...document.querySelectorAll(".branches a[data-number] .title")];
		const others = [...document.querySelectorAll(".core .end, .core .goal, .outlines path:not(.gone), .map .idle")].map(box);
		const view = box(document.querySelector(".viewport"));
		return shown.length === want.length && shown.every((title, i) => {
			const a = box(title);
			return title.textContent === want[i] && title.checkVisibility({opacityProperty: true}) &&
				a.left >= Math.max(0, view.left) && a.right <= Math.min(innerWidth, view.right) &&
				a.top >= Math.max(0, view.top) && a.bottom <= Math.min(innerHeight, view.bottom) &&
				parseFloat(getComputedStyle(title).fontSize) * a.width / title.offsetWidth >= 10.45 &&
				others.every((b) => apart(a, b)) && shown.slice(i + 1).every((other) => apart(a, box(other)));
		});
	})()`
}

func TestEachEndHasItsTitleBesideItOnAPhone(t *testing.T) {
	t.Parallel()
	for _, requests := range []int{0, 5, 11} {
		titlesStand(t, requests, true)
	}
}

func TestEachEndHasItsTitleBesideItOnADesktop(t *testing.T) {
	t.Parallel()
	for _, requests := range []int{0, 5, 11} {
		titlesStand(t, requests, false)
	}
}

// titlesStand reads the titles among so many requests, sees them go farther
// out, and opens a row by its title.
func titlesStand(t *testing.T, requests int, touch bool) {
	t.Helper()
	url, arrived := worldWithRows(t, orderTitles, requests)
	arrived.Store(true)
	w := watch(t, url)
	if touch {
		w.Phone(390, 844)
	} else {
		w.Resize(1440, 900)
	}
	seen := fmt.Sprintf(`document.querySelectorAll(".region.placed").length === %d && `, requests) +
		titlesSeen() + " && " + rested
	w.Wait(seen + ` && !document.querySelector(".to-plan")`)

	w.Press("-")
	w.Wait(farthestOut + ` && [...document.querySelectorAll(".branches .title")]` +
		`.every((n) => getComputedStyle(n).opacity === "0") && [...document.querySelectorAll(".core text")]` +
		`.filter((n) => n.checkVisibility({opacityProperty: true})).length === 7`)
	w.Press("+")
	w.Wait(`!document.querySelector(".canvas.farther") && ` + seen)

	title := w.Middle(`.branches a[data-number="3"] .title`)
	if touch {
		w.Tap(title)
	} else {
		w.Click(title)
	}
	w.Wait(panelHas + `"3. My stop" && location.hash === "#row-3"`)
}

// On a phone held sideways, a long reason why nothing runs has all the room down
// to the titles and the body, and lies on neither.
func TestTheWordsThatNothingRunsReachDownToTheTitles(t *testing.T) {
	t.Parallel()
	url, _ := worldWithRows(t, orderTitles, 0)
	w := watch(t, url)
	w.Phone(844, 390)
	w.Wait(`document.querySelectorAll(".branches .title").length === 7 && (() => {
		const words = document.querySelector(".map .idle");
		if (words.textContent.length < 1000) words.append("and why ".repeat(200));
		const tops = [...document.querySelectorAll(".branches .title, .core circle")]
			.map((n) => n.getBoundingClientRect().top);
		const room = Math.min(...tops) - words.getBoundingClientRect().bottom;
		return room >= 0 && room < 16;
	})() && ` + rested)
}

func TestALongTitleIsCutAndMovesNothingElse(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("word ", 39) + "words" // 200 characters.
	titles := append([]string{long}, orderTitles[1:]...)
	// Where the body, its ends and the other titles are.
	const others = `JSON.stringify([...document.querySelectorAll(` +
		`".core .goal, .core .end, .branches a:not([data-number='1']) .title")].map((n) => {
			const box = n.getBoundingClientRect();
			return [box.x, box.y, box.width, box.height].map(Math.round);
		}))`
	for _, touch := range []bool{true, false} {
		look := func(titles []string, first string) string {
			url, _ := worldWithRows(t, titles, 0)
			w := watch(t, url)
			if touch {
				w.Phone(390, 844)
			} else {
				w.Resize(1440, 900)
			}
			w.Wait(`document.querySelectorAll(".branches .title").length === 7 && (() => {
				const link = document.querySelector('.branches a[data-number="1"]');
				const title = link.querySelector(".title");
				return ` + first + `;
			})() && ` + rested)
			return browser.Eval[string](w.Tab, others)
		}
		short := look(orderTitles, `title.textContent === "What is in review"`)
		cut := look(titles, `title.textContent.endsWith("word…") && link.getAttribute("aria-label") === "`+long+`" &&
			title.offsetHeight <= 3 * 1.2 * parseFloat(getComputedStyle(title).fontSize) + 1`)
		if cut != short {
			t.Errorf("with touch %t, beside a long title the others are at %s, and else at %s", touch, cut, short)
		}
	}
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
			row    = panelHas + `"2. A row of the plan 2" && location.hash === "#row-2"`
			closed = `document.querySelector("body > aside").classList.contains("closed") && !location.hash`
		)
		w.Wait(`document.querySelectorAll(".region.placed").length === 3 && ` + rested)

		press(second)
		w.Wait(row + ` && document.querySelector(".core .chosen").dataset.plan === "row-2"` +
			` && document.querySelector("#inspect").innerText.includes("A step that is under way")`)
		press(`#inspect a[href="#next-2-change"]`)
		w.Wait(`document.querySelector("#inspect").innerText.includes("Row of the plan: 2.")`)
		press(`#inspect a[href="#row-2"]`)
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

func TestWithoutAnOrderTheCenterStandsAloneAndSaysWhy(t *testing.T) {
	t.Parallel()
	work := plannedWork{open: []*taskv1.Task{asking(t, "job", "By hand", taskv1.State_STATE_READY)}}
	w := watch(t, namedServer(t, pagesOfWork(planDocuments(t, "## Other\n", planStandsText), work)))
	w.Resize(1440, 900)
	w.Wait(`!!document.querySelector(".region.placed") && !!document.querySelector(".core .goal") && ` +
		`!document.querySelector(".core .end, .branches a[data-number]") && ` + rested)
	w.Click(w.Middle(`.branches .goal`))
	w.Wait(panelHas + `"The goal" && document.querySelector("#inspect").innerText.includes("has no section")`)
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
