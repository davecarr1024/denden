//go:build integration

package pages_test

import (
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/stop"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

// stopStandIn answers for the page Stop and for what it says of its state.
type stopStandIn struct {
	says atomic.Pointer[stateAnswer]
	mu   sync.Mutex
	sent []string
}

type stateAnswer struct {
	status int
	body   string
}

func (d *stopStandIn) answer(status int, body string) { d.says.Store(&stateAnswer{status, body}) }

func (d *stopStandIn) forms() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.sent)
}

// before serves a site with the stand-in in front of it, which says that Denden works.
func (d *stopStandIn) before(s *site) string {
	d.answer(http.StatusOK, "false")
	return s.front(func(w http.ResponseWriter, r *http.Request) bool {
		switch {
		case r.URL.Path == stop.StatePath:
			said := d.says.Load()
			w.WriteHeader(said.status)
			_, _ = io.WriteString(w, said.body)
		case r.URL.Path == stop.Path && r.Method == http.MethodPost:
			if err := r.ParseForm(); err != nil {
				s.t.Error(err)
			}
			d.mu.Lock()
			d.sent = append(d.sent, r.PostForm.Encode())
			d.mu.Unlock()
			http.Redirect(w, r, stop.Path, http.StatusSeeOther)
		case r.URL.Path == stop.Path:
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = io.WriteString(w, "<!DOCTYPE html><title>Stop</title><h1>A stand-in</h1>")
		default:
			return false
		}
		return true
	})
}

// JavaScript and selectors about the control in the corner.
const (
	control     = `#den .den-control:not([hidden])`
	keepWorking = `#den-stop [popovertargetaction="hide"]`
	stopButton  = `#den-stop [value="stop"]`
	stopAsked   = `!!document.querySelector("#den-stop:popover-open")`
	stopShut    = `!document.querySelector("#den-stop:popover-open") && !history.state?.panel`
	keepFocused = `document.activeElement.textContent === "Keep working"`
	// catchRead keeps what reads the state again, which is due in 10 seconds.
	catchRead = `const later = window.setTimeout;
		window.setTimeout = (run, ms) => { if (ms === 10000) window.next = run; return later(run, ms) };`
)

// cornerSays is JavaScript for whether the control shows just these words.
func cornerSays(words string) string {
	return `(() => { const c = [...document.querySelectorAll("#den .den-control")].filter((c) => c.checkVisibility());
		return c.length === 1 && c[0].querySelector(".den-word").textContent === "` + words + `" })()`
}

// apart is JavaScript for whether the control covers no part of an element.
func apart(selector string) string {
	return `(() => { const a = document.querySelector('` + control + `').getBoundingClientRect(),
		b = document.querySelector('` + selector + `').getBoundingClientRect();
		return a.right <= b.left || b.right <= a.left || a.bottom <= b.top || b.bottom <= a.top })()`
}

// reached is JavaScript for whether a hand in the middle of an element gets it.
func reached(selector string) string {
	return `(() => { const n = document.querySelector('` + selector + `'), b = n.getBoundingClientRect();
		return n.contains(document.elementFromPoint(b.x + b.width / 2, b.y + b.height / 2)) })()`
}

// large is JavaScript for whether the control can be touched.
const large = `(() => { const b = document.querySelector('` + control + `').getBoundingClientRect();
	return b.width >= 44 && b.height >= 44 && b.right <= innerWidth && b.bottom <= innerHeight })()`

var hands = map[string]struct {
	screen func(*browser.Tab)
	choose func(*browser.Tab, browser.Point)
}{"desk": {onADesk, (*browser.Tab).Click}, "phone": {onAPhone, (*browser.Tab).Tap}}

