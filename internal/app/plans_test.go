//go:build integration

package app_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"connectrpc.com/connect"

	planv1 "github.com/davecarr1024/denden/gen/denden/plan/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/app"
	"github.com/davecarr1024/denden/internal/config"
	reviews "github.com/davecarr1024/denden/internal/review"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	"github.com/davecarr1024/denden/internal/work"
)

// standIn puts a program of that name ahead of any other. It changes the
// environment, so a test that uses it cannot run beside others.
func standIn(t *testing.T, name, script string) {
	t.Helper()
	dir := t.TempDir()
	syscall.ForkLock.RLock()
	err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+script), 0o700)
	syscall.ForkLock.RUnlock()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// worker runs `denden work` until the test ends.
func worker(t *testing.T, settings map[string]string) {
	t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	out, done := &bytes.Buffer{}, make(chan struct{})
	go func() {
		defer close(done)
		app.Run(ctx, []string{"work"}, environment(settings), out, out)
	}()
	t.Cleanup(func() { stop(); <-done })
}

func waitForReading(t *testing.T, server *servertest.Server, plan, window string, stop int32) {
	t.Helper()
	eventually.Within(t, 30*time.Second, "a reading of "+plan, func() error {
		response, err := server.Plans.ListReadings(t.Context(), connect.NewRequest(&planv1.ListReadingsRequest{}))
		if err != nil {
			return err
		}
		for _, r := range response.Msg.Readings {
			if r.Plan == plan && r.StopPercent == stop && r.Windows[0].Name == window {
				return nil
			}
		}
		return errors.New("not there yet")
	})
}

func TestAReviewerKeepsTheReadingOfItsPlan(t *testing.T) {
	standIn(t, "codex", `read -r a; read -r b; read -r c
echo '{"id":2,"result":{"rateLimits":{"primary":{"usedPercent":5,"windowDurationMins":300,"resetsAt":4000000000}}}}'
`)
	server := servertest.Start(t, dbtest.URL(dbtest.New(t)), nil)
	server.WaitReady()

	worker(t, map[string]string{config.ServerURL: server.URL, config.Review: "codex"})

	waitForReading(t, server, "codex-plan", "5-hour", 80)
}

func TestClaudeSaysHowFullItsPlanIsWithAnAnswer(t *testing.T) {
	standIn(t, "claude", `cat >/dev/null
echo '{"type":"rate_limit_event","rate_limit_info":{"unifiedWindows":{"seven_day":{"utilization":0.5}}}}'
echo '{"type":"result","structured_output":{"findings":[]},"total_cost_usd":0}'
`)
	server := servertest.Start(t, dbtest.URL(dbtest.New(t)), nil)
	server.WaitReady()
	worker(t, map[string]string{config.ServerURL: server.URL, config.Review: "claude", config.ClaudeQuota: "claude-plan"})
	client := work.Client{Tasks: server.Tasks, CapMicrodollars: 10_000_000}

	_, err := work.Submit(t.Context(), client, "r", reviews.FindDefects, &reviewv1.FindDefectsRequest{
		Material: &reviewv1.Material{Files: []*reviewv1.File{{Path: "a"}}},
	})

	if err != nil {
		t.Fatal(err)
	}
	waitForReading(t, server, "claude-plan", "weekly", 100)
}

func TestAReviewerSaysWhenItCannotReadItsPlan(t *testing.T) {
	standIn(t, "codex", "exit 1\n")
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	url := scheduler{offered: func([]*taskv1.Offer) {}}.start(t)
	out, exited := &servertest.Logs{}, make(chan int, 1)

	go func() {
		exited <- app.Run(ctx, []string{"work"}, environment(map[string]string{config.ServerURL: url, config.Review: "codex"}), out, out)
	}()

	out.Wait(t, "the plan's usage was not read", nil)
	stop()
	if code := eventually.Receive(t, 30*time.Second, "the worker to stop", exited); code != 0 {
		t.Errorf("exit code %d and\n%s", code, out)
	}
}

// A reading is a side matter: a worker whose server cannot store one works on.
func TestAReadingThatCannotBeStoredStopsNothing(t *testing.T) {
	standIn(t, "codex", `read -r a; read -r b; read -r c
echo '{"id":2,"result":{"rateLimits":{"primary":{"usedPercent":5}}}}'
`)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	url := scheduler{offered: func([]*taskv1.Offer) {}}.start(t)
	out, exited := &servertest.Logs{}, make(chan int, 1)

	go func() {
		exited <- app.Run(ctx, []string{"work"}, environment(map[string]string{config.ServerURL: url, config.Review: "codex"}), out, out)
	}()

	out.Wait(t, "a reading of a plan was not stored", nil)
	stop()
	if code := eventually.Receive(t, 30*time.Second, "the worker to stop", exited); code != 0 {
		t.Errorf("exit code %d and\n%s", code, out)
	}
}
