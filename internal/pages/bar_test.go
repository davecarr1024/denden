//go:build integration

package pages_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/knowledge"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/plans"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
	"github.com/davecarr1024/denden/internal/trouble"
	"github.com/davecarr1024/denden/internal/view"
)

// JavaScript about the bar of a phone.
const (
	// slim is one bar, with controls large enough to touch, and no row of tabs.
	slim = `document.querySelector("header").offsetHeight <= 48 && document.querySelector("header").scrollWidth <= innerWidth &&
		!document.querySelector("nav").checkVisibility() && !document.getElementById("request")?.checkVisibility() &&
		[...document.querySelectorAll("header .tool, header .name")].filter((c) => c.checkVisibility()).every((c) =>
			c.getBoundingClientRect().width >= 44 && c.getBoundingClientRect().height >= 44)`
	menuOpen = `document.getElementById("menu").matches(":popover-open")`
	boxOpen  = `document.getElementById("request").matches(":popover-open")`
	shut     = `!document.querySelector("header :popover-open") && !history.state?.panel`
	gone     = `document.querySelector("header").getBoundingClientRect().bottom <= 0`
	there    = `document.querySelector("header").getBoundingClientRect().top === 0`
)

func tap(tab *browser.Tab, selector string) {
	browser.Eval[bool](tab, `(document.querySelector('`+selector+`').click(), true)`)
}

const (
	menuButton    = `[popovertarget="menu"]`
	requestButton = `[popovertarget="request"]`
)

func TestEveryPageHasOneSlimBarOnAPhone(t *testing.T) {
	builtFrom(t)
	s := newSite(t, time.Hour)
	s.submit(nil, "job", tt.Look("rail"))
	acts := authority.Acts{Pool: dbtest.New(t), Log: (&servertest.Logs{}).Logger()}
	url := s.front(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != authority.ActsPath {
			return false
		}
		acts.ServeHTTP(w, r)
		return true
	})
	tab := browser.Open(t, url)
	tab.Resize(360, 640)
	for path, name := range map[string]string{
		"/": "World", "/overview": "Overview", "/for-you": "For you", "/changes": "Changes", "/tasks": "Tasks",
		"/execution": "Execution", "/knowledge": "Knowledge", "/views": "Views", "/trouble": "Trouble",
		"/passkey": "Passkey", "/task?id=job": "Task", "/acts": "Who did what",
	} {
		load(tab, `location.assign("`+path+`")`)
		tab.Wait(slim + ` && document.querySelector(".here").textContent === "` + name + `"`)
	}
}