func TestStoppingFromTheCornerTakesATapAndAConfirmation(t *testing.T) {
	builtFrom(t)
	for name, hand := range hands {
		t.Run(name, func(t *testing.T) {
			s := newSite(t, time.Hour)
			d := &stopStandIn{}
			tab := browser.Open(t, d.before(s)+"/overview")
			hand.screen(tab)
			tab.Wait(cornerSays("Working") + " && " + large)
			press := func(selector string) { hand.choose(tab, tab.Middle(selector)) }
			for _, shutting := range []func(){
				func() { press(keepWorking) },
				func() { tab.Press("\u001b") },
				func() { hand.choose(tab, browser.Point{X: 40, Y: 300}) },
				func() { browser.Eval[bool](tab, `(history.back(), true)`) },
			} {
				press(control)
				tab.Wait(stopAsked + ` && history.state?.panel && ` + keepFocused)
				shutting()
				tab.Wait(stopShut + ` && location.pathname === "/overview"`)
			}
			if sent := d.forms(); len(sent) != 0 {
				t.Errorf("without a confirmation, %q was sent", sent)
			}
			press(control)
			tab.Wait(stopAsked)
			press(stopButton)
			tab.Arrives(stop.Path)
			if sent := d.forms(); !slices.Equal(sent, []string{"to=stop"}) {
				t.Errorf("a tap and Stop sent %q", sent)
			}
		})
	}
}

func TestTheCornerSaysHowDendenIs(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	d := &stopStandIn{}
	tab := browser.Open(t, d.before(s)+"/overview")
	tab.Wait(cornerSays("Working"))
	// Only the tab is found as the link to the page Stop. What follows that waits
	// until all that it finds can be seen.
	tab.Wait(`[...document.querySelectorAll('a[href="/stop"]')].map((a) => !!a.closest("nav")).join() === "true"`)
	browser.Eval[any](tab, `(() => { `+catchRead+` window.loaded = true;
		document.dispatchEvent(new Event("visibilitychange")) })()`)
	tab.Wait(`!!window.next && ` + cornerSays("Working"))
	// As the time comes, and until the answer has arrived.
	says := func(status int, body, words string) {
		d.answer(status, body)
		browser.Eval[any](tab, `(() => { const run = window.next; window.next = undefined; run() })()`)
		tab.Wait(`!!window.next && window.loaded && ` + cornerSays(words))
	}
	const color = `getComputedStyle(document.querySelector('` + control + `')).backgroundColor`
	working := browser.Eval[string](tab, color)

	says(http.StatusOK, "true", "Stopped")
	tab.Wait(`document.querySelector('` + control + `').getAttribute("href") === "/stop#den" &&
		document.querySelector('` + control + `').innerText.includes("■")`)
	if stopped := browser.Eval[string](tab, color); stopped == working {
		t.Errorf("Stopped looks as Working does: %s", stopped)
	}
	for _, bad := range []stateAnswer{
		{http.StatusServiceUnavailable, "false"}, {http.StatusOK, "maybe"}, {http.StatusOK, ""}, {http.StatusOK, "false\n"},
	} {
		says(http.StatusOK, "false", "Working")
		says(bad.status, bad.body, "Not known")
	}

	says(http.StatusOK, "false", "Working")
	s.broken.Store(true)
	tab.Wait(`document.body.classList.contains("old") && ` + cornerSays("Not known"))
	s.broken.Store(false)
	tab.Wait(`!document.body.classList.contains("old") && ` + cornerSays("Working"))

	// An open panel stays, with the keyboard, while the page and the state are read.
	tab.Click(tab.Middle(control))
	tab.Wait(stopAsked + " && " + keepFocused)
	s.submit(nil, "afresh", tt.Look("rail"))
	tab.Wait(`!!document.querySelector('main [href*="afresh"], main [data-task="afresh"]')`)
	says(http.StatusOK, "true", "Stopped")
	tab.Wait(stopAsked + " && " + keepFocused)
}

func TestAHiddenPageDoesNotAskForTheState(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	d := &stopStandIn{}
	tab := browser.Open(t, d.before(s)+"/overview")
	tab.Wait(cornerSays("Working"))
	browser.Eval[any](tab, `(() => { `+catchRead+`
		window.asked = 0;
		const send = XMLHttpRequest.prototype.send;
		XMLHttpRequest.prototype.send = function (...body) { window.asked++; return send.apply(this, body) };
		Object.defineProperty(document, "hidden", { get: () => !!window.away });
		document.dispatchEvent(new Event("visibilitychange")) })()`)
	tab.Wait(`window.asked === 1 && !!window.next && ` + cornerSays("Working"))
	if asked := browser.Eval[int](tab, `(() => { window.away = true;
		document.dispatchEvent(new Event("visibilitychange")); window.next(); return window.asked })()`); asked != 1 {
		t.Errorf("a hidden page asked %d more times", asked-1)
	}
	tab.Wait(cornerSays("Not known"))
	browser.Eval[any](tab, `(() => { window.away = false; document.dispatchEvent(new Event("visibilitychange")) })()`)
	tab.Wait(`window.asked === 2 && ` + cornerSays("Working"))
}

