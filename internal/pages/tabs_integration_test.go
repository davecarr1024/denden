//go:build integration

package pages_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/knowledge"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/plans"
	"github.com/davecarr1024/denden/internal/stop"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
	"github.com/davecarr1024/denden/internal/trouble"
	"github.com/davecarr1024/denden/internal/view"
)

func TestTheFiveTabsStandInTheirOrder(t *testing.T) {
	builtFrom(t)
	for name, hand := range hands {
		t.Run(name, func(t *testing.T) {
			s := newSite(t, time.Hour)
			tab := browser.Open(t, s.URL+"/bootstrap")
			hand.screen(tab)
			if name == "phone" {
				tab.Wait(slim)
				hand.choose(tab, tab.Middle(menuButton))
				tab.Wait(menuOpen + ` && history.state?.panel`)
			}
			tab.Wait(`[...document.querySelectorAll("nav a")].filter((a) => a.checkVisibility()).map((a) => a.textContent).join() ===
				"World,For you,Project,Bootstrap,Knowledge,Execution"`)
			hand.choose(tab, tab.Middle(`nav a[href="/knowledge"]`))
			tab.Arrives("/knowledge")
		})
	}
}

// The page Stop, which marks none, is tested where it is served.
func TestAPageWithoutATabMarksTheOneItBelongsTo(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	url := needing(s, s.tasks, nil)
	for path, want := range map[string]struct{ here, tab string }{
		"/changes": {"Changes", "Bootstrap"}, "/overview": {"Overview", "Bootstrap"},
		"/tasks": {"Tasks", "Execution"}, "/views": {"Views", "Knowledge"}, "/trouble": {"Trouble", "For you"},
	} {
		status, body := servertest.Get(t, url+path)
		if status != http.StatusOK || !strings.Contains(body, `<span class="here">`+want.here+`</span>`) ||
			!strings.Contains(body, `aria-current="page">`+want.tab+`</a>`) {
			t.Errorf("%s = %d, want the name %s and the tab %s:\n%s", path, status, want.here, want.tab, body)
		}
	}
}

func TestEachWayToAPageWithoutATabWorksByHand(t *testing.T) {
	builtFrom(t)
	for name, hand := range hands {
		t.Run(name, func(t *testing.T) {
			s := newSite(t, time.Hour)
			tab := browser.Open(t, s.URL+"/bootstrap")
			hand.screen(tab)
			for _, way := range [][2]string{
				{"/bootstrap", "/changes"}, {"/bootstrap", "/overview"}, {"/execution", "/tasks"},
				{"/knowledge", "/views"}, {"/for-you", "/trouble"},
			} {
				load(tab, `location.assign("`+way[0]+`")`)
				reach(tab, func(at browser.Point) { hand.choose(tab, at) }, `main a[href="`+way[1]+`"]`)
				tab.Arrives(way[1])
			}
		})
	}
}

func TestForYouSaysWhatIsWrongAndNeedsTheOwner(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	var report trouble.Report
	var failure error
	url := needing(s, s.tasks, func(context.Context) (trouble.Report, error) { return report, failure })
	expect := func(parts, lacks []string) {
		t.Helper()
		status, body := servertest.Get(t, url+"/for-you")
		open, at := strings.Index(body, `<section id="open">`), strings.Index(body, `<section id="wrong">`)
		if status != http.StatusOK || open < 0 || at < open {
			t.Fatalf("For you = %d:\n%s", status, body)
		}
		section, _, _ := strings.Cut(body[at:], "</section>")
		for _, part := range parts {
			if !strings.Contains(section, part) {
				t.Errorf("the section lacks %q:\n%s", part, section)
			}
		}
		for _, part := range lacks {
			if strings.Contains(section, part) {
				t.Errorf("the section has %q:\n%s", part, section)
			}
		}
	}
	mine := trouble.Open{Title: "The disk is full", NeedsOwner: true, Do: "Make room."}
	theirs := trouble.Open{Title: "A cause"}
	report = trouble.Report{Looked: time.Now(), Cases: []trouble.Open{mine, theirs}}
	expect([]string{"The disk is full", "Make room.", "Give me a card", "Denden handles 1 other case itself.", `href="/trouble"`},
		[]string{"A cause", "Nothing"})
	mine.Card = "trouble-1"
	report.Cases = []trouble.Open{mine, theirs, theirs}
	expect([]string{"Answer its card", "Denden handles 2 other cases itself."}, []string{"Give me a card"})
	report.Cases = []trouble.Open{theirs}
	expect([]string{"Nothing that Denden notices needs you.", "1 other case"}, []string{"A cause"})
	report.Cases = nil
	expect([]string{"Nothing that Denden notices needs you.", "no other case"}, nil)
	report.Stale = true
	expect([]string{"since", "not known whether anything needs you"}, []string{"Nothing", "no other case"})
	report.Cases = []trouble.Open{mine, theirs}
	expect([]string{"The disk is full", "not known", "as far as it last saw"}, []string{"Nothing"})
	failure = errors.New("broken")
	expect([]string{"cannot read", "not known whether anything needs you", `href="/trouble"`},
		[]string{"Nothing", "The disk is full"})
}

