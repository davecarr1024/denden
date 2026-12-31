//go:build integration

package pages_test

import (
	"context"
	"fmt"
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

// oneMoreChange is a scheduler on which a further request for a change can arrive.
type oneMoreChange struct {
	long
	arrived *atomic.Bool
	next    *taskv1.Task
}

func (o oneMoreChange) List(ctx context.Context, r *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	response, err := o.long.List(ctx, r)
	if err == nil && o.arrived.Load() {
		response.Msg.Tasks = append([]*taskv1.Task{o.next}, response.Msg.Tasks...)
	}
	return response, err
}

// manyChanges serves 40 requests with long titles and reasons. The second of them
// has no rounds to show.
func manyChanges(t *testing.T) (string, *atomic.Bool) {
	t.Helper()
	title := strings.Repeat("Let the page be read ", 3) + strings.Repeat("unbroken", 8)
	tasks := make([]*taskv1.Task, 40)
	for i := range tasks {
		rounds := int32(2)
		if i == 1 {
			rounds = 0
		}
		tasks[i] = developed(t, fmt.Sprintf("job-%02d", i), title, &changev1.Developed{
			Rounds: rounds, End: pulled(int32(i+1), "https://github.com/a/b/pull/1"),
			Landing: &changev1.Landing{Reasons: []string{strings.Repeat("a person has to land it, ", 5)}},
		})
	}
	scheduler := oneMoreChange{long: long{tasks: tasks}, arrived: &atomic.Bool{}, next: asking(t, "next", "One more", taskv1.State_STATE_FAILED)}
	server := httptest.NewServer(pages.Handler(around(scheduler), "denden", "", nil))
	t.Cleanup(server.Close)
	return server.URL, scheduler.arrived
}

const (
	foldedRow  = `document.querySelector("#change-job-30").checkVisibility()`
	changesAre = `((n) => getComputedStyle(n).display)`
)

func TestTheLatestChangesAreReadOnAPhone(t *testing.T) {
	t.Parallel()
	url, arrived := manyChanges(t)
	tab := browser.Open(t, url+"/changes")
	tab.Phone(360, 640)
	const (
		within = `document.documentElement.scrollWidth <= 360 &&
			((table) => table.scrollWidth <= table.clientWidth)(document.querySelector(".changes")) &&
			[...document.querySelectorAll("main *")].every((n) => !n.checkVisibility() || n.getBoundingClientRect().right <= 360)`
		touched = `[...document.querySelectorAll(".changes td a")].filter((a) => a.checkVisibility()).every((a) => a.getBoundingClientRect().height >= 44)`
	)
	tab.Wait(`document.querySelectorAll(".changes tr[data-task]").length === 40 && !` + foldedRow)
	tab.Wait(`document.querySelector("#more-rows summary").innerText === "25 more requests"`)
	tab.Wait(`[...document.querySelectorAll(".changes tr[data-task]")].filter((r) => r.checkVisibility()).length === 15`)
	tab.Wait(`document.documentElement.scrollHeight < 12 * 640`)
	tab.Wait(within)
	tab.Wait(touched)
	// The title is on top, and each other fact stands below it. An empty one takes no room.
	tab.Wait(`((row) => {
		const top = (n) => n.getBoundingClientRect().top;
		return [...row.querySelectorAll("td[data-label]")].every((c) => c === row.cells[0] || top(c) > top(row.cells[0]));
	})(document.querySelector("#change-job-00"))`)
	tab.Wait(`((cell) => !cell.dataset.label && ` + changesAre + `(cell) === "none")(document.querySelector("#change-job-01").cells[3])`)
	for _, parts := range []string{"improved", "weekly"} {
		tab.Wait(`!document.querySelector("#` + parts + ` details").open`)
	}

	for _, summary := range []string{"#weekly summary", "#more-rows summary"} {
		browser.Eval[bool](tab, `(document.querySelector("`+summary+`").scrollIntoView({block: "center"}), true)`)
		tab.Tap(tab.Middle(summary))
	}
	tab.Wait(foldedRow)
	tab.Wait(within)
	tab.Wait(touched)

	// What was opened stays open when the page is read again.
	arrived.Store(true)
	tab.Wait(`document.querySelector("#change-next") !== null && ` + foldedRow +
		` && document.querySelector("#weekly details").open && !document.querySelector("#improved details").open`)

	// Closed again, a link to a folded row opens them.
	browser.Eval[bool](tab, `(document.querySelector("#more-rows summary").scrollIntoView({block: "center"}), true)`)
	tab.Tap(tab.Middle("#more-rows summary"))
	tab.Wait(`!` + foldedRow + ` && document.querySelector("#older").hidden === "until-found"`)
	browser.Eval[bool](tab, `(location.hash = "#change-job-30", true)`)
	tab.Wait(foldedRow + ` && document.querySelector("#more-rows details").open`)
}

func TestTheChangesAreATableInAWideWindow(t *testing.T) {
	t.Parallel()
	url, _ := manyChanges(t)
	tab := browser.Open(t, url+"/changes")
	tab.Resize(1280, 800)
	const table = changesAre + `(document.querySelector(".changes thead")) === "table-header-group" &&
		[...document.querySelectorAll(".changes tr")].filter((r) => r.checkVisibility()).every((r) => ` + changesAre + `(r) === "table-row") &&
		[...document.querySelectorAll(".changes tr[data-task] td")].every((c) => ` + changesAre + `(c) === "table-cell")`
	tab.Wait(table + ` && !` + foldedRow)
	browser.Eval[bool](tab, `(document.querySelector("#more-rows summary").scrollIntoView({block: "center"}), true)`)
	tab.Click(tab.Middle("#more-rows summary"))
	// The older rows are of the same table, in its columns.
	tab.Wait(table + ` && ` + foldedRow + ` && Math.abs(document.querySelector("#change-job-30").cells[1].getBoundingClientRect().left -
		document.querySelector("#change-job-00").cells[1].getBoundingClientRect().left) < 1`)
}
