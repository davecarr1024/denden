package cluster

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/gen/denden/view/v1/viewv1connect"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/httpserver"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
)

// client's timeout is longer than the 2s a server may take to decide that its
// database is gone.
var client = &http.Client{Timeout: 5 * time.Second}

// asWorker shows the secret that compose.yaml gives to every copy for development.
var asWorker = authority.Show(config.DevelopmentSecret)

// Container is one container that a test can kill, stop, and start.
type Container struct {
	t    testing.TB
	id   string
	name string
}

// Kill ends the process at once with SIGKILL, as a crash would.
func (c *Container) Kill() {
	c.t.Helper()
	c.docker("kill", "--signal", "KILL", c.id)
	// Docker returns before the process is gone, and starting a container that
	// still runs does nothing.
	eventually.Within(c.t, commandLimit, c.name+" to be dead", func() error {
		state, err := c.inspect()
		if err == nil && state.Running {
			err = errors.New("it is still running")
		}
		return err
	})
}

// Stop asks the process to exit, waits until it has, and returns its exit
// code. Docker kills a process that outlasts its grace period, which gives 137.
func (c *Container) Stop() int {
	c.t.Helper()
	c.docker("stop", c.id)
	return c.state().ExitCode
}

// Start runs the container again. It does nothing if it is already running.
func (c *Container) Start() {
	c.t.Helper()
	c.docker("start", c.id)
}

// StartedAt returns when the current process started. It changes only when the
// container is restarted.
func (c *Container) StartedAt() time.Time {
	c.t.Helper()
	return c.state().StartedAt
}

// Pause freezes the process without telling it, as a suspended machine would.
// The container must be resumed before the test ends.
func (c *Container) Pause() {
	c.t.Helper()
	c.docker("pause", c.id)
}

// Resume continues a paused process, which does not know that time has passed.
func (c *Container) Resume() {
	c.t.Helper()
	c.docker("unpause", c.id)
}

// WaitForLog waits until the container has written one of some texts.
func (c *Container) WaitForLog(texts ...string) {
	c.t.Helper()
	eventually.Within(c.t, readyLimit, c.name+" to log "+strings.Join(texts, " or "), func() error {
		logs, err := docker("logs", c.id)
		if err == nil && !slices.ContainsFunc(texts, func(text string) bool { return strings.Contains(logs, text) }) {
			err = errors.New("it has not")
		}
		return err
	})
}

func (c *Container) docker(args ...string) {
	c.t.Helper()
	if _, err := docker(args...); err != nil {
		c.t.Fatal(err)
	}
}

type state struct {
	Running   bool
	ExitCode  int
	StartedAt time.Time
}

func (c *Container) state() state {
	c.t.Helper()
	s, err := c.inspect()
	if err != nil {
		c.t.Fatal(err)
	}
	return s
}

func (c *Container) inspect() (state, error) {
	var s state
	out, err := docker("inspect", "--format", "{{json .State}}", c.id)
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal([]byte(out), &s); err != nil {
		return s, fmt.Errorf("read the state of %s: %w", c.name, err)
	}
	return s, nil
}

// Server is one copy of the Denden server.
type Server struct{ Container }

// Knowledge returns a client for the server's KnowledgeService. Get a new one
// after a restart, because the address changes.
func (s *Server) Knowledge() knowledgev1connect.KnowledgeServiceClient {
	s.t.Helper()
	return knowledgev1connect.NewKnowledgeServiceClient(client, s.mustURL(), asWorker)
}

// Views returns a client for the server's ViewService. Get a new one after a
// restart, because the address changes.
func (s *Server) Views() viewv1connect.ViewServiceClient {
	s.t.Helper()
	return viewv1connect.NewViewServiceClient(client, s.mustURL(), asWorker)
}

// Tasks returns a client for the server's TaskService. Get a new one after a
// restart, because the address changes.
func (s *Server) Tasks() taskv1connect.TaskServiceClient {
	s.t.Helper()
	return taskv1connect.NewTaskServiceClient(client, s.mustURL(), asWorker)
}

// WaitReady waits until the server says it is ready.
func (s *Server) WaitReady() {
	s.t.Helper()
	s.waitForReadiness("ready", http.StatusOK)
}

// WaitNotReady waits until the server says it is not ready. A server that does
// not answer at all does not count.
func (s *Server) WaitNotReady() {
	s.t.Helper()
	s.waitForReadiness("running but not ready", http.StatusServiceUnavailable)
}

func (s *Server) waitForReadiness(want string, status int) {
	s.t.Helper()
	eventually.Within(s.t, readyLimit, s.name+" to be "+want, func() error {
		url, err := s.url()
		if err != nil {
			return err
		}
		return expectStatus(url+httpserver.ReadyPath, status)
	})
}

func (s *Server) mustURL() string {
	s.t.Helper()
	url, err := s.url()
	if err != nil {
		s.t.Fatal(err)
	}
	return url
}

// url looks up the server's address, which changes whenever it restarts.
func (s *Server) url() (string, error) {
	addr, err := docker("port", s.id, "8080/tcp")
	if err != nil {
		return "", fmt.Errorf("find the address of %s: %w", s.name, err)
	}
	return "http://" + addr, nil
}

func expectStatus(url string, want int) error {
	response, err := client.Get(url)
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return err
	}
	if response.StatusCode != want {
		return fmt.Errorf("GET %s returned %s: %s", url, response.Status, strings.TrimSpace(string(body)))
	}
	return nil
}
