//go:build integration

package pages_test

import (
	"fmt"
	"log/slog"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/testkit/browser"
)

func TestARowOfThePlanStaysOpenOnAPhone(t *testing.T) {
	t.Parallel()
	rowOfThePlanStaysOpen(t, 390, 844, true)
}

func TestARowOfThePlanStaysOpenOnADesktop(t *testing.T) {
	t.Parallel()
	rowOfThePlanStaysOpen(t, 1280, 800, false)
}

func TestTheOldAddressOfThePlanOpensTheCenter(t *testing.T) {
	t.Parallel()
	world, _ := worldWithAPlan(t, 0)
	w := watch(t, strings.TrimSuffix(world, "/world")+"/plan")
	w.Wait(panelHas + `"The goal" && location.pathname === "/world" && location.hash === "#plan:0"`)
}

func TestTheRequestsOfAnOpenRowComeAndGo(t *testing.T) {
	t.Parallel()
	world, arrived := worldWithAPlan(t, 2)
	w := watch(t, world)
	w.Resize(1440, 900)
	w.Wait(idleAboveTheBody + " && " + rested)
	w.Click(w.Middle(`.branches a[data-number="1"]`))
	const said = `document.querySelector("#inspect").innerText.includes`
	w.Wait(panelHas + `"1. A row of the plan 1" && ` + said + `("No request is at work")`)
	arrived.Store(true)
	w.Wait(said + `("A chosen request") && location.hash === "#row-1"`)
	arrived.Store(false)
	w.Wait(said + `("No request is at work")`)
}

// plannedWorld is the world over the first of two editions of the plan, which
// is rewritten once asked to, and cannot be read once it is gone.
func plannedWorld(t *testing.T, first, second string) (url string, rewritten, gone *atomic.Bool) {
	t.Helper()
	changes := arriving{arrived: &atomic.Int32{}, rewritten: &atomic.Bool{}}
	for i, order := range []string{first, second} {
		stands := planStandsText
		if i > 0 {
			stands = strings.Replace(stands, "The world", "A newer world", 1)
		}
		changes.documents[i] = planDocuments(t, order, stands)
		changes.documents[i].version = int32(i + 1)
		changes.documents[i].checkedBy = fmt.Sprintf("docs-abc123-%d", i)
	}
	gone = &atomic.Bool{}
	api := around(changes)
	api.Knowledge = lapsing{current{of: changes}, gone}
	server := httptest.NewServer(pages.Handler(api, "denden", "", slog.New(slog.DiscardHandler)))
	t.Cleanup(server.Close)
	return server.URL + "/world", changes.rewritten, gone
}

func TestAnOpenRowStaysItsRowThroughNewReadings(t *testing.T) {
	t.Parallel()
	const (
		one = "| 1. What is in review | A [task](x.md) ends **once** for <good>. | Try it. |\n"
		two = "| 2. My five requests | It waits. | Count. |\n"
	)
	for _, touch := range []bool{true, false} {
		url, rewritten, gone := plannedWorld(t, planOrderHead+one+two, planOrderHead+two+one)
		w := watch(t, url)
		if touch {
			w.Phone(390, 844)
		} else {
			w.Resize(1440, 900)
		}
		w.Wait(`!!document.querySelector('.branches a[data-number="2"] .title') && ` + rested)
		end := w.Middle(`.branches a[data-number="2"]`)
		if touch {
			w.Tap(end)
		} else {
			w.Click(end)
		}
		const (
			open = panelHas + `"2. My five requests" && location.hash === "#row-2"`
			said = ` && document.querySelector("#inspect").innerText.includes`
		)
		w.Wait(open + said + `("The world")`)
		rewritten.Store(true)
		w.Wait(open + said + `("A newer world")`)
		gone.Store(true)
		w.Wait(`document.querySelector(".branches .goal").dataset.unread === "yes" && ` + open + said + `("A newer world")`)
		rewritten.Store(false)
		gone.Store(false)
		w.Wait(open + said + `("The world")`)
	}
}

