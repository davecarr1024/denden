//go:build integration

package pages_test

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/knowledge"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/plans"
	"github.com/davecarr1024/denden/internal/push"
	"github.com/davecarr1024/denden/internal/scheduler"
	"github.com/davecarr1024/denden/internal/testkit/browser"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
	"github.com/davecarr1024/denden/internal/view"
)

// alertDen is a site that alerts too. What it pushes goes no further than here.
type alertDen struct {
	*site
	alerts  *push.Service
	pool    *pgxpool.Pool
	refused atomic.Bool // Whether registering a subscription fails.
	sink    *pushSink
}

// pushSink stands in for the push service, and notes where messages went.
type pushSink struct {
	mu      sync.Mutex
	to      []string
	failing atomic.Bool
}

func (s *pushSink) RoundTrip(r *http.Request) (*http.Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.to = append(s.to, r.URL.String())
	status := http.StatusCreated
	if s.failing.Load() {
		status = http.StatusInternalServerError
	}
	return &http.Response{StatusCode: status, Body: http.NoBody}, nil
}

func (s *pushSink) sent() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.to)
}

func newAlertDen(t *testing.T, keys ...string) *alertDen {
	t.Helper()
	log := (&servertest.Logs{}).Logger()
	pool := dbtest.New(t)
	items, views := knowledge.NewService(pool, log), view.NewService(pool, log)
	s := &site{t: t, items: items, views: views}
	s.person.Store(decision.Decide.Name)
	s.tasks = scheduler.NewService(pool, log, scheduler.Options{Lease: time.Hour, MonthlyBudget: math.MaxInt64, Human: func(name string) bool { return name == s.person.Load() }})
	d := &alertDen{site: s, pool: pool, alerts: push.New(pool, s.tasks, "a secret", log)}
	d.sink = &pushSink{}
	d.alerts.Transport = d.sink
	shown := pages.Handler(pages.API{Tasks: s.tasks, Knowledge: items, Views: views, Plans: plans.NewService(pool, log)}, "scripts/denden", "", log)
	alerts, decide := d.alerts.Handler(), decision.Handler(s.tasks, log)
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == push.Path+"subscribe" && d.refused.Load():
			w.WriteHeader(http.StatusServiceUnavailable)
		case strings.HasPrefix(r.URL.Path, push.Path):
			alerts.ServeHTTP(w, r)
		case r.Method == http.MethodPost && r.URL.Path == decision.Path:
			decide.ServeHTTP(w, r)
		default:
			shown.ServeHTTP(w, r)
		}
	}))
	t.Cleanup(s.Close)
	for _, key := range keys {
		s.submit(nil, key, tt.Any(decision.Decide.Name, &decisionv1.DecideRequest{Brief: ringing()}))
	}
	return d
}

func (d *alertDen) subscriptions() (n int) {
	d.t.Helper()
	d.must(d.pool.QueryRow(d.t.Context(), "SELECT count(*) FROM push_subscriptions").Scan(&n))
	return n
}

// reference returns what an alert about a decision holds.
func (d *alertDen) reference(task string) (reference string) {
	d.t.Helper()
	d.must(d.alerts.Round(d.t.Context()))
	d.must(d.pool.QueryRow(d.t.Context(), "SELECT reference FROM push_decisions WHERE task = $1", task).Scan(&reference))
	return reference
}

// phoneStandIn replaces the permission prompt and the push service of the browser.
const phoneStandIn = `(() => {
	window.asked = 0; window.subscribed = 0; window.reply = "granted"; window.subscription = null;
	let permission = "default";
	Object.defineProperty(Notification, "permission", { get: () => permission, configurable: true });
	Notification.requestPermission = async () => { window.asked++; return permission = window.reply; };
	const endpoint = "https://fcm.googleapis.com/fcm/send/this-phone";
	const manager = {
		getSubscription: async () => window.subscription,
		subscribe: async (options) => {
			window.subscribed++;
			const key = Uint8Array.from(atob(options.applicationServerKey.replaceAll("-", "+").replaceAll("_", "/")), (c) => c.charCodeAt(0));
			return window.subscription = {
				endpoint, options: { applicationServerKey: key.buffer },
				toJSON: () => ({ endpoint, expirationTime: null, keys: KEYS }),
				unsubscribe: async () => { window.subscription = null; return true; },
			};
		},
	};
	Object.defineProperty(ServiceWorkerRegistration.prototype, "pushManager", { get: () => manager, configurable: true });
})()`

