//go:build integration

package pages_test

import (
	"net/http"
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

func TestDecisionDraftSurvivesARefresh(t *testing.T) {
	t.Parallel()
	s := asked(t, "ask")
	url, _ := browser.Interrupted(t, s.Config.Handler, "/decision", 2)
	tab := browser.Open(t, url+"/decision?id=ask")
	tab.Wait(`!document.body.classList.contains("old")`)
	browser.Eval[any](tab, writeDraft)
	tab.Wait(`document.body.classList.contains("old")`)
	expectDraft(t, tab)

	// A second tab answers. Its successful GET also changes the main content.
	if got := s.post("same-origin", "id=ask&choice=no"); got != http.StatusSeeOther {
		t.Fatalf("answer in another tab returned %d", got)
	}
	tab.Wait(`document.querySelector('#check-answer[target="_blank"]')?.checkVisibility()`)
	expectDraft(t, tab)
}

func TestDecisionDraftSurvivesRateLimits(t *testing.T) {
	for _, failedPath := range []string{"/decide", "/for-you"} {
		t.Run(failedPath, func(t *testing.T) {
			t.Parallel()
			s := asked(t, "ask")
			url, posts := browser.Interrupted(t, s.Config.Handler, failedPath, 1)
			tab := browser.Open(t, url+"/decision?id=ask")
			browser.Eval[any](tab, writeDraft)
			browser.Eval[any](tab, `(() => {
				const yes = document.querySelector('[value="yes"]');
				yes.click();
				yes.click();
			})()`)
			tab.Wait(`document.querySelector('#send-status[role="status"]')?.innerText.includes("429") &&
				document.getElementById("check-answer").checkVisibility() &&
                document.querySelector('#check-answer[target="_blank"]')?.href === location.href`)
			// Allow another refresh to see the accepted answer if it was only
			// the follow-up GET that failed. No refresh may send another POST.
			tab.NextRead()
			expectDraft(t, tab)
			if got := posts(); got != 1 {
				t.Fatalf("a double click and refresh made %d submissions", got)
			}
			if got := s.response("ask"); (got.Choice == "yes") != (failedPath == "/for-you") {
				t.Fatalf("unexpected answer after refusal: %v", got)
			}

			if failedPath == "/for-you" {
				return // Already answered. Do not submit again.
			}
			tab.Follow(`[value="yes"]`)
			tab.Wait(`location.pathname === "/for-you" && !!document.getElementById("open")`)
			if browser.Eval[string](tab, "performance.getEntriesByType('navigation')[0].name") != url+"/decision?id=ask" {
				t.Fatal("navigated a second time after the redirect")
			}
			if got := s.response("ask"); posts() != 2 || got.Choice != "yes" || got.Text != "Only by day & on weekends." {
				t.Errorf("after retry got %v with %d posts", got, posts())
			}
		})
	}
}
