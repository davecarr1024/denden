//go:build integration

package pages_test

import (
	"context"
	"testing"
	"time"

	"github.com/davecarr1024/denden/internal/testkit/browser"
	"github.com/davecarr1024/denden/internal/trouble"
)

func TestWhatIsOverOpensOnATap(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	noticed := func(context.Context) (trouble.Report, error) {
		return trouble.Report{Looked: time.Now(), Over: []trouble.Open{{Title: "A patch changed nothing", Task: "ask-1"}}}, nil
	}
	tab := browser.Open(t, needing(s, s.tasks, noticed)+"/trouble")
	tab.Resize(360, 640)
	const link = `document.querySelector("#over a")`
	tab.Wait(link + ` && !` + link + `.checkVisibility()`)
	tap(tab, "#over summary")
	tab.Wait(link + `.checkVisibility() && !document.querySelector("#over button")`)
}