// phone opens For you in a browser whose permission and push are stand-ins.
func (d *alertDen) phone() *browser.Tab {
	d.t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	d.must(err)
	keys := `{ p256dh: "` + base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()) +
		`", auth: "` + base64.RawURLEncoding.EncodeToString(make([]byte, 16)) + `" }`
	tab := browser.Open(d.t, d.URL+"/for-you")
	tab.Wait(`!!document.querySelector("[data-enable]:not([hidden])")`)
	browser.Eval[any](tab, strings.Replace(phoneStandIn, "KEYS", keys, 1))
	return tab
}

// tapAlerts taps a button of the alerts, and waits for what they say then.
func tapAlerts(tab *browser.Tab, button, words string) {
	tab.Wait(`!!document.querySelector("[` + button + `]:not([hidden]):not([disabled])")`)
	browser.Eval[any](tab, `document.querySelector("[`+button+`]").click()`)
	tab.Wait(`document.querySelector("#alerts [data-state]").textContent.includes("` + words + `") && !document.querySelector("[` + button + `]").disabled`)
}

const unregistered = `navigator.serviceWorker.getRegistration("/static/alerts/").then((found) => !found)`

func TestAlertsAreTurnedOnAndOffByATap(t *testing.T) {
	t.Parallel()
	d := newAlertDen(t, "ask")

	// Reading the page neither registers nor subscribes.
	tab := d.phone()
	tab.Wait(unregistered)
	if asked := browser.Eval[int](tab, "window.asked"); asked != 0 || d.subscriptions() != 0 {
		t.Fatalf("reading asked %d times and left %d subscriptions", asked, d.subscriptions())
	}

	tapAlerts(tab, "data-enable", "Alerts are on")
	if n := d.subscriptions(); n != 1 {
		t.Fatalf("there are %d subscriptions", n)
	}
	tab.Wait(`navigator.serviceWorker.getRegistration("/static/alerts/").then((found) => found.scope === location.origin + "/static/alerts/" && !navigator.serviceWorker.controller)`)

	tapAlerts(tab, "data-disable", "Alerts are off for this device.")
	if gone := browser.Eval[bool](tab, "window.subscription === null"); !gone || d.subscriptions() != 0 {
		t.Errorf("after turning off, the browser is rid of it: %v, and the server keeps %d", gone, d.subscriptions())
	}
}

// enrolOther enrols a second device, without a browser.
func (d *alertDen) enrolOther() {
	d.t.Helper()
	post := func(path, body string) (int, []byte) {
		d.t.Helper()
		request, err := http.NewRequestWithContext(d.t.Context(), http.MethodPost, d.URL+path, strings.NewReader(body))
		d.must(err)
		request.Header.Set("Origin", d.URL)
		response, err := http.DefaultClient.Do(request)
		d.must(err)
		answer, err := io.ReadAll(response.Body)
		d.must(err)
		d.must(response.Body.Close())
		return response.StatusCode, answer
	}
	var said struct{ PublicKey string }
	_, answer := post("/push/key", "")
	d.must(json.Unmarshal(answer, &said))
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	d.must(err)
	status, _ := post("/push/subscribe", `{"endpoint":"https://fcm.googleapis.com/fcm/send/another-phone","keys":{"p256dh":"`+
		base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes())+`","auth":"`+
		base64.RawURLEncoding.EncodeToString(make([]byte, 16))+`"},"publicKey":"`+said.PublicKey+`"}`)
	if status != http.StatusNoContent {
		d.t.Fatalf("enrolling gave %d", status)
	}
}

