package httpserver_test

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/davecarr1024/denden/internal/httpserver"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

const limit = 10 * time.Second

func alwaysReady(context.Context) error { return nil }

// running is a server under test that has started.
type running struct {
	addr   string
	stop   context.CancelFunc
	result chan error // Receives what Serve returned.
}

func (r *running) url(path string) string { return "http://" + r.addr + path }

func serve(t *testing.T, server *httpserver.Server) *running {
	t.Helper()
	listener := listen(t)
	ctx, stop := context.WithCancel(context.Background())
	t.Cleanup(stop)
	r := &running{addr: listener.Addr().String(), stop: stop, result: make(chan error, 1)}
	go func() { r.result <- server.Serve(ctx, httpserver.Door{Listener: listener}) }()
	return r
}

func listen(t *testing.T) net.Listener {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return listener
}

func (r *running) waitForResult(t *testing.T) error {
	t.Helper()
	return eventually.Receive(t, limit, "Serve to return", r.result)
}

// waitUntilClosed waits until new connections are refused, which proves that
// shutdown has begun and not only been requested.
func (r *running) waitUntilClosed(t *testing.T) {
	t.Helper()
	eventually.Within(t, limit, "new connections to be refused", func() error {
		if conn, err := net.Dial("tcp", r.addr); err == nil {
			_ = conn.Close()
			return errors.New("connection accepted")
		}
		return nil
	})
}

// slowRequest is a request whose handler waits to be told to finish.
type slowRequest struct {
	finish func()
	answer chan string // Receives the body, or the client's error.
}

func startSlowRequest(t *testing.T, server *httpserver.Server) (*running, *slowRequest) {
	t.Helper()
	started, release := make(chan bool, 1), make(chan struct{})
	server.Handle("/slow", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		started <- true
		<-release
		_, _ = io.WriteString(w, "finished")
	}))
	r := serve(t, server)
	request := &slowRequest{finish: func() { close(release) }, answer: make(chan string, 1)}
	go func() {
		response, err := http.Get(r.url("/slow"))
		if err != nil {
			request.answer <- err.Error()
			return
		}
		defer func() { _ = response.Body.Close() }()
		body, _ := io.ReadAll(response.Body)
		request.answer <- string(body)
	}()
	eventually.Receive(t, limit, "the request to reach its handler", started)
	return r, request
}

func TestHealth(t *testing.T) {
	t.Parallel()
	broken := func(context.Context) error { return errors.New("secret database detail") }
	for _, test := range []struct {
		name   string
		ready  func(context.Context) error
		path   string
		status int
		body   string
	}{
		{"live", alwaysReady, httpserver.LivePath, http.StatusOK, "live\n"},
		{"live although not ready", broken, httpserver.LivePath, http.StatusOK, "live\n"},
		{"ready", alwaysReady, httpserver.ReadyPath, http.StatusOK, "ready\n"},
		{"not ready", broken, httpserver.ReadyPath, http.StatusServiceUnavailable, "not ready\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			server := serve(t, httpserver.New((&servertest.Logs{}).Logger(), test.ready))
			if status, body := servertest.Get(t, server.url(test.path)); status != test.status || body != test.body {
				t.Errorf("got %d %q, want %d %q", status, body, test.status, test.body)
			}
		})
	}
}

func TestOnlyExpectedNamesAreServed(t *testing.T) {
	t.Parallel()
	server := httpserver.New((&servertest.Logs{}).Logger(), alwaysReady)
	server.Names = []string{"Server"}
	r := serve(t, server)
	for host, want := range map[string]int{
		"localhost": http.StatusOK, "localhost:80": http.StatusOK, "server:8080": http.StatusOK, "LOCALHOST": http.StatusOK,
		"127.0.0.1:1": http.StatusOK, "[::1]:1": http.StatusOK, "10.0.0.7": http.StatusOK,
		"evil.example": http.StatusMisdirectedRequest, "localhost.evil.example:80": http.StatusMisdirectedRequest,
		"127.0.0.1.evil.example": http.StatusMisdirectedRequest,
	} {
		request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, r.url(httpserver.LivePath), nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Host = host
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		_ = response.Body.Close()
		if response.StatusCode != want {
			t.Errorf("%s got %d, want %d", host, response.StatusCode, want)
		}
	}
}

