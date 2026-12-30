//go:build integration

package app_test

import (
	"net/http"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	planv1 "github.com/davecarr1024/denden/gen/denden/plan/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/measure"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

// measured reads the measurements, which must be there.
func measured(t *testing.T, server *servertest.Server, want ...string) string {
	t.Helper()
	status, body := servertest.Get(t, server.URL+measure.Path)
	if status != 200 {
		t.Fatalf("status %d: %s", status, body)
	}
	for _, line := range want {
		if !strings.Contains(body, "\n"+line) {
			t.Errorf("no %s in\n%s", line, body)
		}
	}
	return body
}

func TestAServerTellsACollectorHowItDoes(t *testing.T) {
	t.Parallel()
	server := servertest.Start(t, dbtest.URL(dbtest.New(t)), env{config.RouteWrites: "1"})
	server.WaitReady()
	const at = 1_800_000_000
	inTime(t, server.Plans.ReportReading, &planv1.ReportReadingRequest{Reading: &planv1.Reading{
		Plan: "claude-plan", ReadAt: &timestamppb.Timestamp{Seconds: 1_700_000_000}, StopPercent: 80,
		Windows: []*planv1.Window{{Name: "weekly", UsedPercent: 72, ResetsAt: &timestamppb.Timestamp{Seconds: at}}, {Name: "made up", UsedPercent: 1},
			{Name: "made up as well", UsedPercent: 3}, {Name: "weekly", UsedPercent: 5}},
	}})
	inTime(t, server.Plans.ReportReading, &planv1.ReportReadingRequest{Reading: &planv1.Reading{
		Plan: "made-up-plan", ReadAt: &timestamppb.Timestamp{Seconds: 1_700_000_000}, StopPercent: 80, Windows: []*planv1.Window{{Name: "weekly"}},
	}})
	for _, job := range []string{"private-words", "second", "third"} {
		inTime(t, server.Tasks.Submit, tt.Look(job).Request(job, nil))
	}
	offer := func(names ...string) *taskv1.ClaimRequest {
		claim := &taskv1.ClaimRequest{Worker: "a-worker"}
		for _, name := range names {
			claim.Offers = append(claim.Offers, &taskv1.Offer{Contract: name, ContractVersion: 1, Implementation: "eyes", ImplementationVersion: "1"})
		}
		return claim
	}
	inTime(t, server.Tasks.Claim, offer(look.Name))
	inTime(t, server.Tasks.Claim, offer(develop.WriteChange.Name))
	// A contract that the server doesn't know, as from a newer worker.
	inTime(t, server.Tasks.Claim, &taskv1.ClaimRequest{Worker: "a-worker", Registrations: offer("made.up").Offers})
	registered := &taskv1.ClaimRequest{Worker: "a-worker", Registrations: offer(develop.WriteChange.Name).Offers}
	registered.Registrations[0].Implementation, registered.Registrations[0].Quota = "claude-code/made-up", "claude-plan"
	writer := taskv1connect.NewTaskServiceClient(http.DefaultClient, server.URL, authority.Show(authority.SecretOf("writer", servertest.Secret)))
	inTime(t, writer.Claim, registered)
	if _, err := server.Tasks.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: "nowhere"})); err == nil {
		t.Error("a task that is not there was found")
	}
	servertest.Get(t, server.URL+"/overview?a=private-words")
	servertest.Get(t, server.URL+"/private-words")

	body := measured(t, server,
		`den_tasks{contract="`+look.Name+`",doing="running"} 1`,
		`den_tasks{contract="`+look.Name+`",doing="waiting"} 2`,
		`den_plan_used_ratio{plan="claude-plan",window="weekly"} 0.72`,
		`den_plan_used_ratio{plan="claude-plan",window="other"} 0.03`,
		`den_plan_resets_timestamp_seconds{plan="claude-plan",window="weekly"} 1.8e+09`,
		`den_plan_read_timestamp_seconds{plan="claude-plan"} 1.7e+09`,
		`den_plan_stop_ratio{plan="claude-plan"} 0.8`,
		`den_worker_claims_total{got="true",kind="any"} 1`,
		`den_worker_claims_total{got="false",kind="writer"} 1`,
		`den_offer_seen_timestamp_seconds{contract="`+develop.WriteChange.Name+`",plan="claude-plan"} `,
		`den_http_request_duration_seconds_count{code="200",route="GET /overview"} 1`,
		`den_call_duration_seconds_count{call="/denden.task.v1.TaskService/Submit",code="ok"} 3`,
		`den_call_duration_seconds_count{call="/denden.task.v1.TaskService/Get",code="not_found"} 1`,
		`den_read_success{source="database"} 1`,
		`den_database_size_bytes `,
		`den_database_connections_max{pool="knowledge"} `,
		`den_build_info{commit="unknown"} 1`,
		`go_goroutines `, `process_resident_memory_bytes `,
	)
	for _, private := range []string{"private-words", "a-worker", "made"} {
		if strings.Contains(body, private) {
			t.Errorf("%q is in the measurements", private)
		}
	}
}

func TestACollectorHearsWhichPartCannotBeRead(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	server := servertest.Start(t, dbtest.URL(pool), env{config.HumanContracts: ""})
	server.WaitReady()
	if _, err := pool.Exec(t.Context(), "ALTER TABLE tasks RENAME TO gone; ALTER TABLE implementations RENAME TO gone_too"); err != nil {
		t.Fatal(err)
	}
	measured(t, server, `den_read_success{source="tasks"} 0`, `den_read_success{source="offers"} 0`, `den_read_success{source="plans"} 1`)
	server.Logs.Wait(t, "measures: a source could not be read", servertest.Fields{"source": "tasks"})
}
