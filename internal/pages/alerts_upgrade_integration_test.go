//go:build integration

package pages_test

import (
	"testing"

	"github.com/davecarr1024/denden/internal/testkit/browser"
)

func TestOlderAlertsMarkupStillAllowsEnrolmentAndRemoval(t *testing.T) {
	t.Parallel()
	d := newAlertDen(t)
	tab := d.phone()
	browser.Eval[any](tab, `document.querySelector("[data-test]").remove()`)
	tab.Wait(loadAgain)
	tapAlerts(tab, "data-enable", "Alerts are on")
	tapAlerts(tab, "data-disable", "Alerts are off for this device.")
	if n := d.subscriptions(); n != 0 {
		t.Errorf("turning alerts off left %d subscriptions", n)
	}
}

func TestTestAlertWaitsForWorkerReplacement(t *testing.T) {
	t.Parallel()
	d := newAlertDen(t)
	tab := d.phone()
	tapAlerts(tab, "data-enable", "Alerts are on")

	// The old worker stays active while its replacement is unavailable.
	browser.Eval[any](tab, `ServiceWorkerRegistration.prototype.update = async () => { throw new Error("offline"); }`)
	tapAlerts(tab, "data-test", "could not be confirmed")
	if got := d.sink.sent(); len(got) != 0 {
		t.Fatalf("failed update sent %v", got)
	}

	// On retry the update succeeds, but the new worker is not active yet.
	browser.Eval[any](tab, `(() => {
		ServiceWorkerRegistration.prototype.update = async function () {
			const worker = new EventTarget();
			worker.state = "installing";
			Object.defineProperty(this, "installing", { value: worker, configurable: true });
			window.activate = () => { worker.state = "activated"; worker.dispatchEvent(new Event("statechange")); };
		};
		const fetch = window.fetch;
		window.testRequests = 0;
		window.fetch = (...args) => { if (args[0] === "/push/test") window.testRequests++; return fetch(...args); };
		document.querySelector("[data-test]").click();
	})()`)
	tab.Wait(`!!window.activate`)
	if requests := browser.Eval[int](tab, `window.testRequests`); requests != 0 {
		t.Fatalf("made %d test requests before activation", requests)
	}
	browser.Eval[any](tab, `window.activate()`)
	tab.Wait(`document.querySelector("#alerts [data-state]").textContent.includes("Check your phone")`)
	if got := d.sink.sent(); len(got) != 1 {
		t.Errorf("after activation sent %v, want one test alert", got)
	}
}
