package stop_test

import (
	"context"
	"encoding/base64"
	"errors"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/passkey"
	"github.com/davecarr1024/denden/internal/scheduler"
	"github.com/davecarr1024/denden/internal/stop"
	"github.com/davecarr1024/denden/internal/testkit/passkeytest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

// den stands in for the scheduler. Each error is what the matching call returns.
type den struct {
	now             scheduler.Stopping
	readErr, setErr error
}

func (d *den) Stopping(context.Context) (scheduler.Stopping, error) { return d.now, d.readErr }

func (d *den) Stop(_ context.Context, by string) error { return d.set(true, by) }

func (d *den) Start(_ context.Context, number int64, by string) error {
	if number != d.now.Number {
		return scheduler.ErrMoved
	}
	return d.set(false, by)
}

func (d *den) set(stopped bool, by string) error {
	if d.setErr == nil {
		d.now = scheduler.Stopping{Stopped: stopped, Number: d.now.Number + 1, By: by, At: time.Date(2026, 12, 30, 14, 0, int(d.now.Number), 0, time.UTC)}
	}
	return d.setErr
}

func serve(t *testing.T, d *den, keys ...[]byte) string {
	t.Helper()
	logs := &servertest.Logs{}
	server := httptest.NewServer(authority.Entrance(authority.Only([]string{"ann@example.com", "owner@example.com", "ann\u202e"}))(stop.Handler(d, stop.Owner{Origin: passkeytest.Origin, Keys: keys}, "den start", logs.Logger())))
	t.Cleanup(server.Close)
	return server.URL
}

// signed is the form of a start.
func signed(s passkey.Signature) string {
	form := url.Values{"to": {"start"}}
	for name, value := range map[string][]byte{"client_data": s.ClientData, "authenticator_data": s.AuthenticatorData, "signature": s.Signature} {
		form.Set(name, base64.StdEncoding.EncodeToString(value))
	}
	return form.Encode()
}

// send asks as a browser does, through a proxy that names ann if no other login is given, and returns the status and the page.
func send(t *testing.T, method, url, form, site string, login ...string) (int, string) {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(form))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Sec-Fetch-Site", site)
	request.Header.Set("Tailscale-User-Login", append(login, "ann@example.com")[0])
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, string(body)
}

func expect(t *testing.T, status int, body string, want int, text ...string) {
	t.Helper()
	if status != want {
		t.Errorf("status %d, want %d: %s", status, want, body)
	}
	for _, part := range text {
		if !strings.Contains(body, part) {
			t.Errorf("the answer lacks %q:\n%s", part, body)
		}
	}
}

func TestTheOwnerStopsAndStartsFromThePage(t *testing.T) {
	t.Parallel()
	d, key := &den{}, passkeytest.New(t)
	at := serve(t, d, key.Public())
	ask := stop.Ask(http.DefaultClient, at+"/")

	status, body := send(t, http.MethodGet, at+stop.Path, "", "")
	expect(t, status, body, http.StatusOK, "Denden is working", `value="stop"`, `href="/execution"`)
	if strings.Contains(body, " by ") {
		t.Errorf("the page names somebody before anything was recorded:\n%s", body)
	}

	status, body = send(t, http.MethodPost, at+stop.Path, "to=stop", "same-origin")
	expect(t, status, body, http.StatusOK, "Denden is stopped", `value="start"`, stop.Statement(d.now),
		"Stopped by ann@example.com, <time datetime=\"2026-12-30T14:00:00Z\">2026-12-30T14:00:00Z</time>", "<code>den start</code>")
	if stopped, err := ask(t.Context()); err != nil || !stopped {
		t.Errorf("asked, it says %v, %v", stopped, err)
	}

	start := signed(key.Sign(stop.Statement(d.now)))
	status, body = send(t, http.MethodPost, at+stop.Path, start, "same-origin", "ann@example.com")
	expect(t, status, body, http.StatusOK, "Denden is working", "Started by the owner, with a passkey")
	if stopped, err := ask(t.Context()); err != nil || stopped {
		t.Errorf("asked, it says %v, %v", stopped, err)
	}

	// The same start does not undo a later stop.
	send(t, http.MethodPost, at+stop.Path, "to=stop", "same-origin")
	status, body = send(t, http.MethodPost, at+stop.Path, start, "same-origin", "ann@example.com")
	expect(t, status, body, http.StatusForbidden, "Only the owner's passkey")
	if !d.now.Stopped {
		t.Error("an old start undid a later stop")
	}
}