func TestTheMenuAndTheBoxOpenAndCloseOnAPhone(t *testing.T) {
	builtFrom(t)
	s := newSite(t, time.Hour)
	tab := browser.Open(t, s.URL+"/overview")
	tab.Resize(360, 640)
	tab.Wait(slim)

	// The button itself, Escape, a tap beside it, and going back.
	for button, open := range map[string]string{menuButton: menuOpen, requestButton: boxOpen} {
		for _, shutting := range []func(){
			func() { tap(tab, button) },
			func() { tab.Press("\u001b") },
			func() { tap(tab, "main") },
			func() { browser.Eval[bool](tab, `(history.back(), true)`) },
		} {
			tap(tab, button)
			tab.Wait(open + ` && history.state?.panel`)
			shutting()
			tab.Wait(shut)
		}
	}

	// A tap beside does nothing else, also if the browser has closed the panel
	// before its click, as it does for a finger.
	for _, first := range []string{
		``,
		`under.dispatchEvent(new PointerEvent("pointerdown", { bubbles: true })); document.getElementById("request").hidePopover();`,
	} {
		tap(tab, requestButton)
		tab.Wait(boxOpen + ` && history.state?.panel`)
		browser.Eval[bool](tab, `(() => { const under = document.createElement("button");
			under.onclick = () => window.pressed = true; document.body.append(under);
			`+first+` under.click(); under.remove(); return true })()`)
		tab.Wait(shut + ` && !window.pressed`)
	}

	// The menu opens under the bar, over the page, and marks the page.
	tap(tab, menuButton)
	tab.Wait(menuOpen + ` && document.getElementById("menu").getBoundingClientRect().top === 48 &&
		document.querySelector("nav [aria-current]").textContent === "Overview" &&
		document.getElementById("read").innerText.startsWith("as of") &&
		[...document.querySelectorAll("nav a")].every((a) => a.getBoundingClientRect().height >= 44)`)
	// Only one is open at a time.
	tap(tab, requestButton)
	tab.Wait(boxOpen + ` && !` + menuOpen + ` && document.activeElement.name === "wish"`)

	// Text is kept when it is closed and on another page, and the button says so.
	writeRequest(tab, "Half a request")
	const some = `document.querySelector(".some").checkVisibility() && ` + requestText + ` === "Half a request"`
	tap(tab, requestButton)
	tab.Wait(shut + " && " + some)
	tap(tab, menuButton)
	tab.Wait(menuOpen + ` && history.state?.panel`)
	tab.Follow(`nav [href="/tasks"]`)
	tab.Wait(`location.pathname === "/tasks" && ` + some)
	// The link took the place of the menu's entry, so one step goes back.
	load(tab, `history.back()`)
	tab.Wait(`location.pathname === "/overview" && ` + some + " && " + shut)

	// A page that refreshes itself leaves what is open alone.
	tap(tab, requestButton)
	browser.Eval[bool](tab, `(window.opened = performance.now(), true)`)
	tab.Wait(`performance.getEntriesByType("resource").filter((r) => r.initiatorType === "fetch" && r.startTime > opened).length > 1 && ` +
		boxOpen + " && " + some)
	tap(tab, menuButton)
	browser.Eval[bool](tab, `(window.opened = performance.now(), true)`)
	tab.Wait(`performance.getEntriesByType("resource").filter((r) => r.initiatorType === "fetch" && r.startTime > opened).length > 1 && ` + menuOpen)

	// Once it is sent, the box is closed, and the page says what became of it.
	tap(tab, requestButton)
	tab.Wait(boxOpen)
	tab.Follow("#request button")
	tab.Wait(`location.pathname === "/for-you" && !!document.getElementById("taken") && ` + shut + " && " + requestText + ` === ""`)
}

// The browser tells the page of its new width only with the next frame, and a panel
// can be opened before that.
func TestAPanelStaysOpenInAWindowThatHasJustBecomeNarrow(t *testing.T) {
	builtFrom(t)
	s := newSite(t, time.Hour)
	tab := browser.Open(t, s.URL+"/overview")
	for range 8 {
		tab.Resize(1200, 800)
		tab.Wait(`document.querySelector("nav").checkVisibility() && ` + shut)
		tab.Resize(360, 640)
		tap(tab, menuButton)
		browser.Eval[bool](tab, `(window.drawn = false, requestAnimationFrame(() => requestAnimationFrame(() => drawn = true)), true)`)
		tab.Wait(`drawn`)
		if !browser.Eval[bool](tab, menuOpen) {
			t.Fatal("the menu closed by itself")
		}
	}
}

func TestThePanelsOfAPhoneWorkWithoutScripts(t *testing.T) {
	builtFrom(t)
	s := newSite(t, time.Hour)
	url := s.front(func(w http.ResponseWriter, r *http.Request) bool {
		if !strings.HasSuffix(r.URL.Path, ".js") {
			return false
		}
		w.WriteHeader(http.StatusServiceUnavailable)
		return true
	})
	tab := browser.Open(t, url+"/overview")
	tab.Resize(360, 640)
	tab.Wait(slim)

	tap(tab, menuButton)
	tab.Wait(menuOpen)
	tab.Follow(`nav [href="/tasks"]`)
	tab.Wait(`location.pathname === "/tasks" && ` + slim)
	tap(tab, requestButton)
	tab.Wait(boxOpen)
	writeRequest(tab, "A quieter ring.")
	tab.Wait(`document.querySelector("#request .why").checkVisibility() &&
		document.querySelector("#request .why").textContent.includes("can become public on GitHub")`)
	tab.Follow("#request button")
	tab.Wait(`location.pathname === "/for-you" && !!document.getElementById("taken")`)
	if sent, made := s.requested.Load(), s.requests(); sent != 1 || made != 1 {
		t.Errorf("the form was sent %d times, and there are %d requests; want 1 and 1", sent, made)
	}
}

