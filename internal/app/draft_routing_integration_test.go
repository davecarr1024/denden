//go:build integration

package app_test

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/codex"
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
	if a := claim.Task.Attempts[0]; a.Quota != "claude-plan" || a.ReservedMicrodollars != 2_000_000 {
		t.Errorf("draft attempt = %v, want $2 reserved on Claude's plan", a)
	}
}

func TestCodexFinishesTheDraftThatClaudeCouldNotTake(t *testing.T) {
	scriptQuotaHandoff(t, `{"title":"Ring","gain":"Hear decisions.","reason":"Wait less.","drawback":"Noise.","risk":"low","by_hand":"","reply":"","stages":[],"steps":[{"title":"Ring","text":"Notify me.","may_change":[]}],"sources":[]}`)
	server := servertest.Start(t, dbtest.URL(dbtest.New(t)), env{config.RouteWrites: "1"})
	server.WaitReady()
	worker(t, env{config.ServerURL: server.URL, config.Write: "claude", config.ClaudeQuota: "claude-plan", config.ClaudeBudget: "4"})
	project := &proposalv1.Project{Repository: &changev1.Repository{Name: "owner/project", Commit: strings.Repeat("a", 40)}}
	submit(t, server, "draft", tt.Any(propose.DraftProposal.Name, &proposalv1.DraftProposalRequest{Project: project, Wish: "Notify me."}).Cap(2_000_000))
	eventually.Within(t, limit, "Claude's quota refusal on the draft", func() error {
		a := inTime(t, server.Tasks.Get, &taskv1.GetRequest{Id: "draft"}).Task.Attempts
		if len(a) == 1 && a[0].QuotaLimited && a[0].PlanRetryAt != nil {
			return nil
		}
		return fmt.Errorf("draft attempts: %v", a)
	})

	worker(t, env{config.ServerURL: server.URL, config.Review: "codex"})
	done := waitFor(t, server, "draft", tt.Succeeded)
	if a := done.Attempts; len(a) != 2 || a[0].Quota != "claude-plan" || a[1].Quota != codex.PlanName {
		t.Fatalf("draft attempts = %v, want Claude followed by Codex", a)
	}
	p := &proposalv1.Proposal{}
	if err := done.Outcome.GetValue().UnmarshalTo(p); err != nil || p.Title != "Ring" {
		t.Errorf("draft returned %v, %v; want Codex's proposal", p, err)
	}
}