func TestNotReadyLogsTheCause(t *testing.T) {
	t.Parallel()
	logs := &servertest.Logs{}
	server := serve(t, httpserver.New(logs.Logger(), func(context.Context) error {
		return errors.New("database is asleep")
	}))
	servertest.Get(t, server.url(httpserver.ReadyPath))
	logs.Wait(t, "not ready", servertest.Fields{"level": "WARN", "error": "database is asleep"})
}

func TestReadinessCheckHasADeadline(t *testing.T) {
	t.Parallel()
	limited := make(chan bool, 1)
	server := serve(t, httpserver.New((&servertest.Logs{}).Logger(), func(ctx context.Context) error {
		_, ok := ctx.Deadline()
		limited <- ok
		return nil
	}))
	servertest.Get(t, server.url(httpserver.ReadyPath))
	if !eventually.Receive(t, limit, "the readiness check to run", limited) {
		t.Error("a stuck database could hang the readiness check forever")
	}
}

func TestRequestsAreLoggedWithTheirStatus(t *testing.T) {
	t.Parallel()
	logs := &servertest.Logs{}
	server := httpserver.New(logs.Logger(), alwaysReady)
	server.Handle("/silent", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	server.Handle("/teapot", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	}))
	server.Handle("/too-late", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "body")
		w.WriteHeader(http.StatusInternalServerError)
	}))
	r := serve(t, server)

	for path, status := range map[string]int{"/silent": 200, "/teapot": 418, "/absent": 404, "/too-late": 200} {
		if got, _ := servertest.Get(t, r.url(path)); got != status {
			t.Errorf("%s = %d, want %d", path, got, status)
		}
		record := logs.Wait(t, "request", servertest.Fields{"method": "GET", "path": path, "status": status})
		// What succeeds at once is only for whoever wants all.
		if quiet := record["level"] == "DEBUG"; quiet != (status == http.StatusOK) {
			t.Errorf("%s is logged at level %v", path, record["level"])
		}
		if took, _ := record["duration"].(float64); took <= 0 {
			t.Errorf("%s took %v, want a positive duration", path, record["duration"])
		}
	}
}

func TestHandlersCanStream(t *testing.T) {
	t.Parallel()
	server := httpserver.New((&servertest.Logs{}).Logger(), alwaysReady)
	release := make(chan struct{})
	flushed := make(chan error, 1)
	server.Handle("/stream", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "first\n")
		err := http.NewResponseController(w).Flush()
		flushed <- err
		if err == nil {
			<-release
		}
	}))
	r := serve(t, server)
	defer close(release)

	response, err := http.Get(r.url("/stream"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()

	if err := eventually.Receive(t, limit, "the flush", flushed); err != nil {
		t.Fatalf("flush: %v", err)
	}
	if line, err := bufio.NewReader(response.Body).ReadString('\n'); line != "first\n" {
		t.Errorf("read %q, %v while the handler was still running", line, err)
	}
}

func TestStoppingFinishesRunningRequests(t *testing.T) {
	t.Parallel()
	logs := &servertest.Logs{}
	server, request := startSlowRequest(t, httpserver.New(logs.Logger(), alwaysReady))

	server.stop()
	server.waitUntilClosed(t)
	select {
	case err := <-server.result:
		t.Fatalf("Serve returned %v while a request was running", err)
	default:
	}
	request.finish()

	if answer := eventually.Receive(t, limit, "the answer", request.answer); answer != "finished" {
		t.Errorf("answer = %q, want finished", answer)
	}
	if err := server.waitForResult(t); err != nil {
		t.Errorf("Serve = %v, want a clean stop", err)
	}
	logs.Wait(t, "stopped", nil)
}

func TestStoppingGivesUpAfterGrace(t *testing.T) {
	t.Parallel()
	logs := &servertest.Logs{}
	impatient := httpserver.New(logs.Logger(), alwaysReady)
	impatient.Grace = 10 * time.Millisecond
	server, request := startSlowRequest(t, impatient)
	defer request.finish()

	server.stop()

	err := server.waitForResult(t)
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "requests still running after 10ms") {
		t.Errorf("Serve = %v, want it to report the running request", err)
	}
	if stopped := logs.Find("stopped", nil); stopped != nil {
		t.Errorf("logged a clean stop: %v", stopped)
	}
}

