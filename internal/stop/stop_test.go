package stop_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/stop"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

// den stands in for the scheduler. Each error is what the matching call returns.
type den struct {
	taskv1connect.TaskServiceClient
	stopped                  bool
	readErr, setErr, listErr error
}

func (d *den) Stopped(context.Context) (bool, error) { return d.stopped, d.readErr }

func (d *den) SetStopped(_ context.Context, stopped bool) error {
	if d.setErr == nil {
		d.stopped = stopped
	}
	return d.setErr
}

func (d *den) List(context.Context, *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	return connect.NewResponse(&taskv1.ListResponse{Tasks: []*taskv1.Task{{Id: "writing"}}}), d.listErr
}

func serve(t *testing.T, d *den) string {
	t.Helper()
	logs := &servertest.Logs{}
	server := httptest.NewServer(stop.Handler(d, d, logs.Logger()))
	t.Cleanup(server.Close)
	return server.URL
}

// send asks as a browser does, and returns the status and the page.
func send(t *testing.T, method, url, form, site string) (int, string) {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), method, url, strings.NewReader(form))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Sec-Fetch-Site", site)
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
	d := &den{}
	url := serve(t, d)
	ask := stop.Ask(http.DefaultClient, url+"/")

	status, body := send(t, http.MethodGet, url+stop.Path, "", "")
	expect(t, status, body, http.StatusOK, "Denden is working", `value="stop"`, `href="/task?id=writing"`)

	status, body = send(t, http.MethodPost, url+stop.Path, "to=stop", "same-origin")
	expect(t, status, body, http.StatusOK, "Denden is stopped", `value="start"`)
	if stopped, err := ask(t.Context()); err != nil || !stopped {
		t.Errorf("asked, it says %v, %v", stopped, err)
	}

	status, body = send(t, http.MethodPost, url+stop.Path, "to=start", "same-origin")
	expect(t, status, body, http.StatusOK, "Denden is working")
	if stopped, err := ask(t.Context()); err != nil || stopped {
		t.Errorf("asked, it says %v, %v", stopped, err)
	}
}

func TestOnlyItsOwnPageStopsAndStarts(t *testing.T) {
	t.Parallel()
	d := &den{stopped: true}
	url := serve(t, d)

	for _, site := range []string{"", "cross-site", "same-site", "none"} {
		status, body := send(t, http.MethodPost, url+stop.Path, "to=start", site)
		expect(t, status, body, http.StatusForbidden)
	}
	status, body := send(t, http.MethodPost, url+stop.Path, "to=maybe", "same-origin")
	expect(t, status, body, http.StatusBadRequest)
	if !d.stopped {
		t.Error("started")
	}
}

func TestWhatCannotBeReadOrStoredIsNotClaimed(t *testing.T) {
	t.Parallel()
	broken := errors.New("broken")
	for name, test := range map[string]struct {
		den          den
		method, path string
	}{
		"the page":  {den{readErr: broken}, http.MethodGet, stop.Path},
		"its list":  {den{listErr: broken}, http.MethodGet, stop.Path},
		"a stop":    {den{setErr: broken}, http.MethodPost, stop.Path},
		"the state": {den{readErr: broken}, http.MethodGet, stop.StatePath},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			status, body := send(t, test.method, serve(t, &test.den)+test.path, "to=stop", "same-origin")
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
