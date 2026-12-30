//go:build integration

package app_test

import (
	"net/http/httptest"
	"testing"

	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

func TestClaudeCanClaimADraftUnderTheProposalCap(t *testing.T) {
	t.Parallel()
	capture := captureOffers{claims: make(chan *taskv1.ClaimRequest, 1)}
	_, handler := taskv1connect.NewTaskServiceHandler(capture)
	polls := httptest.NewServer(handler)
	t.Cleanup(polls.Close)
	worker(t, env{config.ServerURL: polls.URL, config.Write: "claude", config.ClaudeQuota: "claude-plan", config.ClaudeBudget: "4"})
	poll := eventually.Receive(t, limit, "Claude's registrations", capture.claims)

	server := servertest.Start(t, dbtest.URL(dbtest.New(t)), env{config.RouteWrites: "1"})
	server.WaitReady()
	submit(t, server, "draft", tt.Any(propose.DraftProposal.Name, &proposalv1.DraftProposalRequest{}).Cap(2_000_000))
	claim := inTime(t, server.Tasks.Claim, &taskv1.ClaimRequest{Worker: poll.Worker, Registrations: poll.Registrations})
	if claim.Lease.GetTask() != "draft" {
		t.Fatalf("Claude's registrations did not claim the draft: %v", poll.Registrations)
	}
	if a := claim.Task.Attempts[0]; a.Quota != "claude-plan" || a.ReservedMicrodollars != 1_000_000 {
		t.Errorf("draft attempt = %v, want $1 reserved on Claude's plan", a)
	}
}