func TestTheSignsStandInEveryHeaderAndLeadToForYou(t *testing.T) {
	builtFrom(t)
	for name, hand := range hands {
		t.Run(name, func(t *testing.T) {
			s := newSite(t, time.Hour)
			s.submit(nil, "ask", tt.Review("draft"))
			url := needing(s, s.tasks, func(context.Context) (trouble.Report, error) {
				return trouble.Report{Looked: time.Now(), Cases: []trouble.Open{{Title: "The disk is full", NeedsOwner: true}}}, nil
			})
			tab := browser.Open(t, url+"/knowledge")
			hand.screen(tab)
			const cases, questions = `#needs a[href="/for-you#wrong"]`, `#needs a[href="/for-you"]`
			shown := `[...document.querySelectorAll("#needs a")].filter((a) => a.checkVisibility()).length === 2 &&
				document.querySelector('` + cases + `').textContent.includes("1 need you")`
			tab.Wait(shown)
			if name == "desk" {
				// Beside the tabs, on their line.
				tab.Wait(`(() => { const a = document.getElementById("needs").getBoundingClientRect(),
					b = document.querySelector("nav").getBoundingClientRect();
					return a.right <= b.left && a.top < b.bottom && b.top < a.bottom })()`)
			}
			hand.choose(tab, tab.Middle(cases))
			tab.Arrives("/for-you")
			tab.Wait(`location.hash === "#wrong" && ` + shown)
			load(tab, `location.assign("/knowledge")`)
			tab.Wait(shown)
			hand.choose(tab, tab.Middle(questions))
			tab.Arrives("/for-you")
		})
	}
}

func TestAReaderGetsALinkToStopAndNoButton(t *testing.T) {
	builtFrom(t)
	for name, hand := range hands {
		t.Run(name, func(t *testing.T) {
			s := newSite(t, time.Hour)
			log := (&servertest.Logs{}).Logger()
			pool := dbtest.New(t)
			inner := authority.Entrance(authority.Only([]string{"ann"}))(pages.Handler(pages.API{
				Tasks: s.tasks, Knowledge: knowledge.NewService(pool, log), Views: view.NewService(pool, log),
				Plans: plans.NewService(pool, log),
			}, "denden", "", log))
			var stopped atomic.Bool
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case stop.StatePath:
					said := "false"
					if stopped.Load() {
						said = "true"
					}
					_, _ = io.WriteString(w, said)
				case stop.Path:
					w.Header().Set("Content-Type", "text/html; charset=utf-8")
					_, _ = io.WriteString(w, "<!DOCTYPE html><title>Stop</title><h1>A stand-in</h1>")
				default:
					r.Header.Set("Tailscale-User-Login", "bob")
					inner.ServeHTTP(w, r)
				}
			}))
			t.Cleanup(server.Close)
			tab := browser.Open(t, server.URL+"/execution")
			hand.screen(tab)
			tab.Wait(cornerSays("Working") + ` && !document.querySelector("#den button, #den-stop")`)
			stopped.Store(true)
			load(tab, `location.reload()`)
			tab.Wait(cornerSays("Stopped"))
			hand.choose(tab, tab.Middle(control))
			tab.Arrives(stop.Path)
		})
	}
}

func TestClosingTheStopPanelKeepsTheKeyboardOnTheControl(t *testing.T) {
	builtFrom(t)
	for name, hand := range hands {
		t.Run(name, func(t *testing.T) {
			s := newSite(t, time.Hour)
			d := &stopStandIn{}
			tab := browser.Open(t, d.before(s)+"/execution")
			hand.screen(tab)
			tab.Wait(cornerSays("Working"))
			browser.Eval[any](tab, `(() => { `+catchRead+` document.dispatchEvent(new Event("visibilitychange")) })()`)
			tab.Wait(`!!window.next && ` + cornerSays("Working"))
			hand.choose(tab, tab.Middle(control))
			tab.Wait(stopAsked + ` && history.state?.panel && ` + keepFocused)
			d.answer(http.StatusOK, "true")
			browser.Eval[any](tab, `(window.next(), true)`)
			tab.Wait(cornerSays("Stopped") + " && " + stopAsked)
			hand.choose(tab, tab.Middle(keepWorking))
			tab.Wait(stopShut + ` && document.activeElement === document.querySelector("#den a.den-control")`)
		})
	}
}
