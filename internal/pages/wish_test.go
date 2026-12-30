//go:build integration

package pages_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
	_ "unsafe" // To stand in for the linker.

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

//go:linkname commit github.com/davecarr1024/denden/internal/build.commit
var commit string

// builtFrom makes the program one that was built from a commit, until the test ends.
// A test that calls it does not run beside others, because the commit is the program's.
func builtFrom(t *testing.T) {
	t.Helper()
	before := commit
	commit = "0123456789abcdef0123456789abcdef01234567"
	t.Cleanup(func() { commit = before })
}

// JavaScript about the box of a request.
const (
	requestText = `document.querySelector("#request textarea").value`
	// atRest is one line, without the sentence about what sending does.
	atRest = `(() => { const f = document.getElementById("request");
		return f.querySelector("textarea").getBoundingClientRect().height < 50 && !f.querySelector(".why").checkVisibility() })()`
	// inUse is a few lines and no more, with the sentence, above the page and not on it.
	inUse = `(() => { const f = document.getElementById("request"), high = f.querySelector("textarea").getBoundingClientRect().height;
		return high > 80 && high < 125 && f.querySelector(".why").checkVisibility() &&
			f.getBoundingClientRect().bottom <= document.querySelector("main").getBoundingClientRect().top })()`
	// fits is a page no wider than its window, with its tabs on one line.
	fits = `document.documentElement.scrollWidth <= innerWidth && document.querySelector("nav").getBoundingClientRect().height < 40`
)

// writeRequest types into the box of a request.
func writeRequest(tab *browser.Tab, text string) {
	browser.Eval[bool](tab, fmt.Sprintf(`(() => { const box = document.querySelector("#request textarea");
		box.focus(); box.value = %q; box.dispatchEvent(new Event("input", { bubbles: true })); return true })()`, text))
}

// requests counts the requests that the scheduler has.
func (s *site) requests() int {
	s.t.Helper()
	listed, err := s.tasks.List(s.t.Context(), connect.NewRequest(&taskv1.ListRequest{Roots: true}))
	s.must(err)
	return len(listed.Msg.Tasks)
}

func TestNoRequestIsAskedForWithoutACommit(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	for _, path := range []string{"/", "/for-you", "/world", "/tasks"} {
		s.lacks(path, `action="/wish"`)
	}
}

func TestEveryPageHasTheBoxOfARequest(t *testing.T) {
	builtFrom(t)
	s := newSite(t, time.Hour)
	s.submit(nil, "job", tt.Look("rail"))
	for _, path := range []string{"/", "/for-you", "/world", "/changes", "/tasks", "/execution", "/knowledge", "/views", "/passkey", "/task?id=job"} {
		s.expect(path, http.StatusOK, `action="/wish"`, "What you write can become public on GitHub.", "count up to 2 dollars", "Send request")
	}
	s.expect("/task?id=missing", http.StatusNotFound, "There is no such task.", `action="/wish"`)
	unread, _ := open(&flaky{failAt: 1}, "/tasks")
	if unread.Code != http.StatusServiceUnavailable || !strings.Contains(unread.Body.String(), `action="/wish"`) {
		t.Errorf("a page that could not read = %d %s", unread.Code, unread.Body)
	}
	// An address cannot claim that something was taken.
	s.lacks("/for-you?sent=missing", `id="taken"`)
	s.lacks("/for-you?sent=job", `id="taken"`)
}