func TestOnlyTheOwnerStarts(t *testing.T) {
	t.Parallel()
	mine, other := passkeytest.New(t), passkeytest.New(t)
	now := scheduler.Stopping{Stopped: true, Number: 7}
	yes := signed(mine.Sign(stop.Statement(now)))
	for name, test := range map[string]struct {
		form string
		keys [][]byte
	}{
		"nothing signed":     {"to=start", [][]byte{mine.Public()}},
		"what is no base64":  {"to=start&signature=%21", [][]byte{mine.Public()}},
		"another passkey":    {signed(other.Sign(stop.Statement(now))), [][]byte{mine.Public()}},
		"another statement":  {signed(mine.Sign("Yes to: go on")), [][]byte{mine.Public()}},
		"no owner is known":  {yes, nil},
		"a name in a header": {"to=start", [][]byte{mine.Public()}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := &den{now: now}
			status, body := send(t, http.MethodPost, serve(t, d, test.keys...)+stop.Path, test.form, "same-origin", "owner@example.com")
			expect(t, status, body, http.StatusForbidden, "Only the owner's passkey")
			if !d.now.Stopped {
				t.Error("started")
			}
		})
	}
	status, body := send(t, http.MethodGet, serve(t, &den{now: now})+stop.Path, "", "")
	expect(t, status, body, http.StatusOK, "To start it again, run <code>den start</code>")
	if strings.Contains(body, `value="start"`) {
		t.Errorf("without a key, the page offers a start:\n%s", body)
	}
}

func TestAStartNeedsAPersonBesideThePasskey(t *testing.T) {
	t.Parallel()
	key, logs := passkeytest.New(t), &servertest.Logs{}
	d := &den{now: scheduler.Stopping{Stopped: true, Number: 7}}
	workers := httptest.NewServer(stop.Handler(d, stop.Owner{Origin: passkeytest.Origin, Keys: [][]byte{key.Public()}}, "", logs.Logger()))
	t.Cleanup(workers.Close)
	start := signed(key.Sign(stop.Statement(d.now)))
	for name, test := range map[string]struct{ at, login string }{
		"no name at the entrance":        {serve(t, d, key.Public()), ""},
		"a name at the workers' address": {workers.URL, "ann@example.com"},
	} {
		status, body := send(t, http.MethodPost, test.at+stop.Path, start, "same-origin", test.login)
		expect(t, status, body, http.StatusForbidden, "Den does not know who you are")
		if !d.now.Stopped {
			t.Fatalf("%s started it", name)
		}
	}
}

func TestAStopIsRecordedWithTheNameOfWhoPressedIt(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{"ann@example.com": "ann@example.com", "ann\u202e": "ann[U&#43;202E]"} {
		d := &den{}
		status, body := send(t, http.MethodPost, serve(t, d)+stop.Path, "to=stop", "same-origin", name)
		expect(t, status, body, http.StatusOK, "Denden is stopped", "Stopped by "+want, "Den knows you as "+want)
	}
}