// loadAgain runs the script of the alerts afresh, as loading does, in the page
// that has the stand-ins, and notes what it and later taps request. The page also
// asks for itself again every few seconds, which is not noted.
const loadAgain = `new Promise((done) => {
	window.requests = [];
	const real = window.fetch;
	window.fetch = (path, options) => {
		if (String(path).startsWith("/push/")) window.requests.push(path);
		return real(path, options);
	};
	const box = document.getElementById("alerts").cloneNode(true);
	box.querySelector("[data-state]").textContent = "";
	box.querySelectorAll("button").forEach((button) => { button.hidden = true; });
	document.getElementById("alerts").replaceWith(box);
	const script = document.createElement("script");
	script.src = "/static/alerts.js";
	script.onload = () => done(true);
	document.body.append(script);
})`

const testHidden = `document.querySelector("[data-test]").hidden`

func TestATapSendsOneTestAlertToItsOwnDevice(t *testing.T) {
	t.Parallel()
	d := newAlertDen(t) // No decision waits.
	tab := d.phone()
	tab.Wait(testHidden)
	tapAlerts(tab, "data-enable", "Alerts are on")
	d.enrolOther()

	tab.Wait(loadAgain)
	tab.Wait(`document.querySelector("#alerts [data-state]").textContent === "Alerts are on for this device."`)
	tab.Wait(`!` + testHidden)
	tab.Wait(`window.requests.length === 0 && window.asked === 1 && window.subscribed === 1`)
	if sent := d.sink.sent(); len(sent) != 0 {
		t.Fatalf("loading sent %v", sent)
	}

	// A second tap while the first is pending does nothing.
	if pending := browser.Eval[bool](tab, `(() => {
		const button = document.querySelector("[data-test]");
		button.click();
		const pending = button.disabled;
		button.click();
		return pending;
	})()`); !pending {
		t.Error("the button can be tapped again while the request is pending")
	}
	tab.Wait(`document.querySelector("#alerts [data-state]").textContent.includes("Check your phone") && !document.querySelector("[data-test]").disabled`)
	tab.Wait(`window.requests.join() === "/push/test"`)
	if sent := d.sink.sent(); !slices.Equal(sent, []string{"https://fcm.googleapis.com/fcm/send/this-phone"}) {
		t.Fatalf("one tap sent %v", sent)
	}

	d.sink.failing.Store(true)
	tapAlerts(tab, "data-test", "could not be confirmed")
	tab.Wait(`!` + testHidden)

	_, err := d.pool.Exec(t.Context(), "DELETE FROM push_subscriptions")
	d.must(err)
	tapAlerts(tab, "data-test", "Turn off alerts, then Enable alerts")
	tab.Wait(testHidden)
	if n := len(d.sink.sent()); n != 2 {
		t.Errorf("%d messages were sent, want none without an enrolment", n)
	}
	tapAlerts(tab, "data-disable", "Alerts are off for this device.")
	tab.Wait(testHidden)
	tapAlerts(tab, "data-enable", "Alerts are on")
	tab.Wait(`!` + testHidden)
}

func TestAnAlertOfTroubleLeadsByItsReference(t *testing.T) {
	t.Parallel()
	trouble := strings.Repeat("B", 26)
	tab := newAlertDen(t).worker()
	tag := "den-trouble-" + trouble

	tab.Wait(`window.send('{"decision":"` + trouble + `","trouble":"` + trouble + `"}')`)
	tab.Wait(`window.shown.get("` + tag + `").title === "Something is wrong in Den"`)
	tab.Wait(`window.tap("` + tag + `")`)
	tab.Wait(`window.opened[0] === "/push/decision?ref=` + trouble + `"`)
}

