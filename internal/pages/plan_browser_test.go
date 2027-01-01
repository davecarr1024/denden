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
	tab := browser.Open(t, server.URL+"/bootstrap")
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
	tab.Wait(`!document.querySelector("#plan details").open`)
	tap(`#plan > details > summary`)
	tab.Wait(`document.querySelector("#plan > details").open && ` + within)
	// The closed row says what is under way.
	tab.Wait(`document.querySelector('` + row + ` > summary').innerText.includes("Under way: the first step")`)
	tap(row + ` > summary`)
	tab.Wait(`document.querySelector('` + row + `').open`)
	tap(rest + ` > summary`)
	tab.Wait(open + ` && !` + other + ` && ` + within)

	changes.rewritten.Store(true)
	tab.Wait(`document.querySelector("#plan").innerText.includes("A newer step") && ` + open + ` && !` + other + ` && ` + within)
}
