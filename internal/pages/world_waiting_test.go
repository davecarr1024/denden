//go:build integration

package pages_test

import (
	"fmt"
	"maps"
	"net/http"
	"strings"
	"testing"
	"time"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

func TestWhatWaitsForAPersonStandsAboveTheMap(t *testing.T) {
	t.Parallel()
	s := asked(t)
	// Answered at a terminal.
	s.submit(nil, "old", tt.Review("draft"))
	s.expect("/world", http.StatusOK, `href="/for-you#ask-old"`, "<strong>Review</strong>")
	s.lacks("/world", "old asks")
	s.lacks("/world", "more on For you")
	s.expect("/for-you", http.StatusOK, `id="ask-old"`)
	for _, key := range []string{"a", "b", "c", "d"} {
		s.submit(nil, key, tt.Any(decision.Decide.Name, &decisionv1.DecideRequest{Brief: ringing()}))
	}
	s.expect("/world", http.StatusOK, "and 2 more on For you")
	s.lacks("/world", "Questions for you")

	w := watch(t, s.URL+"/world")
	for _, size := range [][2]int64{{390, 844}, {1440, 900}} {
		w.Resize(size[0], size[1])
		// The map is arranged for this window only some time after it was resized.
		// Until then the old one rests, and a click could meet a shape that glides.
		w.Wait(`document.querySelector(".canvas").clientWidth > innerWidth / 2 && document.querySelector(".canvas").clientWidth < innerWidth`)
		w.Wait(`document.querySelectorAll("#waits li a").length === 3 && document.querySelectorAll(".point.placed.asks").length === 5 && ` + rested)
		// It is before all else, and is seen without scrolling.
		w.Wait(`document.querySelector(".world").firstElementChild.id === "waits" && scrollY === 0 &&
			document.getElementById("waits").getBoundingClientRect().bottom <= innerHeight &&
			document.documentElement.scrollWidth <= innerWidth`)
		if got := browser.Eval[int](w.Tab, overlapping); got != 0 {
			t.Errorf("at %v, %d shapes stand on others", size, got)
		}
	}

	w.Follow(`[data-task="a"] .shape`)
	w.Wait(`location.pathname === "/for-you" && location.search === "?id=a" && !!document.querySelector('.brief form[action="/decide"]')`)
	// What is typed here is kept, as on the page of the decision.
	browser.Eval[any](w.Tab, `(() => {
		const box = document.querySelector("textarea[name=text]");
		box.value = "Only by day.";
		box.dispatchEvent(new Event("input", { bubbles: true }));
	})()`)
	w.Wait(`sessionStorage.getItem("draft:a") === "Only by day."`)
	w.Follow(`[value="yes"]`)
	w.Wait(`location.pathname === "/for-you" && location.search === ""`)
	if got := s.response("a"); got.Choice != "yes" || got.Text != "Only by day." {
		t.Errorf("the response is %v", got)
	}
}

func TestAQuestionIsTheLargestShape(t *testing.T) {
	t.Parallel()
	s := asked(t, "ask")
	s.submit(nil, "job", tt.Look("rail"))
	s.claim("ann")
	w := watch(t, s.URL+"/world")
	w.ReduceMotion()
	width := func(id string) string {
		return fmt.Sprintf(`document.querySelector('.point.placed[data-task="%s"] .shape').offsetWidth`, id)
	}
	for _, size := range [][2]int64{{390, 844}, {1440, 900}} {
		w.Resize(size[0], size[1])
		w.Wait(shape("job", "lit", "running") + " && " + shape("ask", "asks", "waits for you") + " && " + width("ask") + " > " + width("job"))
	}
}

func TestTheInspectorSaysWhatTheRequestAsked(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	long := strings.Repeat("é", 80)
	s.submit(nil, "wished", tt.Any(propose.Propose.Name, &proposalv1.ProposeRequest{Wish: "<b>A ring</b> that sings."}))
	s.submit(nil, "changed", tt.Any(develop.DevelopChange.Name, &changev1.DevelopChangeRequest{
		Request: &changev1.ChangeRequest{Text: long + "and the rest"},
	}))
	s.expect("/world", http.StatusOK, "The request asked: &lt;b&gt;A ring&lt;/b&gt; that sings.", "The request asked: "+long+"…")
	s.lacks("/world", "and the rest")
}

// A request that was arranged for a narrow map is arranged anew in a wide one,
// although its shapes are as small there.
func TestATurnedPhoneArrangesACrowdedRequestAnew(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	s.submit(nil, "plan", tt.Draft("plan"))
	plan := s.take("ann")
	for i := range 35 {
		s.submit(plan, fmt.Sprintf("part-%d", i), tt.Draft(fmt.Sprint(i)))
		s.take("bob")
	}
	w := watch(t, s.URL+"/world")
	// Where each task stands, seen from the one that submitted the others.
	const standing = `(() => {
		const plan = document.querySelector('.point[data-task="plan"]');
		return Object.fromEntries([...document.querySelectorAll(".point")].map((n) =>
			[n.dataset.task, [n.offsetLeft - plan.offsetLeft, n.offsetTop - plan.offsetTop]]));
	})()`
	// Rounding may move a shape by a pixel.
	alike := func(a, b map[string][2]int) bool {
		return maps.EqualFunc(a, b, func(p, q [2]int) bool {
			return max(p[0]-q[0], q[0]-p[0], p[1]-q[1], q[1]-p[1]) <= 1
		})
	}
	// So narrow that the cluster cannot be round, also in the larger room.
	w.Resize(200, 800)
	w.Wait(`document.querySelector(".canvas").dataset.size === "3" && document.querySelector(".canvas").getBoundingClientRect().width < 390 && ` + rested)
	narrow := browser.Eval[map[string][2]int](w.Tab, standing)
	w.Resize(780, 390)
	const wide = `document.querySelector(".canvas").clientWidth > 600 && ` + rested
	w.Wait(wide)
	turned := browser.Eval[map[string][2]int](w.Tab, standing)
	if got := browser.Eval[int](w.Tab, overlapping); got != 0 {
		t.Errorf("%d shapes stand on others", got)
	}
	// Loaded again, the map has no old places.
	load(w.Tab, `location.reload()`)
	w.Wait(wide)
	fresh := browser.Eval[map[string][2]int](w.Tab, standing)
	if alike(narrow, fresh) {
		t.Fatal("a new arrangement is the narrow one, so this shows nothing")
	}
	if !alike(turned, fresh) {
		t.Errorf("turned, the tasks stand at %v, and anew at %v", turned, fresh)
	}
}

// A question that was asked later, such as one that was put off and so asked
// again, stands after an older one, also if its request is older.
func TestTheOldestQuestionStandsFirstAboveTheMap(t *testing.T) {
	t.Parallel()
	s := asked(t)
	s.submit(nil, "plan", tt.Draft("plan"))
	plan := s.take("ann")
	question := tt.Any(decision.Decide.Name, &decisionv1.DecideRequest{Brief: ringing()})
	s.submit(nil, "early", question)
	s.submit(plan, "late", question)

	w := watch(t, s.URL+"/world")
	w.Wait(`[...document.querySelectorAll("#waits a")].map((n) => n.getAttribute("href")).join() === "/for-you?id=early,/for-you?id=plan%2Flate"`)
}