func TestATestAlertLooksLikeNoDecisionAndLeadsNowhere(t *testing.T) {
	t.Parallel()
	d := enrolled(t, "ask")
	reference := d.reference("ask")
	tab := d.worker(reference)
	decision := "den-decision-" + reference

	tab.Wait(`window.send('{"test":"alert"}')`)
	tab.Wait(`window.shown.size === 2 && window.shown.get("den-test").title === "Den test alert — no action needed."`)
	tab.Wait(`!window.shown.get("den-test").body && !window.shown.get("den-test").actions`)
	tab.Wait(`window.shown.get("` + decision + `").title === "Den needs a decision"`)

	tab.Wait(`window.tap("den-test")`)
	tab.Wait(`window.opened.length === 0`)
	tab.Wait(`window.tap("` + decision + `")`)
	tab.Wait(`window.opened.length === 1 && window.opened[0] === "/push/decision?ref=` + reference + `"`)
}

func TestARefusalLeavesAlertsOff(t *testing.T) {
	t.Parallel()
	d := newAlertDen(t, "ask")
	tab := d.phone()

	for reply, words := range map[string]string{"default": "were not allowed", "denied": "are blocked"} {
		browser.Eval[any](tab, `window.reply = "`+reply+`"`)
		tapAlerts(tab, "data-enable", words)
	}
	tab.Wait(unregistered)
	if n := browser.Eval[int](tab, "window.subscribed"); n != 0 || d.subscriptions() != 0 {
		t.Errorf("after refusals, the browser subscribed %d times and the server keeps %d", n, d.subscriptions())
	}
}

func TestAFailedRegistrationCanBeTriedAgain(t *testing.T) {
	t.Parallel()
	d := newAlertDen(t, "ask")
	d.refused.Store(true)
	tab := d.phone()

	tapAlerts(tab, "data-enable", "Alerts are not on")
	if n := d.subscriptions(); n != 0 {
		t.Fatalf("there are %d subscriptions", n)
	}
	d.refused.Store(false)
	tapAlerts(tab, "data-enable", "Alerts are on")
	if n := browser.Eval[int](tab, "window.subscribed"); n != 1 || d.subscriptions() != 1 {
		t.Errorf("the browser subscribed %d times and the server keeps %d", n, d.subscriptions())
	}
}

// workerStandIn runs the service worker in a page, with stand-ins for what shows
// notifications and holds tabs. SOURCE is the worker.
const workerStandIn = `(() => {
	const handlers = {};
	window.shown = new Map(); window.opened = []; window.focused = []; window.tabs = [];
	const self = {
		addEventListener: (name, handler) => { handlers[name] = handler; },
		registration: { showNotification: async (title, options) => { window.shown.set(options.tag, { title, ...options }); } },
		clients: { matchAll: async () => window.tabs, openWindow: async (url) => { window.opened.push(url); } },
	};
	((self) => {
SOURCE
	})(self);
	const run = async (name, event) => {
		let work;
		handlers[name]({ ...event, waitUntil: (promise) => { work = promise; } });
		await work;
		return true;
	};
	window.send = (data) => run("push", { data: { json: () => JSON.parse(data) } });
	window.notificationCloses = 0;
	window.tap = (tag) => run("notificationclick", { notification: { data: window.shown.get(tag).data, close() { window.notificationCloses++; } } });
})()`

// worker opens a page in which the worker has been sent these references.
func (d *alertDen) worker(references ...string) *browser.Tab {
	d.t.Helper()
	status, source := servertest.Get(d.t, d.URL+"/static/alerts/worker.js")
	if status != http.StatusOK {
		d.t.Fatalf("the worker gave %d", status)
	}
	tab := browser.Open(d.t, d.URL+"/for-you")
	browser.Eval[any](tab, strings.Replace(workerStandIn, "SOURCE", source, 1))
	for _, reference := range references {
		tab.Wait(`window.send('{"decision":"` + reference + `","url":"https://evil.example"}')`)
	}
	return tab
}

// enrolled returns a site with these questions, and one phone that is alerted.
func enrolled(t *testing.T, keys ...string) *alertDen {
	t.Helper()
	d := newAlertDen(t, keys...)
	tapAlerts(d.phone(), "data-enable", "Alerts are on")
	return d
}

