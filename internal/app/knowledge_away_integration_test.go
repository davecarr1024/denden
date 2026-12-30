//go:build integration

package app_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5/pgxpool"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	testingv1 "github.com/davecarr1024/denden/gen/denden/testing/v1"
	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/httpserver"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

// patience is how long a call may take while Knowledge is away. It is far more than
// any needs, and less than a call that waits for Knowledge would take.
const patience = 5 * time.Second

// Work goes on without Knowledge, and a person can see it, answer, and stop it.
func TestWorkGoesOnWhileKnowledgeIsAway(t *testing.T) {
	t.Parallel()
	for name, sendAway := range map[string]func(*testing.T, *pgxpool.Pool, *servertest.Server){
		"it fails": removeKnowledge,
		"it hangs": holdKnowledge,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pool := dbtest.New(t)
			server := servertest.Start(t, dbtest.URL(pool), env{config.HumanContracts: review})
			server.WaitReady()
			sendAway(t, pool, server)

			offer := &taskv1.Offer{Contract: look.Name, ContractVersion: look.Version, Implementation: "eyes", ImplementationVersion: "1"}
			seen := &taskv1.FinishRequest{Result: &taskv1.FinishRequest_Value{Value: tt.Pack(&testingv1.Note{Text: "seen"})}}
			for _, job := range []string{"finished", "stopped"} {
				inTime(t, server.Tasks.Submit, tt.Look(job).Request(job, nil))
				claimed := inTime(t, server.Tasks.Claim, &taskv1.ClaimRequest{Worker: "worker", Offers: []*taskv1.Offer{offer}})
				inTime(t, server.Tasks.Renew, &taskv1.RenewRequest{Lease: claimed.Lease})
				if job == "finished" {
					seen.Lease = claimed.Lease
					inTime(t, server.Tasks.Finish, seen)
				}
			}
			inTime(t, server.Tasks.Cancel, &taskv1.CancelRequest{Id: "stopped", Reason: "enough"})
			inTime(t, server.Tasks.Submit, tt.Review("draft").Request("question", nil))

			// open returns what a page says.
			open := func(path string) string {
				t.Helper()
				ctx, cancel := context.WithTimeout(t.Context(), patience)
				defer cancel()
				request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+path, nil)
				if err != nil {
					t.Fatal(err)
				}
				response, err := http.DefaultClient.Do(request)
				if err != nil {
					t.Fatalf("%s does not open: %v", path, err)
				}
				defer func() { _ = response.Body.Close() }()
				body, err := io.ReadAll(response.Body)
				if err != nil || response.StatusCode != http.StatusOK {
					t.Errorf("%s = %s, %v, want it to open", path, response.Status, err)
				}
				return string(body)
			}
			for _, path := range []string{httpserver.ReadyPath, "/", "/overview", "/world", "/changes", "/tasks", "/execution", "/views"} {
				open(path)
			}
			if body := open("/for-you"); !strings.Contains(body, "question") {
				t.Errorf("the page does not say what waits for a person:\n%s", body)
			}
			inTime(t, server.Tasks.Answer, &taskv1.AnswerRequest{
				Id: "question", By: "ann", ContractVersion: 1, Value: tt.Pack(tt.Yes),
			})
			if body := open("/task?id=question"); !strings.Contains(body, "approved") {
				t.Errorf("the page does not show the answer:\n%s", body)
			}
			waitFor(t, server, "finished", tt.Succeeded)
			waitFor(t, server, "stopped", tt.Cancelled)
		})
	}
}

// inTime makes a call that must succeed soon.
func inTime[In, Out any](t *testing.T, call func(context.Context, *connect.Request[In]) (*connect.Response[Out], error), in *In) *Out {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), patience)
	defer cancel()
	response, err := call(ctx, connect.NewRequest(in))
	if err != nil {
		t.Fatalf("%T: %v", in, err)
	}
	return response.Msg
}

// removeKnowledge takes away the tables of Knowledge, so that all it does fails.
func removeKnowledge(t *testing.T, pool *pgxpool.Pool, server *servertest.Server) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), "ALTER TABLE versions RENAME TO versions_away; ALTER TABLE links RENAME TO links_away"); err != nil {
		t.Fatal(err)
	}
	if _, err := server.Knowledge.ListItems(t.Context(), connect.NewRequest(&knowledgev1.ListItemsRequest{})); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("Knowledge answers %v, want that it is unavailable", err)
	}
}

// holdKnowledge locks the tables of Knowledge, and sends it more calls than the
// server has connections. None of them is answered.
func holdKnowledge(t *testing.T, pool *pgxpool.Pool, server *servertest.Server) {
	t.Helper()
	tx := dbtest.Begin(t, pool)
	for _, sql := range []string{"SET LOCAL idle_in_transaction_session_timeout = 0", "LOCK TABLE versions, links"} {
		if _, err := tx.Exec(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	calls := int(pool.Config().MaxConns) + 1
	ctx, cancel := context.WithCancel(t.Context())
	var asking sync.WaitGroup
	t.Cleanup(asking.Wait)
	t.Cleanup(cancel)
	for range calls {
		asking.Go(func() {
			_, _ = server.Knowledge.ListItems(ctx, connect.NewRequest(&knowledgev1.ListItemsRequest{}))
		})
	}
	eventually.Within(t, limit, "the calls to use up the connections", func() error {
		var waiting int
		err := pool.QueryRow(t.Context(), `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting)
		if err == nil && waiting < calls-1 {
			err = errors.New("some are still free")
		}
		return err
	})
}
