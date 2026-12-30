//go:build integration

package pages_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/davecarr1024/denden/internal/testkit/browser"
)

const (
	// drafted is JavaScript for whether the text of writeDraft is in the field.
	drafted = `document.querySelector("textarea")?.value === "Only by day & on weekends."`
	// forgotten is JavaScript for whether the tab keeps nothing.
	forgotten = `sessionStorage.length === 0`
)

// load makes the page load another, or itself again, as the script says.
func load(tab *browser.Tab, script string) {
	browser.Eval[any](tab, `(() => {
		const go = document.createElement("button");
		go.id = "go";
		go.textContent = "go";
		go.addEventListener("click", () => { `+script+` });
		document.body.prepend(go);
	})()`)
	tab.Follow("#go")
}

// expectKept checks that the tab keeps the text of writeDraft for a decision.
func expectKept(t *testing.T, tab *browser.Tab, id string) {
	t.Helper()
	if !browser.Eval[bool](tab, `sessionStorage.getItem("draft:`+id+`") === "Only by day & on weekends."`) {
		t.Errorf("the tab does not keep the draft of %s", id)
	}
}

func TestADecisionDraftOutlivesAReload(t *testing.T) {
	t.Parallel()
	s := asked(t, "first", "second")
	tab := browser.Open(t, s.URL+"/decision?id=first")
	browser.Eval[any](tab, writeDraft)

	load(tab, `location.reload()`)
	tab.Wait(drafted)
	load(tab, `location.assign("/decision?id=second")`)
	if got := browser.Eval[string](tab, `document.querySelector("textarea").value`); got != "" {
		t.Errorf("another decision shows %q", got)
	}
	load(tab, `location.assign("/decision?id=first")`)
	tab.Wait(drafted)

	tab.Follow(`[value="yes"]`)
	tab.Wait(`location.pathname === "/for-you" && ` + forgotten)
	if got := s.response("first"); got.Choice != "yes" || got.Text != "Only by day & on weekends." {
		t.Errorf("the response is %v", got)
	}
}

func TestADecisionDraftIsForgottenOnceTheDecisionNoLongerWaits(t *testing.T) {
	t.Parallel()
	s := asked(t, "open", "away")
	tab := browser.Open(t, s.URL+"/decision?id=open")
	browser.Eval[any](tab, writeDraft)
	expectKept(t, tab, "open")

	// Answered elsewhere while its page is open, which keeps showing the text.
	if got := s.post("same-origin", "id=open&choice=no"); got != http.StatusSeeOther {
		t.Fatalf("answer in another tab returned %d", got)
	}
	tab.Wait(forgotten)
	expectDraft(t, tab)
	// Typing in the form that stayed in view keeps nothing again.
	browser.Eval[any](tab, writeDraft)
	if !browser.Eval[bool](tab, forgotten) {
		t.Error("the draft of a decided question is kept again")
	}

	// Answered elsewhere while the tab shows something else.
	load(tab, `location.assign("/decision?id=away")`)
	browser.Eval[any](tab, writeDraft)
	load(tab, `location.assign("/for-you")`)
	expectKept(t, tab, "away")
	if got := s.post("same-origin", "id=away&choice=no"); got != http.StatusSeeOther {
		t.Fatalf("answer in another tab returned %d", got)
	}
	load(tab, `location.assign("/decision?id=away")`)
	tab.Wait(forgotten + ` && !document.querySelector("textarea")`)
}

func TestAnEditThatCannotBeKeptLeavesNoOlderDraft(t *testing.T) {
	t.Parallel()
	s := asked(t, "ask")
	tab := browser.Open(t, s.URL+"/decision?id=ask")
	browser.Eval[any](tab, writeDraft)
	expectKept(t, tab, "ask")

	browser.Eval[any](tab, `(() => {
		Storage.prototype.setItem = () => { throw new DOMException("full", "QuotaExceededError") };
		const box = document.querySelector("textarea");
		box.value += " Or later.";
		box.dispatchEvent(new Event("input", { bubbles: true }));
	})()`)
	if !browser.Eval[bool](tab, forgotten) {
		t.Error("an older draft is still kept")
	}
}

func TestADroppedConnectionKeepsTheDraft(t *testing.T) {
	t.Parallel()
	s := asked(t, "ask")
	var posts atomic.Int32
	proxy := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			posts.Add(1)
			_, _ = io.Copy(io.Discard, r.Body)
			panic(http.ErrAbortHandler) // Closes the connection without an answer.
		}
		s.Config.Handler.ServeHTTP(w, r)
	}))
	// A browser may send again by itself what failed on a connection that it reused.
	proxy.Config.SetKeepAlivesEnabled(false)
	proxy.Start()
	t.Cleanup(proxy.Close)
	tab := browser.Open(t, proxy.URL+"/decision?id=ask")
	browser.Eval[any](tab, writeDraft)

	browser.Eval[any](tab, `document.querySelector('[value="yes"]').click()`)
	tab.Wait(`document.getElementById("send-status").innerText.includes("Could not confirm your answer") &&
		document.getElementById("check-answer").checkVisibility()`)
	expectDraft(t, tab)

	load(tab, `location.reload()`)
	tab.Wait(drafted)
	tab.NextRead()
	if got := posts.Load(); got != 1 {
		t.Errorf("one click and a reload made %d submissions", got)
	}
	if got := s.response("ask"); got.Choice != "" || got.Text != "" {
		t.Errorf("the decision was answered: %v", got)
	}
}

func TestADecisionCanBeAnsweredWithoutStorage(t *testing.T) {
	t.Parallel()
	s := asked(t, "ask")
	tab := browser.Open(t, s.URL+"/decision?id=ask")
	browser.Eval[any](tab, `(() => {
		Object.defineProperty(window, "sessionStorage", { get: () => { throw new DOMException("refused", "SecurityError") } });
	})()`)
	browser.Eval[any](tab, writeDraft)

	tab.Follow(`[value="yes"]`)
	tab.Wait(`location.pathname === "/for-you" && !!document.getElementById("open")`)
	if got := s.response("ask"); got.Choice != "yes" || got.Text != "Only by day & on weekends." {
		t.Errorf("the response is %v", got)
	}
}