func TestARepeatReplacesItsAlertAndNoOther(t *testing.T) {
	t.Parallel()
	d := enrolled(t, "first", "second")
	first, second := d.reference("first"), d.reference("second")
	tab := d.worker(first, first, second)

	tab.Wait(`window.shown.size === 2 && window.shown.has("den-decision-` + first + `") && window.shown.has("den-decision-` + second + `")`)
	tab.Wait(`[...window.shown.values()].every((n) => n.title === "Den needs a decision" && !n.body && !n.actions)`)

	// What is no reference leads nowhere.
	tab.Wait(`window.send('{"decision":"https://evil.example"}')`)
	tab.Wait(`window.tap("den-decision")`)
	tab.Wait(`window.opened.length === 0`)
}

func TestAnAlertShowsItsTitleAndARepeatReplacesIt(t *testing.T) {
	t.Parallel()
	reference := strings.Repeat("C", 26)
	tab := newAlertDen(t).worker()
	tag := "den-decision-" + reference

	for _, title := range []string{"Decide: One?", "Fix: Another"} {
		tab.Wait(`window.send('{"decision":"` + reference + `","title":"` + title + `"}')`)
		tab.Wait(`window.shown.size === 1 && window.shown.get("` + tag + `").title === "` + title + `"`)
	}
	tab.Wait(`window.tap("` + tag + `")`)
	tab.Wait(`window.opened[0] === "/push/decision?ref=` + reference + `"`)
}

func TestATapAsksTheOtherTabsBeforeItOpensAPage(t *testing.T) {
	t.Parallel()
	reference := strings.Repeat("D", 26)
	tab := newAlertDen(t).worker(reference)
	// A tab answers what it is given to say, or nothing.
	browser.Eval[any](tab, `window.make = (name, visibilityState, says) => ({
		url: location.origin + "/" + name, visibilityState,
		postMessage(ref, ports) {
			window.events.push(name + " asked");
			ports[0].onmessage = () => window.events.push(name + " told");
			if (says !== undefined) ports[0].postMessage(says);
		},
		async focus() { window.events.push(name + " focused"); },
	})`)

	for _, c := range []struct {
		tabs, events string
		opened       string
	}{
		{`make("one", "visible", false), make("two", "visible", true)`, "one asked,two asked,two focused,two told", "0"},
		{`make("one", "visible"), make("two", "visible", true)`, "one asked,two asked,two focused,two told", "0"},
		{`make("one", "visible", false), make("two", "visible"), make("three", "hidden", true)`,
			"one asked,two asked,three asked,three focused,three told", "0"},
		{`make("one", "hidden", false), make("two", "visible", false)`, "one asked,two asked", "1"},
	} {
		browser.Eval[any](tab, `window.events = []; window.opened.length = 0; window.tabs = [`+c.tabs+`]`)
		tab.Wait(`window.tap("den-decision-` + reference + `")`)
		// A permission to go that should not be there has time to arrive.
		tab.Wait(`new Promise((done) => setTimeout(() => done(window.events.join() === "` + c.events +
			`" && window.opened.length === ` + c.opened + `), 200))`)
	}
}

func TestAPageWithAnUnconfirmedAnswerSaysNo(t *testing.T) {
	t.Parallel()
	d := enrolled(t, "ask", "other")
	reference := d.reference("other")
	tab := browser.Open(t, d.URL+"/decision?id=ask")
	tab.Wait(`navigator.serviceWorker.register("/static/alerts/worker.js").then(r => !!r.active)`)
	browser.Eval[any](tab, `window.fetch = async () => { throw new Error("lost") };
		document.querySelector('form[action="/decide"] [value="yes"]').click()`)
	tab.Wait(`document.querySelector("#send-status").textContent.startsWith("Could not confirm")`)
	browser.Eval[any](tab, `navigator.serviceWorker.getRegistration("/static/alerts/").then((r) => {
		const {port1, port2} = new MessageChannel();
		port1.onmessage = ({data}) => { window.reply = data; };
		navigator.serviceWorker.dispatchEvent(new MessageEvent("message", {source: r.active, data: "`+reference+`", ports: [port2]}));
		return true;
	})`)
	tab.Wait(`window.reply === false`)
}