// A refresh changes the address and the page while something is open, and after
// an answer it shows another page.
func TestARefreshLeavesTheBarInOrder(t *testing.T) {
	builtFrom(t)
	s := asked(t, "first")
	s.submit(nil, "job", tt.Look("rail"))
	tab := browser.Open(t, s.URL+"/?id=job")
	tab.Resize(360, 640)
	tab.Wait(slim)
	tap(tab, menuButton)
	tab.Wait(menuOpen + ` && history.state?.panel`)
	s.submit(nil, "more", tt.Look("rail"))
	// The map is drawn anew, and the entry of the menu is still marked.
	tab.Wait(`!!document.querySelector('[data-task="more"]') && ` + menuOpen + ` && history.state?.panel`)
	tap(tab, menuButton)
	tab.Wait(shut)

	load(tab, `location.assign("/decision?id=first")`)
	tab.Wait(`document.querySelector(".here").textContent === "Decision"`)
	tab.Follow(`[value="yes"]`)
	tab.Wait(`location.pathname === "/for-you" && document.querySelector(".here").textContent === "For you"`)
}

// The browser reports that a window became narrow only with its next frame, which
// may be after a menu was opened in it.
func TestAMenuStaysOpenAsTheWindowBecomesNarrow(t *testing.T) {
	builtFrom(t)
	s := newSite(t, time.Hour)
	tab := browser.Open(t, s.URL+"/overview")
	tab.Resize(1000, 640)
	// A wide window has no button for the menu. This listener is added after the
	// one of the page, so it hears of a change after the page has acted on it.
	browser.Eval[bool](tab, `(matchMedia("(max-width: 49.99rem), (max-height: 30rem)").addEventListener("change", () => window.reported = true),
		document.getElementById("menu").showPopover(), true)`)
	tab.Wait(menuOpen + ` && history.state?.panel`)

	tab.Resize(360, 640)
	tab.Wait(`window.reported`)
	if !browser.Eval[bool](tab, menuOpen) {
		t.Fatal("the menu closed as the window became narrow")
	}

	tab.Resize(1000, 640)
	tab.Wait(shut)
}

// needing serves the pages of a site with a reader of what needs the owner.
func needing(s *site, tasks taskv1connect.TaskServiceClient, noticed func(context.Context) (trouble.Report, error)) string {
	s.t.Helper()
	log := (&servertest.Logs{}).Logger()
	pool := dbtest.New(s.t)
	server := httptest.NewServer(pages.Handler(pages.API{
		Tasks: s.tasks, Knowledge: knowledge.NewService(pool, log), Views: view.NewService(pool, log),
		Plans: plans.NewService(pool, log), Trouble: noticed, Needs: pages.Needs(tasks, noticed),
	}, "denden", "", log))
	s.t.Cleanup(server.Close)
	return server.URL
}

func TestTheBarGivesWay(t *testing.T) {
	builtFrom(t)
	s := newSite(t, time.Hour)
	tab := browser.Open(t, needing(s, s.tasks, nil)+"/overview")
	tab.Resize(360, 640)
	tab.Wait(slim)
	// Outside main, which a refresh replaces.
	browser.Eval[bool](tab, `(document.body.style.minHeight = "3000px", true)`)
	scroll := func(to, want string) {
		browser.Eval[bool](tab, `(scrollTo(0, `+to+`), true)`)
		tab.Wait(want)
	}
	scroll("600", gone)
	scroll("500", there)
	scroll("700", gone)
	scroll("0", there)
	scroll("600", gone)
	browser.Eval[bool](tab, `(document.querySelector('`+menuButton+`').focus({ preventScroll: true }), true)`)
	tab.Wait(there)
	// It stays while something is open, and closing it leaves the page where it is.
	tap(tab, menuButton)
	tab.Wait(menuOpen + ` && history.state?.panel`)
	scroll("900", menuOpen+" && "+there)
	tap(tab, menuButton)
	tab.Wait(shut + ` && scrollY === 900`)
	scroll("1000", gone)
	// What needs the owner changes.
	s.submit(nil, "ask", tt.Review("draft"))
	tab.Wait(there + ` && document.querySelector("#needs .waits").textContent.includes("1 waiting for you")`)
	// With less motion it does not glide.
	tab.ReduceMotion()
	tab.Wait(`getComputedStyle(document.querySelector("header")).transitionDuration === "0s"`)
}

