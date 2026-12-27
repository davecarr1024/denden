package servertest_test

import (
	"fmt"
	"net/http"
	"runtime"
	"strings"
	"testing"

	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/httpserver"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

const unreachable = "postgres://127.0.0.1:1/denden"

func TestStartServesWithoutADatabase(t *testing.T) {
	t.Parallel()
	server := servertest.Start(t, unreachable)
	if status, body := servertest.Get(t, server.URL+httpserver.LivePath); status != http.StatusOK {
		t.Errorf("live = %d %q, want 200", status, body)
	}
}

func TestStopReturnsTheExitCodeEveryTime(t *testing.T) {
	t.Parallel()
	server := servertest.Start(t, unreachable)
	if first, second := server.Stop(), server.Stop(); first != 0 || second != 0 {
		t.Errorf("exit codes = %d, %d; want 0, 0", first, second)
	}
	server.Logs.Wait(t, "stopped", nil)
}

func TestFailedTestPrintsServerLogs(t *testing.T) {
	t.Parallel()
	fake := runFake(func(t testing.TB) {
		servertest.Start(t, unreachable)
		t.Fatalf("the test's own failure")
	})
	if !strings.Contains(fake.logged, `"msg":"listening"`) {
		t.Errorf("printed %q, want the server's logs", fake.logged)
	}
}

func TestPassingTestPrintsNothing(t *testing.T) {
	t.Parallel()
	fake := runFake(func(t testing.TB) { servertest.Start(t, unreachable) })
	if fake.failure != "" || fake.logged != "" {
		t.Errorf("failure %q, printed %q; want neither", fake.failure, fake.logged)
	}
}

func TestServerThatCannotStartFailsAtOnce(t *testing.T) {
	t.Parallel()
	fake := runFake(func(t testing.TB) { servertest.Start(t, "not a url") })
	if !strings.Contains(fake.failure, "exited with code 1") {
		t.Errorf("failure = %q, want the exit code", fake.failure)
	}
	if !strings.Contains(fake.logged, "must start with postgres") {
		t.Errorf("printed %q, want the cause", fake.logged)
	}
}

func TestSettingsReachTheServer(t *testing.T) {
	t.Parallel()
	fake := runFake(func(t testing.TB) {
		servertest.Start(t, unreachable, map[string]string{config.Lease: "soon"})
	})
	if !strings.Contains(fake.logged, config.Lease+" must be a duration") {
		t.Errorf("printed %q, want a complaint about the setting", fake.logged)
	}
}

func TestLogsFindMatchesMessageAndFields(t *testing.T) {
	t.Parallel()
	logs := &servertest.Logs{}
	_, _ = fmt.Fprintln(logs, "not a record")
	logs.Logger().Info("request", "status", 200, "path", "/a")
	logs.Logger().Info("request", "status", 503, "path", "/b")
	logs.Logger().Info("other", "status", 503)

	for _, test := range []struct {
		name    string
		message string
		fields  servertest.Fields
		want    int
	}{
		{"message only", "request", nil, 2},
		{"message and field", "request", servertest.Fields{"status": 503}, 1},
		{"every field must match", "request", servertest.Fields{"status": 503, "path": "/a"}, 0},
		{"absent field", "request", servertest.Fields{"color": nil}, 0},
		{"unknown message", "missing", nil, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := logs.Find(test.message, test.fields); len(got) != test.want {
				t.Errorf("found %v, want %d records", got, test.want)
			}
		})
	}
}

func TestLogsWaitSeesALaterRecord(t *testing.T) {
	t.Parallel()
	logs := &servertest.Logs{}
	go logs.Logger().Info("done", "answer", 42)
	if got := logs.Wait(t, "done", nil)["answer"]; got != 42.0 {
		t.Errorf("answer = %v, want 42", got)
	}
}

// fakeTest stands in for a test, so that its failure and output can be
// inspected.
type fakeTest struct {
	testing.TB
	failure, logged string
	cleanups        []func()
}

func (*fakeTest) Helper()                           {}
func (f *fakeTest) Failed() bool                    { return f.failure != "" }
func (f *fakeTest) Cleanup(run func())              { f.cleanups = append(f.cleanups, run) }
func (f *fakeTest) Logf(format string, args ...any) { f.logged += fmt.Sprintf(format, args...) }
func (f *fakeTest) Fatalf(format string, args ...any) {
	f.failure = fmt.Sprintf(format, args...)
	runtime.Goexit()
}

// runFake runs body as a test of its own, including its cleanup.
func runFake(body func(testing.TB)) *fakeTest {
	fake := &fakeTest{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() {
			for i := len(fake.cleanups) - 1; i >= 0; i-- {
				fake.cleanups[i]()
			}
		}()
		body(fake)
	}()
	<-done
	return fake
}