func TestARowThatANewReadingDropsOpensNoOther(t *testing.T) {
	t.Parallel()
	const gone = "| 4. Only in the order | | |\n"
	url, rewritten, _ := plannedWorld(t, planOrderText, strings.Replace(planOrderText, gone, "", 1))
	w := watch(t, url)
	w.Resize(1440, 900)
	w.Wait(`!!document.querySelector('.branches a[data-number="4"] .title') && ` + rested)
	w.Click(w.Middle(`.branches a[data-number="4"]`))
	w.Wait(panelHas + `"4. Only in the order" && !!history.state?.panel`)
	rewritten.Store(true)
	w.Wait(`!document.querySelector('.branches a[data-number="4"]') && !document.querySelector("#inspect h3")`)
	w.Press("\u001b")
	w.Wait(`document.querySelector("body > aside").classList.contains("closed") && !history.state?.panel && location.pathname === "/world"`)
}

// rowOfThePlanStaysOpen opens a row by touch or with the mouse, and waits for a
// new reading.
func rowOfThePlanStaysOpen(t *testing.T, width, height int64, touch bool) {
	t.Helper()
	unbroken := strings.Repeat("unbroken", 12)
	order := planOrderHead + "| 1. A row with " + unbroken + " | " + planSentences + " " + unbroken + " | Try. |\n" +
		"| 2. Another row | It waits. | Try. |\n"
	changes := arriving{arrived: &atomic.Int32{}, rewritten: &atomic.Bool{}}
	changes.tasks = []*taskv1.Task{developed(t, "job", "job", &changev1.Developed{End: pulled(1, "")})}
	for i, under := range []string{"The first step " + unbroken, "A newer step"} {
		changes.documents[i] = planDocuments(t, order, planStandsHead+"| 1. A row | The start. | "+under+" | |\n")
		changes.documents[i].version = int32(i + 1)
		changes.documents[i].checkedBy = fmt.Sprintf("docs-abc123-%d", i)
	}
	api := around(changes)
	api.Knowledge = current{of: changes}
	server := httptest.NewServer(pages.Handler(api, "denden", "", slog.New(slog.DiscardHandler)))
	t.Cleanup(server.Close)
	tab := browser.Open(t, server.URL+"/project")
	if touch {
		tab.Phone(width, height)
	} else {
		tab.Resize(width, height)
	}

	const (
		row   = `#plan li[value="1"] > details`
		rest  = row + ` > details`
		open  = `document.querySelector('` + row + `').open && document.querySelector('` + rest + `').open`
		other = `document.querySelector('#plan li[value="2"] > details').open`
	)
	within := fmt.Sprintf(`document.documentElement.scrollWidth <= %[1]d &&
		[...document.querySelectorAll("#plan *")].every((n) => !n.checkVisibility() || n.getBoundingClientRect().right <= %[1]d)`, width)
	tap := func(selector string) {
		browser.Eval[bool](tab, `(document.querySelector('`+selector+`').scrollIntoView({block: "center"}), true)`)
		if touch {
			tab.Tap(tab.Middle(selector))
		} else {
			tab.Click(tab.Middle(selector))
		}
	}
	const plan = `document.querySelector("#plan > details").open`
	tab.Wait(plan)
	// The plan is open at first, and who closes it is not overruled by a new reading.
	tap(`#plan > details > summary h2`)
	tab.Wait(`!` + plan)
	changes.rewritten.Store(true)
	tab.Wait(`document.querySelector("#plan").textContent.includes("A newer step") && !` + plan)
	changes.rewritten.Store(false)
	tab.Wait(`!document.querySelector("#plan").textContent.includes("A newer step") && !` + plan)
	// The words unfold the line too, and the link to the map is its first line.
	tab.Wait(`!document.querySelector("#plan summary a")`)
	tap(`#plan > details > summary h2`)
	tab.Wait(`location.pathname === "/project" && document.querySelector("#plan > details").open && ` +
		`!!document.querySelector('#plan > details > summary + p > a[href="/world"]')?.checkVisibility() && ` + within)
	// The closed row says what is under way.
	tab.Wait(`document.querySelector('` + row + ` > summary').innerText.includes("Under way: the first step")`)
	tap(row + ` > summary`)
	tab.Wait(`document.querySelector('` + row + `').open`)
	tap(rest + ` > summary`)
	tab.Wait(open + ` && !` + other + ` && ` + within)

	changes.rewritten.Store(true)
	tab.Wait(`document.querySelector("#plan").innerText.includes("A newer step") && ` + open + ` && !` + other + ` && ` + within)
	// A new reading leaves the words no link.
	tab.Wait(`!document.querySelector("#plan summary a")`)
	tap(`#plan > details > summary + p > a`)
	tab.Arrives("/world")
}
