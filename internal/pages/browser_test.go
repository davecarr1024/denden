//go:build integration

package pages_test

import (
	"context"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/anypb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/build"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/knowledge"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/plans"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/scheduler"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
	"github.com/davecarr1024/denden/internal/view"
)

const (
	limit = 30 * time.Second

	look   = "denden.testing.v1.WritingService.Look"
	review = "denden.testing.v1.WritingService.Review"
)

// site is a scheduler and its pages. Nothing ends its expired leases unless a
// command touches their tree.
type site struct {
	*httptest.Server
	t      *testing.T
	tasks  *scheduler.Service
	items  *knowledge.Service
	views  *view.Service
	broken atomic.Bool // Whether the server answers only with errors.
	slow   atomic.Bool // Whether the script arrives late. After it, no page answers.

	hanging atomic.Bool

	scriptless atomic.Bool // Whether scripts cannot be had.

	person atomic.Value // A contract that a person fulfils too, besides Review.
}

func newSite(t *testing.T, lease time.Duration) *site {
	t.Helper()
	log := (&servertest.Logs{}).Logger()
	pool := dbtest.New(t)
	items, views := knowledge.NewService(pool, log), view.NewService(pool, log)
	s := &site{t: t, items: items, views: views}
	tasks := scheduler.NewService(pool, log, scheduler.Options{Lease: lease, MonthlyBudget: math.MaxInt64, Human: func(name string) bool { return name == review || name == s.person.Load() }})
	s.tasks = tasks
	handler := pages.Handler(pages.API{Tasks: tasks, Knowledge: items, Views: views, Plans: plans.NewService(pool, log)}, "scripts/denden", "", log)
	decide := decision.Handler(tasks, log)
	wishes := propose.WishHandler(tasks, build.Commit(), log)
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.broken.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = io.WriteString(w, `<p id="read"></p><main>Denden cannot read its tasks now.</main>`)
			return
		}
		script := strings.HasPrefix(r.URL.Path, "/static/live")
		if script && s.scriptless.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if script && s.slow.Load() {
			time.Sleep(8 * time.Second)
			s.hanging.Store(true)
		} else if s.hanging.Load() {
			select {
			case <-r.Context().Done():
			case <-t.Context().Done():
			}
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == decision.Path {
			decide.ServeHTTP(w, r)
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == propose.WishPath {
			wishes.ServeHTTP(w, r)
			return
		}
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *site) must(err error) {
	s.t.Helper()
	if err != nil {
		s.t.Fatal(err)
	}
}

func (s *site) submit(owner *taskv1.Lease, key string, work tt.Work) {
	s.t.Helper()
	_, err := s.tasks.Submit(s.t.Context(), connect.NewRequest(work.Request(key, owner)))
	s.must(err)
}

func (s *site) stored(id string) taskv1.State {
	s.t.Helper()
	got, err := s.tasks.Get(s.t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: id}))
	s.must(err)
	return got.Msg.Task.State
}

func (s *site) claim(worker string) *taskv1.Lease {
	s.t.Helper()
	claimed, err := s.tasks.Claim(s.t.Context(), connect.NewRequest(&taskv1.ClaimRequest{
		Worker: worker, Offers: []*taskv1.Offer{{Contract: look, ContractVersion: 1, Implementation: "pen", ImplementationVersion: "v2"}},
	}))
	s.must(err)
	return claimed.Msg.Lease
}

// hold keeps a lease alive until the returned function is called.
func (s *site) hold(lease *taskv1.Lease) (release func()) {
	ctx, cancel := context.WithCancel(s.t.Context())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		for ctx.Err() == nil {
			_, _ = s.tasks.Renew(ctx, connect.NewRequest(&taskv1.RenewRequest{Lease: lease}))
			time.Sleep(100 * time.Millisecond)
		}
	}()
	release = func() { cancel(); <-stopped }
	s.t.Cleanup(release)
	return release
}

