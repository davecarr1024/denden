//go:build integration

package pages_test

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/testkit/browser"
)

func TestAnAddressOfProjectOpensWhatItNames(t *testing.T) {
	t.Parallel()
	t.Run("phone", func(t *testing.T) {
		t.Parallel()
		anAddressOpens(t, 390, 844, true)
	})
	t.Run("desktop", func(t *testing.T) {
		t.Parallel()
		anAddressOpens(t, 1440, 900, false)
	})
}

// checkedArriving is arriving, with a check of the pieces.
type checkedArriving struct {
	arriving
	check judging
}

func (c checkedArriving) List(ctx context.Context, r *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	if r.Msg.IdPrefix == "pieces-" || r.Msg.Root == "pieces-1" {
		return c.check.List(ctx, r)
	}
	return c.arriving.List(ctx, r)
}

// piecedSite serves a checked plan with pieces, which is rewritten once asked to.
// It can withhold the scripts.
func piecedSite(t *testing.T, scripts bool) (string, *atomic.Bool) {
	t.Helper()
	changes := arriving{arrived: &atomic.Int32{}, rewritten: &atomic.Bool{}}
	changes.tasks = []*taskv1.Task{developed(t, "job", "job", &changev1.Developed{End: pulled(1, "")})}
	for i, words := range []string{"It is", "A newer word says"} {
		changes.documents[i] = shelved(t, map[string]any{"docs/roadmap.md": piecedRoadmap(words)})
		changes.documents[i].version = int32(i + 1)
		changes.documents[i].checkedBy = fmt.Sprintf("docs-abc123-%d", i)
	}
	api := around(checkedArriving{changes, aCheck(t, "It is")})
	api.Knowledge = current{of: changes}
	served := pages.Handler(api, "denden", "", slog.New(slog.DiscardHandler))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !scripts && strings.HasSuffix(r.URL.Path, ".js") {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		served.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	return server.URL, changes.rewritten
}

func TestARowOfTheWorldLeadsToItsPiecesOnProject(t *testing.T) {
	t.Parallel()
	t.Run("phone", func(t *testing.T) {
		t.Parallel()
		aRowLeadsToItsPieces(t, 390, 844, true)
	})
	t.Run("desktop", func(t *testing.T) {
		t.Parallel()
		aRowLeadsToItsPieces(t, 1440, 900, false)
	})
}

// belowTheHeader says that the second row of the plan is seen from its top.
const belowTheHeader = `(() => {
	const top = document.querySelector('details[data-fold="plan 2"] > summary').getBoundingClientRect().top;
	return top >= document.querySelector("header").getBoundingClientRect().bottom && top < innerHeight;
})()`

// A request that was being written makes the header taller once its text is back.
// Not in parallel, as the box needs a build that says its commit.
func TestASavedDraftDoesNotCoverWhatAnAddressNames(t *testing.T) {
	builtFrom(t)
	for _, touch := range []bool{true, false} {
		url, _ := piecedSite(t, true)
		tab := browser.Open(t, url+"/tasks")
		if touch {
			tab.Phone(390, 844)
		} else {
			tab.Resize(1440, 900)
		}
		tab.Wait(`!!document.querySelector("#request textarea")`)
		writeRequest(tab, strings.Repeat("A long request. ", 80))
		load(tab, `location.assign("/project#row-2")`)
		tab.Arrives("/project")
		tab.Wait(requestText + `.startsWith("A long request.") && ` + belowTheHeader)
	}
}

func aRowLeadsToItsPieces(t *testing.T, width, height int64, touch bool) {
	t.Helper()
	url, rewritten := piecedSite(t, true)
	tab := browser.Open(t, url+"/world")
	if touch {
		tab.Phone(width, height)
	} else {
		tab.Resize(width, height)
	}
	use := func(selector string) {
		t.Helper()
		if touch {
			tab.Tap(tab.Middle(selector))
		} else {
			tab.Click(tab.Middle(selector))
		}
	}
	// Once it is in view and rests, so that the finger or the mouse hits it.
	reach := func(selector string) {
		t.Helper()
		tab.Wait(fmt.Sprintf(`(() => {
			const e = document.querySelector(%q);
			if (!e?.checkVisibility()) return false;
			e.scrollIntoView({block: "center"});
			const b = e.getBoundingClientRect(), now = [b.x, b.y].join(), before = window.lastPlace;
			window.lastPlace = now;
			return before === now && e.contains(document.elementFromPoint(b.x + b.width / 2, b.y + b.height / 2));
		})()`, selector))
		use(selector)
	}
	const bubble = `.branches a[data-number="2"]`
	tab.Wait(`!!document.querySelector('` + bubble + ` .title') && ` + rested)
	use(bubble)
	tab.Wait(panelHas + `"2. Gaps"`)
	reach(`#inspect a[href="/project#row-2"]`)
	tab.Arrives("/project")
	tab.Wait(belowTheHeader)
	const (
		piece = `details[data-fold="piece done"]`
		fold  = `details[data-fold="judge done"]`
		open  = `document.querySelector('details[data-fold="plan 2"]').open && ` +
			`document.querySelector('` + piece + `').open && document.querySelector('` + fold + `').open`
	)
	tab.Wait(`document.querySelector('details[data-fold="plan 2"]').open`)
	// The drawn state of a piece stands in the line of its title, as large as a
	// letter, and nothing that styles the shapes of the map reaches it.
	tab.Wait(`(() => {
		const drawn = [...document.querySelectorAll("#project .pieces summary > svg")];
		return drawn.length === 7 && drawn.every((svg) => {
			const title = document.createRange();
			title.selectNodeContents(svg.nextSibling);
			const line = title.getClientRects()[0], b = svg.getBoundingClientRect(), style = getComputedStyle(svg);
			return b.width < 16 && b.top >= line.top && b.bottom <= line.bottom && b.right <= line.left + 1 &&
				style.clipPath === "none" && style.backgroundColor === "rgba(0, 0, 0, 0)";
		});
	})()`)
	reach(piece + ` > summary`)
	reach(fold + ` > summary`)
	within := fmt.Sprintf(`document.documentElement.scrollWidth <= %d`, width)
	tab.Wait(open + ` && ` + within)
	rewritten.Store(true)
	tab.Wait(`document.querySelector("#project").innerText.includes("A newer word says done") && ` + open + ` && ` +
		`!document.querySelector('details[data-fold="judge partly"]').open && ` + within)
}

func TestTheCenterOfTheWorldOpensThePlanWithoutScripts(t *testing.T) {
	t.Parallel()
	url, _ := piecedSite(t, false)
	tab := browser.Open(t, url+"/world")
	// By the keyboard, as nothing arranges the map.
	tab.Wait(`(document.querySelector(".branches a.goal").focus(), document.activeElement.matches("a.goal"))`)
	tab.Press("\r")
	tab.Arrives("/project")
	tab.Wait(`location.hash === "#plan-rows" && document.querySelector("#plan > details").open`)
}

func TestAnAddressIsOpenedByTheReadingThatFirstHasIt(t *testing.T) {
	t.Parallel()
	changes := arriving{arrived: &atomic.Int32{}, rewritten: &atomic.Bool{}}
	changes.tasks = []*taskv1.Task{developed(t, "job", "job", &changev1.Developed{End: pulled(1, "")})}
	later := "<a name=\"later\"></a>\n#### The piece later\n\nKind: development goal.\n\nDone when: it came.\n\n## After\n"
	for i, roadmap := range []string{piecedRoadmap("It is"), strings.Replace(piecedRoadmap("It is"), "## After\n", later, 1)} {
		changes.documents[i] = shelved(t, map[string]any{"docs/roadmap.md": roadmap})
		changes.documents[i].version = int32(i + 1)
		changes.documents[i].checkedBy = fmt.Sprintf("docs-abc123-%d", i)
	}
	api := around(changes)
	api.Knowledge = current{of: changes}
	server := httptest.NewServer(pages.Handler(api, "denden", "", slog.New(slog.DiscardHandler)))
	t.Cleanup(server.Close)
	tab := browser.Open(t, server.URL+"/project#piece-later")
	tab.Phone(390, 844)
	tab.Wait(`!!document.querySelector('details[data-fold="plan 2"]') && !document.getElementById("piece-later")`)
	changes.rewritten.Store(true)
	tab.Wait(`document.querySelector('details[data-fold="plan 2"]').open && ` +
		`!!document.querySelector('details[data-fold="piece later"]')?.open`)
}

func anAddressOpens(t *testing.T, width, height int64, touch bool) {
	t.Helper()
	changes := arriving{arrived: &atomic.Int32{}, rewritten: &atomic.Bool{}}
	changes.tasks = []*taskv1.Task{developed(t, "job", "job", &changev1.Developed{End: pulled(1, "")})}
	for i, words := range []string{"It is", "A newer word says"} {
		changes.documents[i] = shelved(t, map[string]any{"docs/roadmap.md": piecedRoadmap(words)})
		changes.documents[i].version = int32(i + 1)
		changes.documents[i].checkedBy = fmt.Sprintf("docs-abc123-%d", i)
	}
	api := around(changes)
	api.Knowledge = current{of: changes}
	server := httptest.NewServer(pages.Handler(api, "denden", "", slog.New(slog.DiscardHandler)))
	t.Cleanup(server.Close)
	tab := browser.Open(t, server.URL+"/project#piece-done")
	if touch {
		tab.Phone(width, height)
	} else {
		tab.Resize(width, height)
	}
	const (
		row   = `document.querySelector('details[data-fold="plan 2"]').open`
		done  = `document.querySelector('details[data-fold="piece done"]').open`
		other = `document.querySelector('details[data-fold="piece partly"]').open`
	)
	within := fmt.Sprintf(`document.documentElement.scrollWidth <= %d`, width)
	tab.Wait(row + ` && ` + done + ` && !` + other + ` && ` + within)
	changes.rewritten.Store(true)
	tab.Wait(`document.querySelector("#project").innerText.includes("A newer word says done") && ` + row + ` && ` + done + ` && !` + other)
	tab.Wait(`(location.hash = "#piece-partly", true)`)
	tab.Wait(other + ` && ` + within)

	// Seen whole, below the header that stays, on the way up and down.
	below := func(selector string) string {
		return fmt.Sprintf(`(() => {
			const b = document.querySelector(%q).getBoundingClientRect();
			return b.top >= document.querySelector("header").getBoundingClientRect().bottom && b.bottom <= innerHeight;
		})()`, selector)
	}
	tab.Wait(`(location.hash = "#row-1", true)`)
	tab.Wait(`document.querySelector('details[data-fold="plan 1"]').open && ` + below(`details[data-fold="plan 1"]`))
	tab.Wait(`(location.hash = "#piece-done", true)`)
	tab.Wait(below(`details[data-fold="piece done"] > summary`))
	// A header that holds more, as with a long request in its box.
	if !touch {
		tab.Wait(`(document.querySelector("header").style.height = "16rem", location.hash = "#row-1", true)`)
		tab.Wait(below(`details[data-fold="plan 1"]`))
	}

	named := browser.Open(t, server.URL+"/project#row-2")
	named.Wait(row)
}