func TestARequestOnAPhoneAndWideWithAndWithoutScripts(t *testing.T) {
	builtFrom(t)
	for name, test := range map[string]struct {
		width, height int64
		scriptless    bool
	}{
		"phone":                  {390, 844, false},
		"phone without a script": {390, 844, true},
		"wide":                   {1280, 800, false},
		"wide without a script":  {1280, 800, true},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSite(t, time.Hour)
			s.scriptless.Store(test.scriptless)
			s.submit(nil, "job", tt.Look("rail"))
			s.claim("ann")
			tab := browser.Open(t, s.URL+"/world")
			tab.Resize(test.width, test.height)
			tab.Wait(atRest + " && " + fits)

			writeRequest(tab, "1\n2\n3\n4\n5\n6\n7\n8")
			tab.Wait(inUse + " && " + fits)
			if covered := browser.Eval[bool](tab, `document.getElementById("request").getBoundingClientRect().bottom > document.querySelector(".map").getBoundingClientRect().top`); covered {
				t.Error("the box covers the map")
			}
			writeRequest(tab, "")
			browser.Eval[bool](tab, `(document.activeElement.blur(), true)`)
			tab.Wait(atRest)

			// The tabs and the box stay in view while the page scrolls.
			browser.Eval[bool](tab, `(document.querySelector("main").style.minHeight = "3000px", scrollTo(0, 1000), true)`)
			tab.Wait(`scrollY > 500 && document.querySelector("nav").getBoundingClientRect().top >= 0 &&
				document.getElementById("request").getBoundingClientRect().top >= 0 &&
				document.getElementById("request").getBoundingClientRect().bottom < innerHeight / 3`)

			writeRequest(tab, "A quieter ring.")
			tab.Follow("#request button")
			tab.Wait(`location.pathname === "/for-you" && !!document.querySelector('#taken a[href^="/task?id=wish-"]') &&
				document.getElementById("taken").innerText.includes("Your request was taken") &&
				!!document.querySelector('#pending a[href^="/task?id=wish-"]') && ` + requestText + ` === "" &&
				sessionStorage.getItem("request-draft") === null`)
			if sent, made := s.requested.Load(), s.requests(); sent != 1 || made != 2 {
				t.Errorf("the form was sent %d times, and there are %d requests; want 1, and the job and one more", sent, made)
			}
		})
	}
}

func TestAHalfWrittenRequestIsNotLost(t *testing.T) {
	builtFrom(t)
	s := newSite(t, time.Hour)
	tab := browser.Open(t, s.URL)
	writeRequest(tab, "Half a request")
	browser.Eval[bool](tab, `(window.typed = performance.now(), true)`)
	// The page asks for itself again, with a new key, and must not lose what was typed.
	tab.Wait(`performance.getEntriesByType("resource").filter((r) => r.initiatorType === "fetch" && r.startTime > typed).length > 1`)
	const stillThere = requestText + ` === "Half a request"`
	tab.Wait(stillThere)
	// A page that arrived without the box is given it, with the text.
	browser.Eval[bool](tab, `(document.getElementById("request").remove(), true)`)
	tab.Wait(`!!document.querySelector("header #request") && ` + stillThere)

	// Another tab of Den, a reload, a page with a problem, and the way back.
	tab.Follow(`nav [href="/tasks"]`)
	tab.Wait(`location.pathname === "/tasks" && ` + stillThere)
	load(tab, `location.reload()`)
	tab.Wait(stillThere)
	load(tab, `location.assign("/task?id=missing")`)
	tab.Wait(`location.pathname === "/task" && ` + stillThere)
	tab.Follow(`nav [href="/"]`)
	tab.Wait(`location.pathname === "/" && ` + stillThere)

	// A request that is refused was not sent, and is kept.
	browser.Eval[bool](tab, `(document.querySelector("#request [name=key]").value = "another", true)`)
	tab.Follow("#request button")
	load(tab, `location.assign("/")`)
	tab.Wait(`!!document.getElementById("request") && ` + stillThere)
	if made := s.requests(); made != 0 {
		t.Errorf("there are %d requests, want none", made)
	}
}

func TestARequestIsSentWhenTheBrowserRefusesStorage(t *testing.T) {
	builtFrom(t)
	s := newSite(t, time.Hour)
	tab := browser.Open(t, s.URL)
	browser.Eval[bool](tab, `(Object.defineProperty(window, "sessionStorage", { get: () => { throw new Error("refused") } }), true)`)
	writeRequest(tab, "A quieter ring.")
	tab.Follow("#request button")
	tab.Wait(`location.pathname === "/for-you" && !!document.getElementById("taken")`)
	if sent, made := s.requested.Load(), s.requests(); sent != 1 || made != 1 {
		t.Errorf("the form was sent %d times, and there are %d requests; want 1 and 1", sent, made)
	}
}

func TestARequestStaysWhenADecisionIsAnswered(t *testing.T) {
	builtFrom(t)
	s := asked(t, "first")
	tab := browser.Open(t, s.URL+"/decision?id=first")
	writeRequest(tab, "Half a request")
	// The answer that a script sends shows For you, and leaves the box as it is.
	tab.Follow(`[value="yes"]`)
	tab.Wait(`location.pathname === "/for-you" && ` + requestText + ` === "Half a request"`)
}