// sayYes answers the question that tests call ask.
func (s *site) sayYes() {
	s.t.Helper()
	packed, err := anypb.New(tt.Yes)
	s.must(err)
	_, err = s.tasks.Answer(s.t.Context(), connect.NewRequest(&taskv1.AnswerRequest{Id: "ask", By: "dave", ContractVersion: 1, Value: packed}))
	s.must(err)
}

// lamp is JavaScript for the computed style of the lamp of a task.
func lamp(id, property string) string {
	return `getComputedStyle(document.querySelector('[data-task="` + id + `"] .lamp')).` + property
}

// has is JavaScript for whether the page shows a task with this look and words.
func has(id, look, words string) string {
	return `(() => { const n = document.querySelector('[data-task="` + id + `"].` + look + `'); return !!n && n.innerText.includes("` + words + `") })()`
}

func checkLightMode(t *testing.T, tab *browser.Tab) {
	t.Helper()
	if got := browser.Eval[string](tab, "getComputedStyle(document.documentElement).colorScheme"); got != "light" {
		t.Errorf("color scheme is %q, want light", got)
	}
	// Checking the scheme alone misses a dark background set on the body.
	if got := browser.Eval[string](tab, "getComputedStyle(document.body).backgroundColor"); got != "rgb(251, 248, 241)" {
		t.Errorf("background is %q, want light paper", got)
	}
}

func TestAQuestionPulsesUntilItIsAnswered(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	s.submit(nil, "ask", tt.Review("draft"))
	tab := browser.Open(t, s.URL)

	checkLightMode(t, tab)
	tab.Wait(has("ask", "asks", "waits for you"))
	if got := browser.Eval[string](tab, lamp("ask", "animationName")); got != "pulse" {
		t.Errorf("the animation is %q, want it to pulse", got)
	}
	if got := browser.Eval[string](tab, "document.title"); got != "(1) Denden" {
		t.Errorf("the title is %q, want it to count the question", got)
	}
	tab.ReduceMotion()
	tab.Wait(lamp("ask", "animationName") + ` === "none"`)
	tab.Wait(has("ask", "asks", "waits for you"))

	s.sayYes()

	tab.Wait(has("ask", "succeeded", "succeeded"))
	tab.Wait(`!document.querySelector(".asks") && document.title === "Denden"`)
}

func TestAnotherWorkerTakesOverOnAnOpenPage(t *testing.T) {
	t.Parallel()
	s := newSite(t, 3*time.Second)
	s.submit(nil, "job", tt.Look("rail"))
	tab := browser.Open(t, s.URL+"/task?id=job")
	checkLightMode(t, tab)
	tab.Wait(has("job", "dim", "no worker has taken it"))

	release := s.hold(s.claim("ann"))
	tab.Wait(has("job", "lit", "by pen on ann"))
	release()
	// Nothing records here that the lease has ended, and still the light goes out.
	tab.Wait(has("job", "dim", "the lease of ann has ended"))
	if got := s.stored("job"); got != taskv1.State_STATE_RUNNING {
		t.Fatalf("the task is recorded as %v, want it still running", got)
	}
	if got := browser.Eval[string](tab, lamp("job", "boxShadow")); got != "none" {
		t.Errorf("the lamp still glows: %s", got)
	}

	s.must(s.tasks.ExpireLeases(t.Context()))
	eventually.Within(t, limit, "the pause before another try to end", func() error {
		lease := s.claim("bob")
		if lease == nil {
			return errors.New("bob got no task")
		}
		s.hold(lease)
		return nil
	})
	tab.Wait(has("job", "lit", "by pen on bob") + " && " + has("job", "lit", "1 broken attempt") +
		` && document.querySelector('[data-attempt="1"]').innerText.includes("expired")` +
		` && document.querySelector('[data-attempt="2"]').innerText.includes("active")`)
}

const dark = `document.body.classList.contains("old") && document.getElementById("old").innerText.includes("facts are old")`