func TestTheCornerIsALinkWhereThePageCannotAsk(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	log := (&servertest.Logs{}).Logger()
	acts := authority.Acts{Pool: dbtest.New(t), Log: log}
	link := cornerSays("Not known") + ` && document.querySelector('` + control + `').getAttribute("href") === "/stop#den"`

	// Who did what may not ask. Its scripts and style are those of the site.
	front := s.front(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != authority.ActsPath {
			return false
		}
		acts.ServeHTTP(w, r)
		return true
	})
	tab := browser.Open(t, front+authority.ActsPath)
	tab.Phone(390, 844)
	tab.Wait(link + ` && !document.getElementById("den-stop")`)
	tab.Tap(tab.Middle(control))
	tab.Arrives(stop.Path)

	// Without scripts, on a page that would ask.
	unscripted := s.front(func(w http.ResponseWriter, r *http.Request) bool {
		if strings.HasSuffix(r.URL.Path, ".js") {
			w.WriteHeader(http.StatusServiceUnavailable)
			return true
		}
		return false
	})
	tab = browser.Open(t, unscripted+"/overview")
	tab.Phone(390, 844)
	tab.Wait(link + ` && !document.getElementById("den-stop").checkVisibility()`)

	// The page Stop has none.
	page := httptest.NewRecorder()
	stop.Handler(s.tasks, stop.Owner{}, "start", nil, log).ServeHTTP(page, httptest.NewRequest(http.MethodGet, stop.Path, http.NoBody))
	if page.Code != http.StatusOK || strings.Contains(page.Body.String(), `id="den"`) {
		t.Errorf("the page Stop = %d, with a control", page.Code)
	}
}

// wholeAsking is JavaScript for whether the panel of the control is in the window.
const wholeAsking = `(() => { const b = document.getElementById("den-stop").getBoundingClientRect();
	return b.left >= 0 && b.top >= 0 && b.right <= innerWidth && b.bottom <= innerHeight })()`

