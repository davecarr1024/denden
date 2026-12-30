//go:build integration

package pages_test

import (
	"context"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/davecarr1024/denden/internal/knowledge"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/plans"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	"github.com/davecarr1024/denden/internal/view"
)

func TestAnOpenPageSaysWhenAnUpdateBeginsAndEnds(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	log, pool := (&servertest.Logs{}).Logger(), dbtest.New(t)
	var held atomic.Bool
	server := httptest.NewServer(pages.Handler(pages.API{
		Tasks: s.tasks, Knowledge: knowledge.NewService(pool, log), Views: view.NewService(pool, log), Plans: plans.NewService(pool, log),
		Updating: func(context.Context) (bool, time.Time, error) { return held.Load(), time.Now(), nil },
	}, "denden", "", log))
	t.Cleanup(server.Close)
	tab := browser.Open(t, server.URL+"/overview")
	tab.Resize(360, 640)
	const notice = `document.getElementById("updating")`
	tab.Wait(notice + `?.innerText === ""`)

	held.Store(true)
	tab.Wait(notice + `.innerText.startsWith("Den is updating.") && !document.querySelector("header").contains(` + notice + `)`)
	held.Store(false)
	tab.Wait(notice + `.innerText === ""`)
}
