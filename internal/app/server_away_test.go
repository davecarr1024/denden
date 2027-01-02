package app_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/app"
	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

// Both kinds of worker start while the server is not ready, and go on once it is.
func TestAWorkerThatStartsBeforeItsServerGoesOn(t *testing.T) {
	t.Parallel()
	for _, command := range []string{"work", "publisher"} {
		t.Run(command, func(t *testing.T) {
			t.Parallel()
			_, handler := taskv1connect.NewTaskServiceHandler(scheduler{offered: func([]*taskv1.Offer) {}})
			var claims atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == taskv1connect.TaskServiceClaimProcedure && claims.Add(1) <= 2 {
					w.WriteHeader(http.StatusServiceUnavailable)
					return
				}
				handler.ServeHTTP(w, r)
			}))
			t.Cleanup(server.Close)
			settings := env{}
			if command == "publisher" {
				settings = usableSettings(t)
				settings[config.GitHubAPI] = server.URL
			}
			settings[config.ServerURL] = server.URL
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			logs, exited := &servertest.Logs{}, make(chan int, 1)

			go func() { exited <- app.Run(ctx, []string{command}, environment(settings), logs, logs) }()

			logs.Wait(t, "claims work again", nil)
			stop()
			if code := eventually.Receive(t, 30*time.Second, "the worker to stop", exited); code != 0 {
				t.Errorf("exit code %d and\n%s", code, logs)
			}
			if found := logs.Find("claim failed", nil); len(found) != 1 {
				t.Errorf("logged %v, want once", found)
			}
			if strings.Contains(logs.String(), "Service Unavailable") {
				t.Errorf("logged the text of an error: %s", logs)
			}
		})
	}
}

func TestAWorkerWithAWrongSettingStillFailsAtOnce(t *testing.T) {
	t.Parallel()
	for name, settings := range map[string]env{
		"no server":            {},
		"an unknown way to do": {config.ServerURL: "http://127.0.0.1:1", config.Write: "often"},
	} {
		if code, logs := run(t, settings, "work"); code != 1 {
			t.Errorf("%s: exit code %d: %s", name, code, logs)
		}
	}
}
