//go:build integration

package stop_test

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/stop"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

func TestTheOwnerStartsWithAPasskeyInABrowser(t *testing.T) {
	t.Parallel()
	d, logs, mux := &den{}, &servertest.Logs{}, http.NewServeMux()
	mux.Handle("/", pages.Handler(pages.API{}, "denden", "", logs.Logger()))
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	origin := strings.Replace(server.URL, "127.0.0.1", "localhost", 1) // A passkey is for a name.
	tab := browser.Open(t, origin+"/passkey")
	tab.Resize(390, 844)
	tab.AddPasskeys()
	browser.Eval[any](tab, `document.getElementById("make-passkey").click()`)
	tab.Wait(`document.getElementById("passkey-status").textContent === "Your passkey is ready."`)
	key, err := base64.StdEncoding.DecodeString(tab.Text("#passkey-key"))
	if err != nil {
		t.Fatal(err)
	}
	mux.Handle(stop.Path, authority.Entrance(authority.Anyone)(stop.Handler(d, stop.Owner{Origin: origin, Keys: [][]byte{key}}, "denden start", nil, logs.Logger())))

	// The tabs are in the menu of the bar.
	browser.Eval[any](tab, `document.querySelector('[popovertarget="menu"]').click()`)
	// The open menu gets its entry of the history a moment later. Following before
	// that can take the entry for the arrival of the next page.
	tab.Wait(`history.state?.panel`)
	tab.Follow(`a[href="/stop"]`)
	tab.Follow(`[value="stop"]`) // No passkey is asked for.
	if tabs := browser.Eval[string](tab, `document.querySelector("nav [aria-current]").textContent`); tabs != "Stop" {
		t.Errorf("the page marks the tab %q", tabs)
	}
	// The page has the bar, and no row of tabs.
	tab.Wait(`document.querySelector("header").offsetHeight <= 48 && !document.querySelector("nav").checkVisibility() &&
		document.querySelector(".here").innerText === "Stop"`)
	tab.Wait(`document.querySelector("time").textContent === new Date("2026-12-30T14:00:00Z").toLocaleString()`)
	if gap := browser.Eval[float64](tab, `(document.querySelector("details").open = true,
		document.querySelector('[value="start"]').getBoundingClientRect().top - document.getElementById("statement").getBoundingClientRect().bottom)`); gap < 8 {
		t.Errorf("the button is %v pixels below what it signs", gap)
	}
	if wide := browser.Eval[bool](tab, `document.documentElement.scrollWidth > innerWidth`); wide {
		t.Error("the page is wider than the phone")
	}
	browser.Eval[any](tab, `navigator.credentials.get = () => Promise.reject(new DOMException("no", "NotAllowedError"))`)
	browser.Eval[any](tab, `document.querySelector('[value="start"]').click()`)
	tab.Wait(`document.getElementById("send-status").textContent.startsWith("Nothing was sent")`)
	browser.Eval[any](tab, `delete navigator.credentials.get`)

	tab.Follow(`[value="start"]`)
	if got := tab.Text("h1"); got != "Denden is working" || d.now.Stopped {
		t.Errorf("after the start the page says %q", got)
	}
}
