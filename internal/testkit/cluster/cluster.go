// Package cluster runs Denden in real containers for tests: PostgreSQL and any
// number of servers and workers, each of which a test can kill, stop, and start again.
//
// Every cluster is its own Docker Compose project, so tests can run in
// parallel. The containers write coverage data to DENDEN_COVER_DIR if it is
// set. Go writes that data only when a process exits cleanly, so code reached
// only in containers that a test kills is not counted.
package cluster

import (
	"crypto/rand"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

const (
	commandLimit = time.Minute
	startLimit   = 2 * time.Minute
	readyLimit   = 30 * time.Second

	// logLines bounds the log of each container shown after a failure.
	logLines = "200"
)

// slots bounds how many clusters run at once, to fit in a laptop's memory.
var slots = make(chan struct{}, 2)

// projectPrefix starts the name of every cluster of this test run. A script
// that sets DENDEN_TEST_RUN can remove what an interrupted run left behind,
// without touching the clusters of another run.
func projectPrefix() string {
	return "denden-test-" + os.Getenv("DENDEN_TEST_RUN") + "-"
}

// Option changes how a cluster is started.
type Option func(*options)

type options struct{ servers, workers int }

// Servers sets how many copies of the server run. The default is one.
func Servers(n int) Option {
	return func(o *options) { o.servers = n }
}

// Workers sets how many workers run. They do what clusterwork says. The default
// is none.
func Workers(n int) Option {
	return func(o *options) { o.workers = n }
}

// Cluster is a running set of containers, bound to the test that uses it.
type Cluster struct {
	t        testing.TB
	compose  compose
	size     options
	servers  []string // container IDs
	workers  []string // container IDs
	database string   // container ID
}

// Start runs a new cluster with an up-to-date schema and waits until all of it
// is healthy. The cluster is removed when the test ends.
func Start(t testing.TB, opts ...Option) *Cluster {
	t.Helper()
	o := options{servers: 1}
	for _, opt := range opts {
		opt(&o)
	}

	if err := buildOnce(); err != nil {
		t.Fatal(err)
	}
	coverDir, err := coverDir(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	slots <- struct{}{}
	t.Cleanup(func() { <-slots })

	c := &Cluster{t: t, size: o, compose: compose{
		project:  projectPrefix() + strings.ToLower(rand.Text()[:8]),
		coverDir: coverDir,
	}}
	// Registered first, because a failed start can leave containers behind.
	t.Cleanup(c.remove)
	c.up()
	return c
}

func (c *Cluster) up() {
	c.t.Helper()
	c.must(c.compose.run(startLimit, "up", "--detach", "--no-build", "--wait",
		"--scale", fmt.Sprintf("server=%d", c.size.servers), "--scale", fmt.Sprintf("worker=%d", c.size.workers)))
	c.servers, c.workers = nil, nil
	for i := range c.size.servers {
		c.servers = append(c.servers, c.containerID("server", i+1))
	}
	for i := range c.size.workers {
		c.workers = append(c.workers, c.containerID("worker", i+1))
	}
	c.database = c.containerID("postgres", 1)
}

// Replace removes every container and starts new ones, as `make down` and
// `make up` do. Only what is in the database's volume survives.
func (c *Cluster) Replace() {
	c.t.Helper()
	c.must(c.compose.run(commandLimit, "down"))
	c.up()
}

// For lends the cluster to a subtest. It first repairs whatever an earlier
// subtest left stopped, so that subtests do not depend on each other.
func (c *Cluster) For(t testing.TB) *Cluster {
	t.Helper()
	lent := *c
	lent.t = t
	lent.Database().Start()
	for i := range lent.servers {
		lent.Server(i + 1).Start()
	}
	lent.WaitReady()
	for i := range lent.workers {
		lent.Worker(i + 1).Start()
	}
	return &lent
}

// Server returns one server, counting from 1.
func (c *Cluster) Server(n int) *Server {
	c.t.Helper()
	if n < 1 || n > len(c.servers) {
		c.t.Fatalf("there is no server %d: the cluster has %d", n, len(c.servers))
	}
	return &Server{Container{t: c.t, id: c.servers[n-1], name: fmt.Sprintf("server %d", n)}}
}

// Worker returns one worker, counting from 1.
func (c *Cluster) Worker(n int) *Container {
	c.t.Helper()
	if n < 1 || n > len(c.workers) {
		c.t.Fatalf("there is no worker %d: the cluster has %d", n, len(c.workers))
	}
	return &Container{t: c.t, id: c.workers[n-1], name: fmt.Sprintf("worker %d", n)}
}

// WorkerNamed returns the worker that calls itself by a name. Workers use the
// name of their host, which is the start of the container's ID.
func (c *Cluster) WorkerNamed(name string) *Container {
	c.t.Helper()
	for i, id := range c.workers {
		if name != "" && strings.HasPrefix(id, name) {
			return c.Worker(i + 1)
		}
	}
	c.t.Fatalf("no worker is named %q", name)
	return nil
}

// Database returns the PostgreSQL container.
func (c *Cluster) Database() *Container {
	return &Container{t: c.t, id: c.database, name: "database"}
}

// Migrate runs the migration step again and expects it to succeed.
func (c *Cluster) Migrate() {
	c.t.Helper()
	c.must(c.compose.run(commandLimit, "run", "--rm", "--no-deps", "-T", "migrate"))
}

// WaitReady waits until every server says it is ready.
func (c *Cluster) WaitReady() {
	c.t.Helper()
	for i := range c.servers {
		c.Server(i + 1).WaitReady()
	}
}

// WaitNotReady waits until every server says it is not ready.
func (c *Cluster) WaitNotReady() {
	c.t.Helper()
	for i := range c.servers {
		c.Server(i + 1).WaitNotReady()
	}
}

func (c *Cluster) containerID(service string, number int) string {
	c.t.Helper()
	id := c.must(docker("ps", "--all", "--quiet", "--no-trunc",
		"--filter", "label=com.docker.compose.project="+c.compose.project,
		"--filter", "label=com.docker.compose.service="+service,
		"--filter", fmt.Sprintf("label=com.docker.compose.container-number=%d", number)))
	if len(strings.Fields(id)) != 1 {
		c.t.Fatalf("found containers %q for %s %d, want exactly one", id, service, number)
	}
	return id
}

// remove stops the servers cleanly, which makes them write their coverage, and
// then deletes everything this cluster created.
func (c *Cluster) remove() {
	if c.t.Failed() {
		logs, err := c.compose.run(commandLimit, "logs", "--no-color", "--timestamps", "--tail", logLines)
		if err != nil {
			logs = err.Error()
		}
		c.t.Logf("container logs, up to %s lines each:\n%s", logLines, logs)
	}
	for _, args := range [][]string{
		{"stop"},
		{"down", "--volumes", "--remove-orphans"},
	} {
		if _, err := c.compose.run(commandLimit, args...); err != nil {
			c.t.Errorf("remove cluster: %v", err)
		}
	}
}

func (c *Cluster) must(out string, err error) string {
	c.t.Helper()
	if err != nil {
		c.t.Fatal(err)
	}
	return out
}