func TestTheCornerCoversNothingOnTheMap(t *testing.T) {
	builtFrom(t)
	screens := maps.Clone(hands)
	sideways := hands["phone"]
	sideways.screen = func(tab *browser.Tab) { tab.Phone(844, 390) }
	screens["sideways"] = sideways
	for name, hand := range screens {
		t.Run(name, func(t *testing.T) {
			s := newSite(t, time.Hour)
			twoRequests(s)
			d := &stopStandIn{}
			w := watch(t, d.before(s)+"/overview")
			hand.screen(w.Tab)
			load(w.Tab, `location.assign("/world")`)
			w.Wait(`document.querySelectorAll(".point.placed").length === 3 && ` + rested + " && " +
				cornerSays("Working") + " && " + large + " && " + reached(control) + " && " + apart(".key summary"))
			press := func(selector string) { hand.choose(w.Tab, w.Middle(selector)) }
			// The control asks whether to stop, and leaves all else as it was.
			asks := func(still, after string) {
				w.Wait(large + " && " + reached(control) + " && " + still)
				press(control)
				w.Wait(stopAsked + " && " + wholeAsking + " && " + reached(keepWorking) + " && " + reached(stopButton))
				press(keepWorking)
				w.Wait(after + " && " + still)
			}
			asks("true", stopShut)
			const stillAsked = `!document.querySelector("#den-stop:popover-open") && !!history.state?.panel`

			// The map is still moved.
			at := w.Middle(".viewport")
			if name != "desk" {
				w.Pinch(at, 80, 200)
			} else {
				w.Wheel(at, -100)
			}
			w.Wait(closerMap + " && " + reached(".everything a") + " && " + apart(".everything a"))
			before := browser.Eval[string](w.Tab, placed)
			if name != "desk" {
				w.Swipe(at, at.By(60, 60))
			} else {
				w.Drag(at.X, at.Y, at.X+60, at.Y+60)
			}
			w.Wait(placed + ` !== ` + "`" + before + "`")
			press(".everything a")
			w.Wait(wholeMap)

			// The whole legend is above the control.
			press(".key summary")
			w.Wait(`(() => { const k = document.querySelector(".key"), b = k.getBoundingClientRect();
				return k.open && [b.left + 12, b.right - 12].every((x) => k.contains(document.elementFromPoint(x, b.bottom - 12))) })()`)
			asks(legendOpen+" && "+apart(".key")+" && "+reached(".key summary"), stillAsked)
			press(".key summary")
			w.Wait(`!document.querySelector(".key").open && !history.state?.panel`)

			// The box of a request is above it.
			press(requestButton)
			w.Wait(boxOpen + " && " + reached("#request button"))
			w.Press("\u001b")
			w.Wait(`!` + boxOpen + ` && !history.state?.panel`)

			// A shape is still tapped.
			press(`[data-task="plan/part"] .shape`)
			w.inspects("plan/part")
			w.Wait(`document.querySelector("body > aside").getAnimations().length === 0`)
			const closes = `body > aside [data-panel="close"]`
			open := inspectorShown + ` && document.querySelector("#inspect h3")?.textContent === "plan/part" && ` +
				apart("body > aside") + " && " + apart(closes) + " && " + reached(closes)
			// Above a sheet, it stays at the right.
			if name == "phone" {
				asks(open+` && innerWidth - document.querySelector('`+control+`').getBoundingClientRect().right < 24`, stillAsked)
				w.Phone(844, 390)
			}
			asks(open, stillAsked)
		})
	}
}

func TestALongLegendEndsAboveTheCornerAndScrolls(t *testing.T) {
	builtFrom(t)
	s := newSite(t, time.Hour)
	twoRequests(s)
	d := &stopStandIn{}
	w := watch(t, d.before(s)+"/overview")
	// A narrow window that is too low for the whole legend.
	w.Phone(568, 320)
	load(w.Tab, `location.assign("/world")`)
	w.Wait(`document.querySelectorAll(".point.placed").length === 3 && ` + rested + " && " + cornerSays("Working"))
	w.Tap(w.Middle(".key summary"))
	w.Wait(legendOpen + ` && (() => { const l = document.querySelector(".legend"); return l.scrollHeight > l.clientHeight &&
		l.getBoundingClientRect().bottom <= document.querySelector('` + control + `').getBoundingClientRect().top })() && ` +
		apart(".key") + " && " + reached(".key summary") + " && " + reached(control))
	// The list may coast on after the finger has left, and a tap then only stops it.
	browser.Eval[bool](w.Tab, `(document.querySelector(".legend").addEventListener("scrollend",
		() => window.scrolledLegend = true, { once: true }), true)`)
	at := w.Middle(".legend")
	w.Swipe(at, at.By(0, -40))
	w.Wait(`window.scrolledLegend && document.querySelector(".legend").scrollTop > 0`)
	w.Tap(w.Middle(".key summary"))
	w.Wait(`!` + legendOpen + ` && !history.state?.panel`)
}

func TestTheLastLineOfAPageScrollsClearOfTheCorner(t *testing.T) {
	t.Parallel()
	for name, hand := range hands {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newSite(t, time.Hour)
			d := &stopStandIn{}
			tab := browser.Open(t, d.before(s)+"/tasks")
			hand.screen(tab)
			tab.Wait(cornerSays("Working"))
			browser.Eval[bool](tab, `(document.querySelector("main").style.minHeight = "3000px", scrollTo(0, document.documentElement.scrollHeight), true)`)
			tab.Wait(`scrollY > 500 && document.querySelector("main").getBoundingClientRect().bottom <=
				document.querySelector('` + control + `').getBoundingClientRect().top && ` + reached(control))
			// The bar of a phone leaves, and the control does not.
			if name == "phone" {
				tab.Wait(gone + " && " + large)
			}
		})
	}
}