func TestOldFactsGiveNoLight(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	s.submit(nil, "ask", tt.Review("draft"))
	s.submit(nil, "job", tt.Look("rail"))
	s.claim("ann")
	tab := browser.Open(t, s.URL)
	bright := has("job", "lit", "running") + " && " + has("ask", "asks", "waits for you") + " && !document.body.classList.contains('old')"
	tab.Wait(bright)
	if got := browser.Eval[string](tab, lamp("job", "boxShadow")); got == "none" {
		t.Error("the lamp of a running task does not glow")
	}
	expectDark := func() {
		t.Helper()
		tab.Wait(dark)
		for _, light := range []string{lamp("job", "boxShadow"), lamp("ask", "animationName")} {
			if got := browser.Eval[string](tab, light); got != "none" {
				t.Errorf("%s is %q although the facts are old", light, got)
			}
		}
	}

	s.broken.Store(true)
	expectDark()
	s.broken.Store(false)
	tab.Wait(bright + ` && document.getElementById("old").innerText === ""`)
	s.Close()
	expectDark()
}

func TestAPageThatWasHiddenAsksAgainFirst(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	s.submit(nil, "ask", tt.Review("draft"))
	tab := browser.Open(t, s.URL)
	tab.Wait(has("ask", "asks", "waits for you"))
	browser.Eval[any](tab, `Object.defineProperty(document, "hidden", { get: () => window.away }); window.away = true; document.dispatchEvent(new Event("visibilitychange"))`)
	tab.Wait(dark + ` && document.title === "(1) Denden"`)

	s.sayYes()
	// Meanwhile the clock of the computer was set back.
	browser.Eval[any](tab, `(() => { const now = Date.now; Date.now = () => now() - 3600e3 })()`)
	browser.Eval[any](tab, `window.away = false; document.dispatchEvent(new Event("visibilitychange"))`)

	tab.Wait(has("ask", "succeeded", "succeeded") + ` && !document.body.classList.contains("old")`)
}

func TestAPageThatIsHiddenAndShownAgainKeepsItsTitle(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	s.submit(nil, "ask", tt.Review("draft"))
	tab := browser.Open(t, s.URL)
	tab.Wait(has("ask", "asks", "waits for you"))
	// Every title that the page takes from here on is kept.
	browser.Eval[any](tab, `(() => {
		window.titles = [];
		new MutationObserver(() => window.titles.push(document.title)).observe(document.head, { childList: true, characterData: true, subtree: true });
		Object.defineProperty(document, "hidden", { get: () => window.away });
		window.away = true;
		document.dispatchEvent(new Event("visibilitychange"));
	})()`)
	tab.Wait(dark + ` && document.title === "(1) Denden"`)

	browser.Eval[any](tab, `window.away = false; document.dispatchEvent(new Event("visibilitychange"))`)

	tab.Wait(`!document.body.classList.contains("old") && document.getElementById("old").innerText === ""`)
	if browser.Eval[bool](tab, `window.titles.some((title) => title !== "(1) Denden")`) {
		t.Errorf("the titles were %q, want only the plain one", browser.Eval[string](tab, `window.titles.join(", ")`))
	}
}

func TestAPageGoesDarkWhenTheComputerSlept(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	tab := browser.Open(t, s.URL)
	browser.Eval[any](tab, `new MutationObserver(() => { window.wasDark ||= document.body.classList.contains("old") }).observe(document.body, { attributes: true })`)
	// The timers of a sleeping computer stand still, and its clock does not.
	browser.Eval[any](tab, `(() => { const now = Date.now; Date.now = () => now() + 3600e3 })()`)
	tab.Wait(`window.wasDark && !document.body.classList.contains("old")`)
}