func TestAReaderCanNeitherStopNorStart(t *testing.T) {
	t.Parallel()
	for name, why := range map[string]string{"eve@example.com": "Den&#39;s owner says who may act", "": "Den does not know who you are"} {
		for _, stopped := range []bool{false, true} {
			d := &den{now: scheduler.Stopping{Stopped: stopped, Number: 7}}
			key := passkeytest.New(t)
			at := serve(t, d, key.Public()) + stop.Path
			status, body := send(t, http.MethodGet, at, "", "", name)
			expect(t, status, body, http.StatusOK, why)
			if strings.Contains(body, `action="/stop"`) {
				t.Errorf("the page offers %q a button:\n%s", name, body)
			}
			for _, form := range []string{"to=stop", signed(key.Sign(stop.Statement(d.now)))} {
				status, body := send(t, http.MethodPost, at, form, "same-origin", name)
				expect(t, status, body, http.StatusForbidden, html.UnescapeString(why))
			}
			if d.now.Number != 7 {
				t.Errorf("%q changed it: %+v", name, d.now)
			}
		}
	}
}

func TestAStopAtTheWorkersAddressIsTakenToo(t *testing.T) {
	t.Parallel()
	d, logs := &den{}, &servertest.Logs{}
	server := httptest.NewServer(stop.Handler(d, stop.Owner{}, "", logs.Logger()))
	t.Cleanup(server.Close)

	status, body := send(t, http.MethodPost, server.URL+stop.Path, "to=stop", "same-origin", "ann@example.com")

	expect(t, status, body, http.StatusOK, "Stopped by someone at the workers")
	if strings.Contains(body, "ann") || strings.Contains(body, "Den knows you") {
		t.Errorf("a name is believed where workers come in:\n%s", body)
	}
}

// moving is stopped once more between the check of a start and the start.
type moving struct{ den }

func (*moving) Start(context.Context, int64, string) error { return scheduler.ErrMoved }

func TestAStartThatComesTooLateSaysSo(t *testing.T) {
	t.Parallel()
	key, d := passkeytest.New(t), &moving{den{now: scheduler.Stopping{Stopped: true}}}
	logs := &servertest.Logs{}
	server := httptest.NewServer(authority.Entrance(authority.Anyone)(stop.Handler(d, stop.Owner{Origin: passkeytest.Origin, Keys: [][]byte{key.Public()}}, "", logs.Logger())))
	t.Cleanup(server.Close)

	status, body := send(t, http.MethodPost, server.URL+stop.Path, signed(key.Sign(stop.Statement(d.now))), "same-origin")
	expect(t, status, body, http.StatusConflict, "Load it again")
}

func TestOnlyItsOwnPageStopsAndStarts(t *testing.T) {
	t.Parallel()
	d := &den{}
	at := serve(t, d)

	for _, site := range []string{"", "cross-site", "same-site", "none"} {
		status, body := send(t, http.MethodPost, at+stop.Path, "to=stop", site)
		expect(t, status, body, http.StatusForbidden)
	}
	status, body := send(t, http.MethodPost, at+stop.Path, "to=maybe", "same-origin")
	expect(t, status, body, http.StatusBadRequest)
	if d.now.Stopped {
		t.Error("stopped")
	}
}

func TestWhatCannotBeReadOrStoredIsNotClaimed(t *testing.T) {
	t.Parallel()
	broken := errors.New("broken")
	for name, test := range map[string]struct {
		den          den
		method, path string
		form         string
	}{
		"the page":  {den{readErr: broken}, http.MethodGet, stop.Path, ""},
		"a stop":    {den{setErr: broken}, http.MethodPost, stop.Path, "to=stop"},
		"a start":   {den{readErr: broken}, http.MethodPost, stop.Path, "to=start"},
		"the state": {den{readErr: broken}, http.MethodGet, stop.StatePath, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			status, body := send(t, test.method, serve(t, &test.den)+test.path, test.form, "same-origin", "ann@example.com")
			expect(t, status, body, http.StatusServiceUnavailable, "cannot do this now")
		})
	}
}

// Nobody may go on because a server did not say whether it is stopped.
func TestAskingFailsWithoutAClearAnswer(t *testing.T) {
	t.Parallel()
	other := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(other.Close)
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	for _, server := range []string{other.URL, gone.URL, "http://\x00"} {
		if _, err := stop.Ask(http.DefaultClient, server)(t.Context()); err == nil {
			t.Errorf("an answer from %q", server)
		}
	}
}
