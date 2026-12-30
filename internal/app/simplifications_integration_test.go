//go:build integration

package app_test

import (
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/durationpb"

	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/codex"
	"github.com/davecarr1024/denden/internal/config"
	reviews "github.com/davecarr1024/denden/internal/review"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

func search(id string, server *servertest.Server, t *testing.T) {
	t.Helper()
	submit(t, server, id, tt.Any(reviews.FindSimplifications.Name, &reviewv1.FindSimplificationsRequest{}).Cap(3_000_000))
}

func searcher(plan string) *taskv1.ClaimRequest {
	return &taskv1.ClaimRequest{Worker: plan, Offers: []*taskv1.Offer{{
		Contract: reviews.FindSimplifications.Name, ContractVersion: reviews.FindSimplifications.Version,
		Implementation: plan + "/model", ImplementationVersion: "1", Quota: plan, MaxMicrodollars: 500_000,
	}}}
}

// Codex's week is short, so a Claude that only writes something else is no reason to use it.
func TestCodexSearchesForSimplificationsOnlyWhileClaudeIsUsedUp(t *testing.T) {
	t.Parallel()
	server := servertest.Start(t, dbtest.URL(dbtest.New(t)), env{config.RouteWrites: "1"})
	server.WaitReady()
	claims := func(plan, want string) *taskv1.ClaimResponse {
		t.Helper()
		got := inTime(t, server.Tasks.Claim, searcher(plan))
		if got.Lease.GetTask() != want {
			t.Fatalf("%s claimed %q, want %q", plan, got.Lease.GetTask(), want)
		}
		return got
	}
	search("one", server, t)
	claims(codex.PlanName, "") // Claude has not been there yet.
	claims("claude-plan", "one")
	search("two", server, t)
	claims(codex.PlanName, "") // Claude is busy.
	second := claims("claude-plan", "two")
	inTime(t, server.Tasks.Finish, &taskv1.FinishRequest{Lease: second.Lease, Result: &taskv1.FinishRequest_Postpone{
		Postpone: &taskv1.Postponement{WaitingFor: "the next window", Delay: durationpb.New(time.Hour), QuotaLimited: true},
	}})
	claims("claude-plan", "")
	attempts := claims(codex.PlanName, "two").Task.Attempts
	if len(attempts) != 2 || attempts[0].StandsInFor != "" || attempts[1].StandsInFor != "claude-plan" {
		t.Errorf("attempts = %v, want Codex in Claude's place", attempts)
	}
}

func TestWhoeverReviewsAlsoSearchesForSimplificationsWithoutRouting(t *testing.T) {
	t.Parallel()
	server := servertest.Start(t, dbtest.URL(dbtest.New(t)), env{config.RouteWrites: "0"})
	server.WaitReady()
	search("one", server, t)
	if got := inTime(t, server.Tasks.Claim, searcher(codex.PlanName)); got.Lease.GetTask() != "one" {
		t.Fatalf("Codex claimed %q, want the search", got.Lease.GetTask())
	}
}
