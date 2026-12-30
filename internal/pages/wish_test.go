//go:build integration

package pages_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
	_ "unsafe" // To stand in for the linker.

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/propose"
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

// aProposal is a scheduler whose list no longer reaches a proposal, which it
// still returns by name, unless it cannot.
type aProposal struct {
	*flaky
	err error
}

func (a aProposal) Get(_ context.Context, r *connect.Request[taskv1.GetRequest]) (*connect.Response[taskv1.GetResponse], error) {
	return connect.NewResponse(&taskv1.GetResponse{Task: &taskv1.Task{Id: r.Msg.Id, Contract: propose.Propose.Name}}), a.err
}

func TestAnOldProposalIsStillSaidToBeTaken(t *testing.T) {
	t.Parallel()
	found, _ := open(aProposal{flaky: &flaky{}}, "/for-you?sent=old")
	if found.Code != http.StatusOK || !strings.Contains(found.Body.String(), `id="taken" data-key="old"`) {
		t.Errorf("a proposal that is not listed = %d %s", found.Code, found.Body)
	}
	unread, _ := open(aProposal{&flaky{}, connect.NewError(connect.CodeUnavailable, errors.New("away"))}, "/for-you?sent=old")
	if unread.Code != http.StatusServiceUnavailable {
		t.Errorf("a proposal that cannot be read = %d %s", unread.Code, unread.Body)
	}
}

// TestARequestWhoseAnswerIsLost stands in for a lost answer: the script hears
// that the form is sent, but the browser shows nothing of what came of it.
func TestARequestWhoseAnswerIsLost(t *testing.T) {
	builtFrom(t)
	s := newSite(t, time.Hour)
	tab := browser.Open(t, s.URL)
	const (
		key  = `document.querySelector("#request [name=key]").value`
		note = `(document.getElementById("request").dispatchEvent(new Event("submit", { bubbles: true })), ` + key + `)`
		text = "A quieter ring."
	)
	writeRequest(tab, text)
	first := browser.Eval[string](tab, note)

	// The same text keeps its key on another page, and an edited one does not.
	load(tab, `location.assign("/tasks")`)
	tab.Wait(fmt.Sprintf(`location.pathname === "/tasks" && %s === %q && %s === %q`, requestText, text, key, first))
	writeRequest(tab, text+" By night.")
	if edited := browser.Eval[string](tab, key); edited == first {
		t.Error("an edited text has the key of the one that was sent")
	}

	// For you cannot say at first that it was taken, and says so on a refresh.
	second := browser.Eval[string](tab, note)
	load(tab, `location.assign("/for-you?sent=`+second+`")`)
	tab.Wait(fmt.Sprintf(`location.search === "?sent=%s" && %s === %q && !document.getElementById("taken")`, second, key, second))
	browser.Eval[bool](tab, `(fetch("/wish", { method: "POST", body: new URLSearchParams(new FormData(document.getElementById("request"))) }), true)`)
	tab.Wait(fmt.Sprintf(`!!document.getElementById("taken") && %s === "" && %s !== %q &&
		sessionStorage.getItem("request-draft") === null`, requestText, key, second))
	if made := s.requests(); made != 1 {
		t.Errorf("there are %d requests, want 1", made)
	}
}

func TestARequestOnAPhoneAndWideWithAndWithoutScripts(t *testing.T) {
	builtFrom(t)
	for name, scriptless := range map[string]bool{"with a script": false, "without a script": true} {
		t.Run(name, func(t *testing.T) {
			s := newSite(t, time.Hour)
			s.scriptless.Store(scriptless)
			s.submit(nil, "job", tt.Look("rail"))
			s.claim("ann")
			tab := browser.Open(t, s.URL+"/world")
			for _, size := range [][2]int64{{390, 844}, {1280, 800}} {
				tab.Resize(size[0], size[1])
				tab.Wait(atRest + " && " + fits)

				writeRequest(tab, "1\n2\n3\n4\n5\n6\n7\n8")
				tab.Wait(inUse + " && " + fits)
				if covered := browser.Eval[bool](tab, `document.getElementById("request").getBoundingClientRect().bottom > document.querySelector(".map").getBoundingClientRect().top`); covered {
					t.Errorf("the box covers the map at width %d", size[0])
				}
				writeRequest(tab, "")
				browser.Eval[bool](tab, `(document.activeElement.blur(), true)`)
				tab.Wait(atRest)

				// The tabs and the box stay in view while the page scrolls.
				browser.Eval[bool](tab, `(document.querySelector("main").style.minHeight = "3000px", scrollTo(0, 1000), true)`)
				tab.Wait(`scrollY > 500 && document.querySelector("nav").getBoundingClientRect().top >= 0 &&
					document.getElementById("request").getBoundingClientRect().top >= 0 &&
					document.getElementById("request").getBoundingClientRect().bottom < innerHeight / 3`)
				browser.Eval[bool](tab, `(document.querySelector("main").style.minHeight = "", scrollTo(0, 0), true)`)
				tab.Wait(`scrollY === 0`)
			}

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
