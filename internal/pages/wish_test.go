//go:build integration

package pages_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	_ "unsafe" // To stand in for the linker.

	"connectrpc.com/connect"

	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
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
	for _, path := range []string{"/overview", "/for-you", "/world", "/tasks"} {
		s.lacks(path, `action="/wish"`)
	}
}

func TestEveryPageHasTheBoxOfARequest(t *testing.T) {
	builtFrom(t)
	s := newSite(t, time.Hour)
	s.submit(nil, "job", tt.Look("rail"))
	for _, path := range []string{"/overview", "/for-you", "/world", "/changes", "/tasks", "/execution", "/knowledge", "/views", "/passkey", "/task?id=job"} {
		s.expect(path, http.StatusOK, `action="/wish"`, "What you write can become public on GitHub.", "count up to 2 dollars", "takes 1333 characters", "Send request")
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

// A phone has the box in its bar, which bar_test.go tries.
func TestARequestOnAWideWindowWithAndWithoutScripts(t *testing.T) {
	builtFrom(t)
	for name, test := range map[string]struct {
		width, height int64
		scriptless    bool
	}{
		"wide":                  {1280, 800, false},
		"wide without a script": {1280, 800, true},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSite(t, time.Hour)
			s.submit(nil, "job", tt.Look("rail"))
			s.claim("ann")
			// With scripts, the map of the world has the box in a panel that opens
			// over it, and so the box in the header is tried on another page.
			page := s.URL + "/overview"
			if test.scriptless {
				// No script at all: the one that draws the map would also put the box
				// away, though the one that keeps the page current did not arrive.
				page = s.front(func(w http.ResponseWriter, r *http.Request) bool {
					if !strings.HasSuffix(r.URL.Path, ".js") {
						return false
					}
					w.WriteHeader(http.StatusServiceUnavailable)
					return true
				}) + "/world"
			}
			tab := browser.Open(t, page)
			tab.Resize(test.width, test.height)
			tab.Wait(atRest + " && " + fits)

			writeRequest(tab, "1\n2\n3\n4\n5\n6\n7\n8")
			tab.Wait(inUse + " && " + fits)
			if test.scriptless {
				if covered := browser.Eval[bool](tab, `document.getElementById("request").getBoundingClientRect().bottom > document.querySelector(".map").getBoundingClientRect().top`); covered {
					t.Error("the box covers the map")
				}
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
			listed, err := s.tasks.List(t.Context(), connect.NewRequest(&taskv1.ListRequest{Roots: true}))
			s.must(err)
			for _, made := range listed.Msg.Tasks {
				if strings.HasPrefix(made.Id, "wish-") && (made.Origin.GetKind() != "box" || made.Origin.GetLink() != "") {
					t.Errorf("the request of the box has the origin {%v}", made.Origin)
				}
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
	tab.Follow(`nav [href="/execution"]`)
	tab.Wait(`location.pathname === "/execution" && ` + stillThere)
	load(tab, `location.reload()`)
	tab.Wait(stillThere)
	load(tab, `location.assign("/task?id=missing")`)
	tab.Wait(`location.pathname === "/task" && ` + stillThere)
	tab.Follow(`nav [href="/bootstrap"]`)
	tab.Wait(`location.pathname === "/bootstrap" && ` + stillThere)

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

// sentKey is JavaScript for whether the box would send under the key that was sent.
const sentKey = `document.querySelector("#request [name=key]").value === sessionStorage.getItem("request-sent")`

// front is the site behind something that answers in its place where it says so.
func (s *site) front(instead func(http.ResponseWriter, *http.Request) bool) string {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !instead(w, r) {
			s.Config.Handler.ServeHTTP(w, r)
		}
	}))
	s.t.Cleanup(server.Close)
	return server.URL
}

func TestARequestWhoseReplyWasLostKeepsItsKeyUntilItIsChanged(t *testing.T) {
	builtFrom(t)
	for name, test := range map[string]struct {
		changed string
		want    int
	}{
		"sent again":  {"", 1},
		"and changed": {"A louder ring.", 2},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSite(t, time.Hour)
			var lost atomic.Bool
			url := s.front(func(w http.ResponseWriter, r *http.Request) bool {
				if r.Method != http.MethodPost || lost.Swap(true) {
					return false
				}
				s.Config.Handler.ServeHTTP(httptest.NewRecorder(), r)
				http.Error(w, "The reply was lost.", http.StatusServiceUnavailable)
				return true
			})
			tab := browser.Open(t, url)
			writeRequest(tab, "A quieter ring.")
			tab.Follow("#request button")
			load(tab, `location.assign("/tasks")`)
			tab.Wait(`location.pathname === "/tasks" && ` + requestText + ` === "A quieter ring." && ` + sentKey)
			if test.changed != "" {
				sent := browser.Eval[string](tab, `sessionStorage.getItem("request-sent")`)
				writeRequest(tab, test.changed)
				tab.Wait(fmt.Sprintf(`(() => { const key = document.querySelector("#request [name=key]").value;
					return key !== %q && /^wish-[a-z2-7]{26}$/.test(key) })()`, sent))
			}
			tab.Follow("#request button")
			tab.Wait(`location.pathname === "/for-you" && !!document.getElementById("taken") && ` + requestText + ` === ""`)
			if made := s.requests(); made != test.want {
				t.Errorf("there are %d requests, want %d", made, test.want)
			}
		})
	}
}

func TestATakenRequestLeavesTheBoxOnceThePageCanBeRead(t *testing.T) {
	builtFrom(t)
	for name, test := range map[string]struct{ changed, left string }{
		"as it was sent":    {"", ""},
		"changed meanwhile": {"A louder ring.", "A louder ring."},
	} {
		t.Run(name, func(t *testing.T) {
			s := newSite(t, time.Hour)
			problem, _ := open(&flaky{failAt: 1}, "/for-you")
			var readable atomic.Bool
			url := s.front(func(w http.ResponseWriter, r *http.Request) bool {
				if r.URL.Path != "/for-you" || readable.Load() {
					return false
				}
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(problem.Code)
				_, _ = w.Write(problem.Body.Bytes())
				return true
			})
			tab := browser.Open(t, url)
			writeRequest(tab, "A quieter ring.")
			tab.Follow("#request button")
			tab.Wait(`location.pathname === "/for-you" && ` + requestText + ` === "A quieter ring."`)
			if test.changed != "" {
				writeRequest(tab, test.changed)
			}
			readable.Store(true)
			tab.Wait(fmt.Sprintf(`!!document.getElementById("taken") && %s === %q && (sessionStorage.getItem("request-draft") ?? "") === %q`,
				requestText, test.left, test.left))
		})
	}
}

func TestGoingBackDoesNotEmptyTheBox(t *testing.T) {
	builtFrom(t)
	for name, scriptless := range map[string]bool{"with a script": false, "without a script": true} {
		t.Run(name, func(t *testing.T) {
			s := newSite(t, time.Hour)
			s.scriptless.Store(scriptless)
			tab := browser.Open(t, s.URL)
			writeRequest(tab, "Half a request")
			tab.Follow(`nav [href="/execution"]`)
			want := "Half a request"
			if !scriptless {
				// What the tab keeps is newer than what the browser saw on the page before.
				want = "Half a request, and more"
				writeRequest(tab, want)
			}
			load(tab, `history.back()`)
			tab.Wait(fmt.Sprintf(`location.pathname === "/" && %s === %q`, requestText, want))
		})
	}
}

// A page that the browser kept whole runs no script anew when it is shown again. The
// test says that it was, because a browser need not keep a page that is not to be stored.
func TestAPageShownAgainWholeTakesWhatTheTabHolds(t *testing.T) {
	builtFrom(t)
	s := newSite(t, time.Hour)
	tab := browser.Open(t, s.URL)
	writeRequest(tab, "Half a request")
	again := func(change string) {
		browser.Eval[bool](tab, fmt.Sprintf(`(() => { %s;
			dispatchEvent(new PageTransitionEvent("pageshow", { persisted: true })); return true })()`, change))
	}
	const newer = requestText + ` === "Half a request, and more"`

	again(`sessionStorage.setItem("request-draft", "Half a request, and more")`)
	tab.Wait(newer)
	sent := "wish-" + strings.Repeat("a", 26)
	again(fmt.Sprintf(`sessionStorage.setItem("request-sent", %q)`, sent))
	tab.Wait(newer + " && " + sentKey)
	// A key that the tab no longer holds as sent is not used for another text.
	again(`sessionStorage.removeItem("request-sent")`)
	tab.Wait(fmt.Sprintf(`%s && document.querySelector("#request [name=key]").value !== %q`, newer, sent))
	// What was taken meanwhile does not stay.
	again(`sessionStorage.removeItem("request-draft")`)
	tab.Wait(requestText + ` === ""`)
}

func TestATextThatFitsTheBoxIsTaken(t *testing.T) {
	builtFrom(t)
	s := newSite(t, time.Hour)
	tab := browser.Open(t, s.URL)
	// A character of one UTF-16 unit, as the browser counts, has at most 3 bytes.
	most := browser.Eval[int](tab, `document.querySelector("#request textarea").maxLength`)
	if most <= 0 || 3*most > 4000 {
		t.Fatalf("the box takes %d characters, which can be more than 4000 bytes", most)
	}
	writeRequest(tab, strings.Repeat("字", most))
	tab.Follow("#request button")
	tab.Wait(`location.pathname === "/for-you" && !!document.getElementById("taken")`)
}

func TestForYouShowsHowARequestBeginsAndHowItEnded(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	wish := func(key, text string) {
		s.submit(nil, key, tt.Any(propose.Propose.Name, &proposalv1.ProposeRequest{Wish: text}))
	}
	cancel := func(key string) {
		_, err := s.tasks.Cancel(t.Context(), connect.NewRequest(&taskv1.CancelRequest{Id: key, Reason: "Not wanted after all."}))
		s.must(err)
	}
	failed, cancelled, pending := propose.NewWishKey(), propose.NewWishKey(), propose.NewWishKey()

	wish(failed, "A ring that sings.")
	claimed, err := s.tasks.Claim(t.Context(), connect.NewRequest(&taskv1.ClaimRequest{
		Worker: "ann", Offers: []*taskv1.Offer{{Contract: propose.Propose.Name, ContractVersion: propose.Propose.Version, Implementation: "plan", ImplementationVersion: "v1"}},
	}))
	s.must(err)
	_, err = s.tasks.Finish(t.Context(), connect.NewRequest(&taskv1.FinishRequest{Lease: claimed.Msg.Lease, Result: &taskv1.FinishRequest_Failure{
		Failure: &taskv1.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "Rings cannot sing."},
	}}))
	s.must(err)
	wish(cancelled, "A ring that hums.")
	cancel(cancelled)
	wish(pending, strings.Repeat("é", 80)+"and the rest")
	// Not from the box.
	wish("typed", "A ring from a terminal.")
	cancel("typed")

	s.expect("/for-you", http.StatusOK, "Failed or cancelled requests", "A ring that sings.", ">failed</span>", "Rings cannot sing.",
		"A ring that hums.", ">cancelled</span>", "Not wanted after all.", "Being prepared for you", strings.Repeat("é", 80)+"…")
	s.lacks("/for-you", "and the rest")
	s.lacks("/for-you", "A ring from a terminal.")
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
