//go:build integration

package pages_test

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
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

// alertDen is a site that alerts too. What it pushes goes nowhere.
type alertDen struct {
	*site
	alerts  *push.Service
	pool    *pgxpool.Pool
	refused atomic.Bool // Whether registering a subscription fails.
}

type pushSink struct{}

func (pushSink) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusCreated, Body: http.NoBody}, nil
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
	d.alerts.Transport = pushSink{}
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
	window.tap = (tag) => run("notificationclick", { notification: { data: window.shown.get(tag).data, close() {} } });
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

		// In a tab of its own, because a wait can fail while its page is replaced.
		tab = browser.Open(t, d.URL+way)
		shows := `!!document.querySelector('form [value="yes"]')`
		if resolved {
			shows = `!!document.querySelector(".said") && !document.querySelector("form")`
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
