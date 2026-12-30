//go:build integration

package app_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/davecarr1024/denden/internal/app"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

// Each worker starts as in compose.yaml, and offers what it can do.
func TestEveryWorkerOfDenMayDoWhatItOffers(t *testing.T) {
	t.Parallel()
	server := servertest.Start(t, dbtest.URL(dbtest.New(t)))
	server.WaitReady()
	publisher := usableSettings(t)
	publisher[config.GitHubRepository] = "davecarr1024/denden"
	publisher[config.GitHubAPI] = "http://127.0.0.1:1"
	claims := 0
	for _, worker := range []struct {
		kind, command string
		settings      env
	}{
		{"worker", "work", env{}},
		{"writer", "work", env{config.Write: "claude", config.ClaudeQuota: "claude-plan"}},
		{"reviewer", "work", env{config.Review: "codex"}},
		{"publisher", "publisher", publisher},
	} {
		ctx, stop := context.WithCancel(t.Context())
		worker.settings[config.ServerURL] = server.URL
		worker.settings[config.WorkerSecret] = authority.SecretOf(worker.kind, servertest.Secret)
		logs, done := &servertest.Logs{}, make(chan int, 1)
		go func() {
			done <- app.Run(ctx, []string{worker.command}, environment(worker.settings), logs, logs)
		}()
		asked := servertest.Fields{"path": "/denden.task.v1.TaskService/Claim"}
		eventually.Within(t, 30*time.Second, "the "+worker.kind+" to ask for work", func() error {
			if len(server.Logs.Find("request", asked)) > claims {
				return nil
			}
			return context.DeadlineExceeded
		})
		stop()
		<-done
		for _, claim := range server.Logs.Find("request", asked)[claims:] {
			if claim["status"] != float64(http.StatusOK) {
				t.Errorf("the %s asked for work and got %v", worker.kind, claim["status"])
			}
		}
		claims = len(server.Logs.Find("request", asked))
	}
}