// waitingFails is a scheduler that cannot say what waits for a person.
type waitingFails struct {
	taskv1connect.TaskServiceClient
}

func (w waitingFails) List(ctx context.Context, r *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	if r.Msg.WaitingForPerson {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("no list"))
	}
	return w.TaskServiceClient.List(ctx, r)
}

func TestTheBarSaysWhatNeedsTheOwner(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	s.submit(nil, "ask", tt.Review("draft"))
	var report atomic.Value
	var broken atomic.Bool
	noticed := func(context.Context) (trouble.Report, error) {
		if broken.Load() {
			return trouble.Report{}, errors.New("no report")
		}
		return report.Load().(trouble.Report), nil
	}
	report.Store(trouble.Report{Cases: []trouble.Open{{}, {}}})
	url := needing(s, s.tasks, noticed)
	tab := browser.Open(t, url+"/overview")
	tab.Resize(360, 640)
	tab.Wait(slim + ` && document.querySelector('#needs a[href="/for-you"]').textContent.includes("1 waiting for you") &&
		document.querySelector('#needs a[href="/trouble"]').textContent.includes("2 open in Trouble")`)

	expect := func(url string, parts, lacks []string) {
		t.Helper()
		status, body := servertest.Get(t, url+"/tasks")
		if status != http.StatusOK {
			t.Fatalf("the page gave %d", status)
		}
		for _, part := range parts {
			if !strings.Contains(body, part) {
				t.Errorf("the page lacks %q", part)
			}
		}
		for _, part := range lacks {
			if strings.Contains(body, part) {
				t.Errorf("the page has %q", part)
			}
		}
	}
	report.Store(trouble.Report{})
	expect(url, []string{"waiting for you"}, []string{"open in Trouble", "Trouble: not known"})
	report.Store(trouble.Report{Stale: true})
	expect(url, []string{"Trouble: not known"}, nil)
	report.Store(trouble.Report{Stale: true, Cases: []trouble.Open{{}}})
	expect(url, []string{"open in Trouble, which may be out of date"}, []string{"Trouble: not known"})
	broken.Store(true)
	expect(needing(s, waitingFails{s.tasks}, noticed), []string{"Questions for you: not known", "Trouble: not known"}, nil)
	// Nobody who notices is not the same as nothing noticed.
	needs := pages.Needs(s.tasks, nil)(t.Context())
	if !needs.CasesUnknown || needs.Questions != 1 {
		t.Errorf("without trouble, what needs the owner is %+v", needs)
	}
}

func TestAWideWindowHasNoBar(t *testing.T) {
	builtFrom(t)
	s := newSite(t, time.Hour)
	tab := browser.Open(t, s.URL+"/overview")
	tab.Resize(1200, 800)
	tab.Wait(`document.querySelector("nav").checkVisibility() && document.getElementById("request").checkVisibility() &&
		document.getElementById("read").checkVisibility() &&
		![...document.querySelectorAll("header .tool, .here, #needs")].some((c) => c.checkVisibility())`)
	browser.Eval[bool](tab, `(document.querySelector("main").style.minHeight = "3000px", scrollTo(0, 1000), true)`)
	tab.Wait(`scrollY > 500 && ` + there)
	// A phone held sideways has the bar.
	tab.Resize(844, 390)
	tab.Wait(`document.querySelector('` + menuButton + `').checkVisibility() && !document.querySelector("nav").checkVisibility()`)
}
