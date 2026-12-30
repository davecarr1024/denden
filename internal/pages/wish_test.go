//go:build integration

package pages_test

import (
	"net/http"
	"testing"
	"time"
	_ "unsafe" // To stand in for the linker.

	"github.com/davecarr1024/denden/internal/testkit/browser"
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

func TestNoWishIsAskedForWithoutACommit(t *testing.T) {
	t.Parallel()
	s := newSite(t, time.Hour)
	s.lacks("/for-you", `action="/wish"`)
}

func TestAPersonWishesOnAPhoneWithoutScripts(t *testing.T) {
	builtFrom(t)
	s := newSite(t, time.Hour)
	s.scriptless.Store(true)
	s.expect("/for-you", http.StatusOK, `action="/wish"`, "What you write can become public on GitHub.")
	tab := browser.Open(t, s.URL+"/for-you")
	tab.Resize(390, 844)
	if wide := browser.Eval[bool](tab, `document.documentElement.scrollWidth > innerWidth`); wide {
		t.Error("the page is wider than the phone")
	}
	browser.Eval[bool](tab, `(document.querySelector("#wish textarea").value = "A quieter ring.", true)`)
	tab.Follow("#wish button")
	tab.Wait(`location.pathname === "/for-you" && !!document.querySelector('#pending a[href^="/task?id=wish-"]')`)
}

func TestAWishStaysAsItIsTypedAndFollowsADecision(t *testing.T) {
	builtFrom(t)
	s := asked(t, "first")

	tab := browser.Open(t, s.URL+"/for-you")
	browser.Eval[bool](tab, `(window.typed = performance.now(), document.querySelector("#wish textarea").value = "Half a wish", true)`)
	// The page asks for itself again, with a new key, and must not lose what was typed.
	tab.Wait(`performance.getEntriesByType("resource").filter((r) => r.initiatorType === "fetch" && r.startTime > typed).length > 1`)
	if got := browser.Eval[string](tab, `document.querySelector("#wish textarea").value`); got != "Half a wish" {
		t.Errorf("the wish is %q after a refresh", got)
	}
	// A page that arrived without the form, as one that could not be read does, gets it.
	browser.Eval[bool](tab, `(document.getElementById("wish").remove(), true)`)
	tab.Wait(`!!document.querySelector('main + #wish form')`)

	// An answer that a script sends shows For you, with its form.
	decision := browser.Open(t, s.URL+"/decision?id=first")
	decision.Follow(`[value="yes"]`)
	decision.Wait(`location.pathname === "/for-you" && !!document.querySelector('main + #wish form')`)
}
