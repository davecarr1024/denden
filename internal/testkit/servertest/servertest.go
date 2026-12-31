// Package servertest runs the real denden server inside a test.
package servertest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"testing"
	"time"

	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	"github.com/davecarr1024/denden/gen/denden/plan/v1/planv1connect"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/gen/denden/view/v1/viewv1connect"
	"github.com/davecarr1024/denden/internal/app"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/httpserver"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
)

const (
	// startLimit is generous, because the kernel can take seconds to open a
	// port while containers start and stop on the same machine.
	startLimit = time.Minute
	// stopLimit is longer than the server's own grace period.
	stopLimit = 15 * time.Second
)

// Secret is what the server's workers share, unless a test sets another. The clients
// here show it.
const Secret = "known to every test"

// client gives up on a server that accepts a request and never answers.
var client = &http.Client{Timeout: 5 * time.Second}

// Server is a running denden server.
type Server struct {
	// URL is the address of the server, without a trailing slash.
	URL string
	// Entrance is the address for people, which is URL unless a test sets another.
	Entrance string
	// Knowledge calls the server's KnowledgeService.
	Knowledge knowledgev1connect.KnowledgeServiceClient
	// Views calls the server's ViewService.
	Views viewv1connect.ViewServiceClient
	// Tasks calls the server's TaskService.
	Tasks taskv1connect.TaskServiceClient
	// Plans calls the server's PlanService.
	Plans planv1connect.PlanServiceClient
	// Logs holds everything the server has logged.
	Logs *Logs

	t      testing.TB
	cancel context.CancelFunc
	exited chan struct{}
	code   int // Set before exited closes.
}

// Start runs `denden serve` on a free local port and returns once it listens.
// It does not need a usable database; call WaitReady when the test does. The
// server stops when the test ends, and its logs are printed if the test failed.
// Settings are added to its environment.
func Start(t testing.TB, databaseURL string, settings ...map[string]string) *Server {
	t.Helper()
	// Not t.Context, which ends before cleanup can stop the server.
	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{Logs: &Logs{}, t: t, cancel: cancel, exited: make(chan struct{})}
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("server logs:\n%s", s.Logs)
		}
	})
	t.Cleanup(func() { s.Stop() })

	environment := map[string]string{
		config.WorkerSecret: Secret,
		config.DatabaseURL:  databaseURL,
		config.ListenAddr:   "127.0.0.1:0",
		config.LogAll:       "1",
	}
	for _, more := range settings {
		maps.Copy(environment, more)
	}
	go func() {
		defer close(s.exited)
		s.code = app.Run(ctx, []string{"serve"}, func(key string) string { return environment[key] }, s.Logs, s.Logs)
	}()

	doors := 1
	if environment[config.PeopleAddr] != "" {
		doors = 2
	}
	addresses := s.waitForAddresses(doors)
	s.URL, s.Entrance = "http://"+addresses[0], "http://"+addresses[doors-1]
	asWorker := authority.Show(environment[config.WorkerSecret])
	s.Knowledge = knowledgev1connect.NewKnowledgeServiceClient(http.DefaultClient, s.URL, asWorker)
	s.Views = viewv1connect.NewViewServiceClient(http.DefaultClient, s.URL, asWorker)
	s.Tasks = taskv1connect.NewTaskServiceClient(http.DefaultClient, s.URL, asWorker)
	s.Plans = planv1connect.NewPlanServiceClient(http.DefaultClient, s.URL, asWorker)
	return s
}

// WaitReady waits until the server says it can do useful work.
func (s *Server) WaitReady() {
	s.t.Helper()
	eventually.Within(s.t, startLimit, "the server to be ready", func() error {
		status, body, err := get(s.URL + httpserver.ReadyPath)
		if err == nil && status != http.StatusOK {
			err = fmt.Errorf("status %d: %s", status, body)
		}
		return err
	})
}

// Stop asks the server to stop, waits for it, and returns its exit code.
// Stopping again returns the same code.
func (s *Server) Stop() int {
	s.t.Helper()
	s.cancel()
	eventually.Within(s.t, stopLimit, "the server to stop", func() error {
		if !s.hasExited() {
			return errors.New("still running")
		}
		return nil
	})
	return s.code
}

func (s *Server) waitForAddresses(n int) (found []string) {
	s.t.Helper()
	eventually.Within(s.t, startLimit, "the server to listen", func() error {
		found = nil
		for _, record := range s.Logs.Find("listening", nil) {
			found = append(found, fmt.Sprint(record["addr"]))
		}
		if len(found) >= n {
			return nil
		}
		if s.hasExited() {
			s.t.Fatalf("server exited with code %d before listening", s.code)
		}
		return errors.New("no address logged")
	})
	return found
}

func (s *Server) hasExited() bool {
	select {
	case <-s.exited:
		return true
	default:
		return false
	}
}

// Get requests a URL and returns the status code and body of the answer.
func Get(t testing.TB, url string) (int, string) {
	t.Helper()
	status, body, err := get(url)
	if err != nil {
		t.Fatal(err)
	}
	return status, body
}

func get(url string) (int, string, error) {
	response, err := client.Get(url)
	if err != nil {
		return 0, "", err
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	return response.StatusCode, string(body), err
}
