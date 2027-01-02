//go:build integration

package pages_test

import (
	"fmt"
	"log/slog"
	"net/http/httptest"
	"sync/atomic"
	"testing"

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
	tab := browser.Open(t, server.URL+"/project#done")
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
	tab.Wait(`(location.hash = "#partly", true)`)
	tab.Wait(other + ` && ` + within)

	named := browser.Open(t, server.URL+"/project#row-2")
	named.Wait(row)
}