func TestServeReportsAFailedListener(t *testing.T) {
	t.Parallel()
	listener := listen(t)
	_ = listener.Close()

	other := listen(t)

	err := httpserver.New((&servertest.Logs{}).Logger(), alwaysReady).Serve(t.Context(), httpserver.Door{Listener: other}, httpserver.Door{Listener: listener})

	if !errors.Is(err, net.ErrClosed) {
		t.Errorf("Serve = %v, want the listener's error", err)
	}
	if _, err := other.Accept(); !errors.Is(err, net.ErrClosed) {
		t.Errorf("the other door is still open: %v", err)
	}
}

func TestGivingUpCancelsRunningRequests(t *testing.T) {
	t.Parallel()
	impatient := httpserver.New((&servertest.Logs{}).Logger(), alwaysReady)
	impatient.Grace = 10 * time.Millisecond
	started, cancelled := make(chan struct{}), make(chan struct{})
	impatient.Handle("/stuck", http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
		close(cancelled)
	}))
	server := serve(t, impatient)
	go func() {
		if response, err := http.Get(server.url("/stuck")); err == nil {
			_ = response.Body.Close()
		}
	}()
	eventually.Receive(t, limit, "the request to reach its handler", started)

	server.stop()

	eventually.Receive(t, limit, "the request to be cancelled", cancelled)
}

func TestPanicsAreLoggedAndSurvived(t *testing.T) {
	t.Parallel()
	logs := &servertest.Logs{}
	server := httpserver.New(logs.Logger(), alwaysReady)
	server.Handle("/panic", http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }))
	r := serve(t, server)

	if response, err := http.Get(r.url("/panic")); err == nil {
		_ = response.Body.Close()
		t.Errorf("answered with %s, want a dropped connection", response.Status)
	}

	logs.Wait(t, "request", servertest.Fields{"path": "/panic", "status": 500})
	eventually.Within(t, limit, "the panic to be logged", func() error {
		if !strings.Contains(logs.String(), "boom") {
			return errors.New(logs.String())
		}
		return nil
	})
	if status, _ := servertest.Get(t, r.url(httpserver.LivePath)); status != http.StatusOK {
		t.Errorf("live after a panic = %d, want 200", status)
	}
}

func TestStalledClientsAreDisconnected(t *testing.T) {
	t.Parallel()
	server := httpserver.New((&servertest.Logs{}).Logger(), alwaysReady)
	server.ReceiveTimeout = 50 * time.Millisecond
	server.Handle("/upload", http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
	}))
	r := serve(t, server)

	for name, sent := range map[string]string{
		"in the headers": "GET /livez HTTP/1.1\r\n",
		"in the body":    "POST /upload HTTP/1.1\r\nHost: denden\r\nContent-Length: 100\r\n\r\nonly this",
	} {
		conn, err := net.Dial("tcp", r.addr)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = conn.Close() }()
		_ = conn.SetReadDeadline(time.Now().Add(limit))
		if _, err := io.WriteString(conn, sent); err != nil {
			t.Fatal(err)
		}
		if _, err := io.ReadAll(conn); errors.Is(err, os.ErrDeadlineExceeded) {
			t.Errorf("the server kept waiting for a client that stalled %s", name)
		}
	}
}

func TestReceiveTimeoutDoesNotLimitTheWorkItself(t *testing.T) {
	t.Parallel()
	server := httpserver.New((&servertest.Logs{}).Logger(), alwaysReady)
	server.ReceiveTimeout = 50 * time.Millisecond
	server.Handle("/work", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		select {
		case <-r.Context().Done():
			w.WriteHeader(http.StatusGatewayTimeout)
		case <-time.After(4 * server.ReceiveTimeout):
		}
	}))
	r := serve(t, server)
	response, err := http.Post(r.url("/work"), "text/plain", strings.NewReader("all of it"))
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Errorf("status = %d, want 200: the work was cancelled", response.StatusCode)
	}
}