func TestATapOpensItsOwnDecisionAndAnswersNothing(t *testing.T) {
	t.Parallel()
	d := enrolled(t, "ask", "other")
	reference := d.reference("ask")
	tap := `window.tap("den-decision-` + reference + `")`
	way := "/push/decision?ref=" + reference

	for _, resolved := range []bool{false, true} {
		if resolved {
			if got := d.post("same-origin", "id=ask&choice=no"); got != http.StatusSeeOther {
				t.Fatalf("the answer gave %d", got)
			}
		}
		tab := d.worker(reference)
		tab.Wait(tap)
		tab.Wait(`window.opened.length === 1 && window.opened[0] === "` + way + `"`)

		// A tab that shows it already is focused instead.
		browser.Eval[any](tab, `window.tabs = [{ url: location.origin + "/decision?id=ask", focus: async () => { window.focused.push(1) } }]`)
		tab.Wait(tap)
		tab.Wait(`window.opened.length === 1 && window.focused.length === 1`)

		// If that tab was just closed, the decision still opens.
		browser.Eval[any](tab, `window.tabs[0].focus = async () => { throw new Error("closed") }`)
		tab.Wait(tap)
		tab.Wait(`window.opened.length === 2`)

		// The first window was used last. A visible one must agree; a hidden
		// one gets the message before focus, without having to wake to reply.
		browser.Eval[any](tab, `window.events = []; window.tabs = [{
			url: location.origin + "/overview", visibilityState: "visible",
			postMessage(ref, ports) { window.events.push(ref); if (ports && window.respond) ports[0].postMessage(true); },
			focus() { window.events.push("focus"); }
		}, {url: location.origin + "/tasks", focus() { window.events.push("wrong"); }}]`)
		tab.Wait(tap)
		tab.Wait(`window.opened.length === 3 && window.events.join() === "` + reference + `"`)
		browser.Eval[any](tab, `window.respond = true; window.events = []`)
		tab.Wait(tap)
		tab.Wait(`window.opened.length === 3 && window.events.join() === "` + reference + `,focus"`)
		browser.Eval[any](tab, `window.respond = false; window.events = []; window.notificationCloses = 0; window.tabs[0].visibilityState = "hidden"`)
		tab.Wait(tap)
		// Nothing says that the page read it, so it can be tapped again.
		tab.Wait(`window.opened.length === 3 && window.events.join() === "` + reference + `,focus" && window.notificationCloses === 0`)

		// A page is not told to go if it cannot be focused.
		browser.Eval[any](tab, `window.told = 0; window.tabs = [{
			url: location.origin + "/overview", visibilityState: "visible",
			postMessage(ref, ports) { ports[0].onmessage = () => window.told++; ports[0].postMessage(true); },
			focus: async () => { throw new Error("closed") }
		}]`)
		tab.Wait(tap)
		tab.Wait(`window.opened.length === 4 && window.told === 0`)

		// In a tab of its own, because a wait can fail while its page is replaced.
		tab = browser.Open(t, d.URL+way)
		shows := `!!document.querySelector('form [value="yes"]')`
		if resolved {
			shows = `!!document.querySelector(".said") && !document.querySelector("main form")`
		}
		tab.Wait(`location.pathname === "/decision" && location.search === "?id=ask" && ` + shows)

		if !resolved {
			if got := d.stored("ask"); got != taskv1.State_STATE_READY {
				t.Errorf("after the tap the question is %v", got)
			}
		}
	}
	if got := d.response("ask"); got.Choice != "no" {
		t.Errorf("after the taps the response is %v", got)
	}
}
