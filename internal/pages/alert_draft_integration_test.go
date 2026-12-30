//go:build integration

package pages_test

import (
	"testing"

	"github.com/davecarr1024/denden/internal/testkit/browser"
)

func TestFollowingAnAlertKeepsThePreviousDecisionDraft(t *testing.T) {
	t.Parallel()
	d := enrolled(t, "ask", "other")
	ref := d.reference("other")
	tab := browser.Open(t, d.URL+"/decision?id=ask")
	// Register in this browser too; browser.Open need not share a profile.
	tab.Wait(`navigator.serviceWorker.register("/static/alerts/worker.js").then(r => !!r.active)`)
	browser.Eval[any](tab, writeDraft)
	browser.Eval[any](tab, `window.tell = async (ref, visible) => {
		const r = await navigator.serviceWorker.getRegistration("/static/alerts/");
		const {port1, port2} = new MessageChannel();
		// As the worker does, a hidden page is told to go even if it cannot.
		port1.onmessage = ({data}) => { window.reply = data; if (data || !visible) port1.postMessage(true); };
		navigator.serviceWorker.dispatchEvent(new MessageEvent("message", {source: r.active, data: ref, ports: [port2]}));
		return true;
	}`)
	tab.Wait(`window.tell("https://elsewhere.example/", false)`)
	tab.Wait(`location.search === "?id=ask" && !document.querySelector("#alert-link")`)
	// Without a kept copy neither a visible nor a waking page loses the text.
	browser.Eval[any](tab, `sessionStorage.clear()`)
	tab.Wait(`window.tell("` + ref + `", true)`)
	tab.Wait(`window.reply === false`)
	tab.Wait(`window.tell("` + ref + `", false)`)
	tab.Wait(`document.querySelector('#alert-link a')?.getAttribute('href') === '/push/decision?ref=` + ref + `' && ` + drafted)
	browser.Eval[any](tab, writeDraft)
	load(tab, `window.tell("`+ref+`", true)`)
	tab.Wait(`location.search === "?id=other"`)
	load(tab, `history.back()`)
	tab.Wait(`location.search === "?id=ask" && ` + drafted)
}
