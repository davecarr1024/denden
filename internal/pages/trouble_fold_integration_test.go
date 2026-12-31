//go:build integration

package pages_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/knowledge"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/plans"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	"github.com/davecarr1024/denden/internal/trouble"
	"github.com/davecarr1024/denden/internal/view"
)

func TestOnlyACaseThatNeedsTheOwnerShowsItsButtonAtOnce(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	log := (&servertest.Logs{}).Logger()
	pool := dbtest.New(t)
	var report trouble.Report
	handler := authority.Entrance(authority.Only([]string{"ann"}))(pages.Handler(pages.API{
		Tasks: s.tasks, Knowledge: knowledge.NewService(pool, log), Views: view.NewService(pool, log),
		Plans:   plans.NewService(pool, log),
		Trouble: func(context.Context) (trouble.Report, error) { return report, nil },
	}, "denden", "", log))
	// shown is the part of a page that lists the cases.
	shown := func(who, path, from, to string) string {
		t.Helper()
		request := httptest.NewRequest(http.MethodGet, path, nil)
		request.Header.Set("Tailscale-User-Login", who)
		got := httptest.NewRecorder()
		handler.ServeHTTP(got, request)
		_, after, found := strings.Cut(got.Body.String(), from)
		if got.Code != http.StatusOK || !found {
			t.Fatalf("%s for %s = %d:\n%s", path, who, got.Code, got.Body)
		}
		part, _, _ := strings.Cut(after, to)
		return part
	}
	const (
		fold   = `<details data-fold="trouble cause/x"><summary>Decide this yourself</summary>`
		what   = "Denden prepares a question with choices, and you answer it on For you."
		button = `<button>Give me a card</button>`
		link   = "Answer its card"
	)
	for name, c := range map[string]struct {
		needs        bool
		card, who    string
		folded       bool
		button, link bool
	}{
		"the owner's without a card":           {needs: true, who: "ann", button: true},
		"the owner's with a card":              {needs: true, who: "ann", card: "trouble-1", link: true},
		"Denden's without a card":              {who: "ann", folded: true, button: true},
		"Denden's with a card":                 {who: "ann", card: "trouble-1", link: true},
		"a reader, the owner's without a card": {needs: true, who: "bob"},
		"a reader, the owner's with a card":    {needs: true, who: "bob", card: "trouble-1", link: true},
		"a reader, Denden's without a card":    {who: "bob"},
		"a reader, Denden's with a card":       {who: "bob", card: "trouble-1", link: true},
	} {
		report = trouble.Report{Looked: time.Now(), Cases: []trouble.Open{{
			Key: "cause/x", Title: "The disk is full", NeedsOwner: c.needs, Card: c.card,
		}}}
		parts := map[string]string{"/trouble": shown(c.who, "/trouble", "<main>", "</main>")}
		forYou := shown(c.who, "/for-you", `<section id="wrong">`, "</section>")
		if c.needs {
			parts["/for-you"] = forYou
		} else if strings.Contains(forYou, "The disk is full") || strings.Contains(forYou, "/trouble/card") {
			t.Errorf("%s: For you lists what is Denden's:\n%s", name, forYou)
		}
		for path, part := range parts {
			for text, want := range map[string]bool{
				"The disk is full": true, fold: c.folded, what: c.folded, "<details": c.folded,
				button: c.button, `action="/trouble/card"`: c.button, link: c.link,
			} {
				if strings.Contains(part, text) != want {
					t.Errorf("%s on %s: has %q is %v, want %v:\n%s", name, path, text, !want, want, part)
				}
			}
		}
	}
}

func TestTheFoldOfACaseOpensByHandStaysOpenAndSendsTheCase(t *testing.T) {
	t.Parallel()
	for name, hand := range hands {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var title atomic.Value
			title.Store("A cause")
			log := (&servertest.Logs{}).Logger()
			handler := pages.Handler(pages.API{Trouble: func(context.Context) (trouble.Report, error) {
				return trouble.Report{Looked: time.Now(), Cases: []trouble.Open{{
					Key: "cause/x", Title: title.Load().(string), FoundAt: time.Unix(0, 1234),
				}}}, nil
			}}, "denden", "", log)
			sent := make(chan url.Values, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != trouble.CardPath {
					handler.ServeHTTP(w, r)
					return
				}
				if err := r.ParseForm(); err != nil {
					t.Error(err)
				}
				sent <- r.PostForm
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				_, _ = w.Write([]byte("<!DOCTYPE html><title>Asked</title><h1>A stand-in</h1>"))
			}))
			t.Cleanup(server.Close)
			tab := browser.Open(t, server.URL+"/trouble")
			hand.screen(tab)
			const (
				summary = `main details summary`
				button  = `main details button`
				opened  = `document.querySelector("main details").open && document.querySelector("` + button + `").checkVisibility()`
			)
			tab.Wait(`!!document.querySelector("` + button + `") && !document.querySelector("` + button + `").checkVisibility()`)
			reach(tab, func(at browser.Point) { hand.choose(tab, at) }, summary)
			tab.Wait(opened)
			// New words make the page draw its content anew.
			title.Store("A cause, seen again")
			tab.Wait(`document.querySelector("main").textContent.includes("seen again") && ` + opened)
			reach(tab, func(at browser.Point) { hand.choose(tab, at) }, button)
			tab.Arrives(trouble.CardPath)
			if form := <-sent; form.Get("key") != "cause/x" || form.Get("found") != "1234" {
				t.Errorf("the button sent %v", form)
			}
		})
	}
}
