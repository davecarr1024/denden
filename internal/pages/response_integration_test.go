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

const writeDraft = `(() => {
	const box = document.querySelector('textarea');
	box.focus();
	box.value = "Only by day & on weekends.";
	box.setSelectionRange(5, 11);
	box.dispatchEvent(new Event("input", { bubbles: true }));
})()`

func expectDraft(t *testing.T, tab *browser.Tab) {
	t.Helper()
	if !browser.Eval[bool](tab, `(() => {
		const box = document.querySelector('textarea');
		return box?.value === "Only by day & on weekends." && box.selectionStart === 5 && box.selectionEnd === 11;
	})()`) {
		t.Error("the draft or its selection was lost")
	}
}

// The error page has the same landmarks as a real page. It must never replace
// a form, even if the request started before the person typed anything.
func rateLimited(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html")
	w.WriteHeader(http.StatusTooManyRequests)
	_, _ = io.WriteString(w, `<p id="read"></p><main>Too many requests</main>`)
}

func TestDecisionDraftSurvivesARefresh(t *testing.T) {
	t.Parallel()
	s := asked(t, "ask")
	var reads atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/decision" && reads.Add(1) == 2 {
			rateLimited(w)
			return
		}
		s.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(proxy.Close)
	tab := browser.Open(t, proxy.URL+"/decision?id=ask")
	tab.Wait(`!document.body.classList.contains("old")`)
	browser.Eval[any](tab, writeDraft)
	tab.Wait(`document.body.classList.contains("old")`)
	expectDraft(t, tab)

	// A second tab answers. Its successful GET also changes the main content.
	if got := s.post("same-origin", "id=ask&choice=no"); got != http.StatusSeeOther {
		t.Fatalf("answer in another tab returned %d", got)
	}
	tab.Wait(`document.querySelector('#check-answer[target="_blank"]')?.checkVisibility() &&
		performance.getEntriesByType("resource").filter(r => r.initiatorType === "fetch" && r.name === location.href).length >= 2`)
	expectDraft(t, tab)
}

func TestDecisionDraftSurvivesRateLimits(t *testing.T) {
	for _, failedPath := range []string{"/decide", "/for-you"} {
		t.Run(failedPath, func(t *testing.T) {
			t.Parallel()
			s := asked(t, "ask")
			var posts atomic.Int32
			var refused atomic.Bool
			proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost && r.URL.Path == "/decide" {
					posts.Add(1)
				}
				if r.URL.Path == failedPath && !refused.Swap(true) {
					rateLimited(w)
					return
				}
				s.Config.Handler.ServeHTTP(w, r)
			}))
			t.Cleanup(proxy.Close)
			tab := browser.Open(t, proxy.URL+"/decision?id=ask")
			browser.Eval[any](tab, writeDraft)
			browser.Eval[any](tab, `(() => {
				const yes = document.querySelector('[value="yes"]');
				yes.click();
				yes.click();
			})()`)
			tab.Wait(`document.querySelector('#send-status[role="status"]')?.innerText.includes("429") &&
				document.querySelector('#check-answer[target="_blank"]')?.href === location.href`)
			// Allow another refresh to see the accepted answer if it was only
			// the follow-up GET that failed. No refresh may send another POST.
			browser.Eval[any](tab, "window.failedAt = performance.now()")
			tab.Wait(`performance.getEntriesByType("resource").some(r =>
				r.initiatorType === "fetch" && r.name === location.href && r.startTime > window.failedAt)`)
			expectDraft(t, tab)
			if got := posts.Load(); got != 1 {
				t.Fatalf("a double click and refresh made %d submissions", got)
			}
			if got := s.response("ask"); (got.Choice == "yes") != (failedPath == "/for-you") {
				t.Fatalf("unexpected answer after refusal: %v", got)
			}

			tab.Follow(`[value="yes"]`)
			tab.Wait(`location.pathname === "/for-you"`)
			if got := s.response("ask"); posts.Load() != 2 || got.Choice != "yes" || got.Text != "Only by day & on weekends." {
				t.Errorf("after retry got %v with %d posts", got, posts.Load())
			}
		})
	}
}