func TestAPageThatArrivedLateIsDark(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	s.slow.Store(true)
	tab := browser.Open(t, s.URL)
	arrived := time.Now()
	tab.Wait(dark + ` && document.title === "Denden"`)
	// Without looking at its age, it goes dark when its first refresh fails.
	if waited := time.Since(arrived); waited > 5*time.Second {
		t.Errorf("the page was lit for another %v", waited)
	}
}

func TestAPageWithoutItsScriptIsDark(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	s.scriptless.Store(true)
	s.submit(nil, "job", tt.Look("rail"))
	s.claim("ann")
	tab := browser.Open(t, s.URL)
	tab.Wait(has("job", "lit", "running") + ` && document.getElementById("old").innerText.includes("Not live")`)
	if got := browser.Eval[string](tab, lamp("job", "boxShadow")); got != "none" {
		t.Errorf("the lamp glows although nothing would put it out: %s", got)
	}
}

func TestAnAnswerFromBeforeThePageWasHiddenGivesNoLight(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	s.submit(nil, "ask", tt.Review("draft"))
	tab := browser.Open(t, s.URL)
	// The next answer that arrives is held until the test releases it.
	browser.Eval[any](tab, `(() => {
		const real = window.fetch;
		window.fetch = async (...request) => {
			const answer = await real(...request);
			if (!window.release) await new Promise((go) => { window.release = go });
			return answer;
		};
		Object.defineProperty(document, "hidden", { get: () => window.away });
	})()`)
	tab.Wait("!!window.release")
	s.sayYes()
	browser.Eval[any](tab, `(() => {
		for (window.away of [true, false]) document.dispatchEvent(new Event("visibilitychange"));
		new MutationObserver(() => {
			window.wrong ||= !document.body.classList.contains("old") && !!document.querySelector(".asks");
		}).observe(document.body, { attributes: true });
		window.release();
	})()`)
	tab.Wait(has("ask", "succeeded", "succeeded") + ` && !document.body.classList.contains("old")`)
	if browser.Eval[bool](tab, "!!window.wrong") {
		t.Error("the old answer was shown as new")
	}
}

func TestRefreshingKeepsTheKeyboardWhereItWas(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	s.submit(nil, "ask", tt.Review("draft"))
	tab := browser.Open(t, s.URL)
	browser.Eval[any](tab, `document.querySelector("#unfinished a").focus()`)
	s.submit(nil, "job", tt.Look("rail"))
	tab.Wait(has("job", "dim", "ready"))
	if got := browser.Eval[bool](tab, `document.activeElement === document.querySelector("#unfinished a")`); !got {
		t.Error("the keyboard lost its place")
	}

	s.sayYes()
	tab.Wait(has("ask", "succeeded", "succeeded"))
	if got := browser.Eval[string](tab, `document.activeElement.innerText`); got != "ask" {
		t.Errorf("the keyboard is on %q, want the question where it is now", got)
	}
}

func TestTextFromStrangersIsOnlyText(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	attack := "<script>document.title='owned'</script><img src=x onerror=\"document.title='owned'\">\u202egnirts"
	early := browser.Open(t, s.URL+"/task?id=ask")
	early.Wait(`document.title === "Not found"`)
	s.submit(nil, "ask", tt.Review(attack))
	early.Wait(`!!document.getElementById("answer")`)

	for name, tab := range map[string]*browser.Tab{"refreshed": early, "opened": browser.Open(t, s.URL+"/task?id=ask")} {
		shown := tab.Text("#answer")
		if !strings.Contains(shown, "<script>document.title='owned'</script>") || !strings.Contains(shown, "[U+202E]gnirts") {
			t.Errorf("%s: the question is shown as %q, want its text as it is, with the control character visible", name, shown)
		}
		if got := browser.Eval[int](tab, `document.querySelectorAll("main script, main img").length`); got != 0 {
			t.Errorf("%s: the text became %d elements", name, got)
		}
		if title := browser.Eval[string](tab, "document.title"); title != "ask: waits for you" {
			t.Errorf("%s: the title is %q", name, title)
		}
	}
}
