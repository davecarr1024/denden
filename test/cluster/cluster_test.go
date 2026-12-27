//go:build cluster

// Package cluster_test proves the platform with real containers: it kills,
// stops, and restarts them, and checks that nothing is lost.
package cluster_test

import (
	"testing"

	"connectrpc.com/connect"

	platformv1 "github.com/davecarr1024/denden/gen/denden/platform/v1"
	"github.com/davecarr1024/denden/internal/testkit/cluster"
)

func TestServers(t *testing.T) {
	t.Parallel()
	shared := cluster.Start(t, cluster.Servers(2))

	t.Run("a note survives a crash of the server that stored it", func(t *testing.T) {
		c := shared.For(t)
		put(t, c.Server(1), "crash", "still here")

		c.Server(1).Kill()
		c.Server(1).Start()
		c.Server(1).WaitReady()

		expect(t, c.Server(1), "crash", "still here")
	})

	t.Run("two servers share notes, and one serves without the other", func(t *testing.T) {
		c := shared.For(t)
		put(t, c.Server(1), "shared", "from server 1")
		expect(t, c.Server(2), "shared", "from server 1")

		c.Server(1).Kill()

		expect(t, c.Server(2), "shared", "from server 1")
		put(t, c.Server(2), "shared", "from server 2")
		expect(t, c.Server(2), "shared", "from server 2")
	})

	t.Run("a server asked to stop exits with code 0", func(t *testing.T) {
		c := shared.For(t)

		code := c.Server(1).Stop()

		if code != 0 {
			t.Errorf("exit code is %d, want 0", code)
		}
	})

	t.Run("migrating again while servers run is harmless", func(t *testing.T) {
		c := shared.For(t)
		put(t, c.Server(1), "migrated", "still here")

		c.Migrate()

		c.WaitReady()
		expect(t, c.Server(1), "migrated", "still here")
		expect(t, c.Server(2), "migrated", "still here")
	})
}

func TestNotesSurviveReplacingEveryContainer(t *testing.T) {
	t.Parallel()
	c := cluster.Start(t)
	put(t, c.Server(1), "replaced", "still here")

	c.Replace()

	expect(t, c.Server(1), "replaced", "still here")
}

func TestServersOutliveADatabaseCrash(t *testing.T) {
	t.Parallel()
	c := cluster.Start(t, cluster.Servers(2))
	put(t, c.Server(1), "database", "still here")
	started1, started2 := c.Server(1).StartedAt(), c.Server(2).StartedAt()

	c.Database().Kill()
	c.WaitNotReady()
	c.Database().Start()
	c.WaitReady()

	expect(t, c.Server(1), "database", "still here")
	expect(t, c.Server(2), "database", "still here")
	if !c.Server(1).StartedAt().Equal(started1) || !c.Server(2).StartedAt().Equal(started2) {
		t.Error("a server was restarted, but should have recovered by itself")
	}
}

func put(t *testing.T, server *cluster.Server, key, text string) {
	t.Helper()
	_, err := server.Notes().PutNote(t.Context(), connect.NewRequest(&platformv1.PutNoteRequest{
		Note: &platformv1.Note{Key: key, Text: text},
	}))
	if err != nil {
		t.Fatalf("put note %q: %v", key, err)
	}
}

func expect(t *testing.T, server *cluster.Server, key, want string) {
	t.Helper()
	response, err := server.Notes().GetNote(t.Context(), connect.NewRequest(&platformv1.GetNoteRequest{Key: key}))
	if err != nil {
		t.Fatalf("get note %q: %v", key, err)
	}
	if got := response.Msg.GetNote().GetText(); got != want {
		t.Errorf("note %q is %q, want %q", key, got, want)
	}
}
