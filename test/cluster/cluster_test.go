//go:build cluster

// Package cluster_test proves the platform with real containers: it kills,
// stops, and restarts them, and checks that nothing is lost.
package cluster_test

import (
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	driftv1 "github.com/davecarr1024/denden/gen/denden/drift/v1"
	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	viewv1 "github.com/davecarr1024/denden/gen/denden/view/v1"
	"github.com/davecarr1024/denden/internal/testkit/cluster"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/knowledgetest"
)

func TestServers(t *testing.T) {
	t.Parallel()
	shared := cluster.Start(t, cluster.Servers(2))

	t.Run("an item survives a crash of the server that stored it", func(t *testing.T) {
		c := shared.For(t)
		create(t, c.Server(1), "crash", "still here")

		c.Server(1).Kill()
		c.Server(1).Start()
		c.Server(1).WaitReady()

		expect(t, c.Server(1), "crash", "still here")
	})

	t.Run("two servers share knowledge, and one serves without the other", func(t *testing.T) {
		c := shared.For(t)
		create(t, c.Server(1), "shared", "from server 1")
		expect(t, c.Server(2), "shared", "from server 1")

		c.Server(1).Kill()

		expect(t, c.Server(2), "shared", "from server 1")
		at(t, c.Server(2)).Put(knowledgetest.Request("shared", 1, "from server 2"))
		expect(t, c.Server(2), "shared", "from server 2")
	})

	t.Run("a view stored through one server is found through another", func(t *testing.T) {
		c := shared.For(t)
		name := "denden.drift.v1.DriftService.ExtractClaims"
		input := pack(t, &driftv1.ExtractClaimsRequest{Projects: []string{"dave/planes"}})
		stored, err := c.Server(1).Views().PutView(t.Context(), connect.NewRequest(&viewv1.PutViewRequest{
			Contract: name, ContractVersion: 1, Input: input, Value: pack(t, &driftv1.Claims{}),
			Producer: &viewv1.Producer{Implementation: "test", Version: "v1"},
		}))
		if err != nil {
			t.Fatal(err)
		}

		found, err := c.Server(2).Views().FindView(t.Context(), connect.NewRequest(&viewv1.FindViewRequest{
			Contract: name, ContractVersion: 1, Input: input,
		}))

		if err != nil {
			t.Fatal(err)
		}
		if found.Msg.Finding != viewv1.Finding_FINDING_REUSABLE || !proto.Equal(found.Msg.View, stored.Msg.View) {
			t.Errorf("found {%v}, want {%v}", found.Msg, stored.Msg.View)
		}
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
		create(t, c.Server(1), "migrated", "still here")

		c.Migrate()

		c.WaitReady()
		expect(t, c.Server(1), "migrated", "still here")
		expect(t, c.Server(2), "migrated", "still here")
	})
}

func TestKnowledgeSurvivesReplacingEveryContainer(t *testing.T) {
	t.Parallel()
	c := cluster.Start(t)
	create(t, c.Server(1), "replaced", "still here")

	c.Replace()

	expect(t, c.Server(1), "replaced", "still here")
}

func TestServersOutliveADatabaseCrash(t *testing.T) {
	t.Parallel()
	c := cluster.Start(t, cluster.Servers(2))
	create(t, c.Server(1), "database", "still here")
	started1, started2 := c.Server(1).StartedAt(), c.Server(2).StartedAt()

	c.Database().Kill()
	c.WaitNotReady()
	c.Database().Start()
	c.WaitReady()
	// Ready says nothing of Knowledge, which has database connections of its own.
	// Its first calls may still find those that broke, and say to try again. So this
	// asks for the item itself until it comes, and accepts no other error.
	for i := range 2 {
		eventually.Within(t, 30*time.Second, "the item to be read again", func() error {
			got, err := c.Server(i+1).Knowledge().GetVersion(t.Context(), connect.NewRequest(&knowledgev1.GetVersionRequest{Item: "database"}))
			if err != nil {
				if connect.CodeOf(err) != connect.CodeUnavailable {
					t.Fatal(err)
				}
				return err
			}
			if want := knowledgetest.Text("still here"); !proto.Equal(got.Msg.Version.Value, want) {
				t.Errorf("server %d holds %v, want %v", i+1, got.Msg.Version.Value, want)
			}
			return nil
		})
	}

	if !c.Server(1).StartedAt().Equal(started1) || !c.Server(2).StartedAt().Equal(started2) {
		t.Error("a server was restarted, but should have recovered by itself")
	}
}

func pack(t *testing.T, message proto.Message) *anypb.Any {
	t.Helper()
	packed, err := anypb.New(message)
	if err != nil {
		t.Fatal(err)
	}
	return packed
}

// at returns the knowledge that a server serves at its current address.
func at(t *testing.T, server *cluster.Server) knowledgetest.Store {
	t.Helper()
	return knowledgetest.In(t, server.Knowledge())
}

func create(t *testing.T, server *cluster.Server, item, text string) {
	t.Helper()
	at(t, server).Put(knowledgetest.Request(item, 0, text))
}

func expect(t *testing.T, server *cluster.Server, item, want string) {
	t.Helper()
	at(t, server).Expect(item, knowledgetest.Latest, want)
}
