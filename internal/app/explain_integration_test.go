//go:build integration

package app_test

import (
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/durationpb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/codex"
	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/judge"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

// A question for the owner must not wait until a plan starts anew that is used up.
func TestTheOtherPlanExplainsAChangeWhenOneIsUsedUp(t *testing.T) {
	t.Parallel()
	server := servertest.Start(t, dbtest.URL(dbtest.New(t)), env{config.RouteWrites: "1"})
	server.WaitReady()
	claims := func(plan, want string) *taskv1.ClaimResponse {
		t.Helper()
		got := inTime(t, server.Tasks.Claim, &taskv1.ClaimRequest{Worker: plan, Registrations: []*taskv1.Offer{{
			Contract: judge.ExplainChange.Name, ContractVersion: judge.ExplainChange.Version,
			Implementation: plan + "/model", ImplementationVersion: "1", Quota: plan, MaxMicrodollars: 500_000,
		}}})
		if got.Lease.GetTask() != want {
			t.Fatalf("%s claimed %q, want %q", plan, got.Lease.GetTask(), want)
		}
		return got
	}
	submit(t, server, "one", tt.Any(judge.ExplainChange.Name, &changev1.ExplainChangeRequest{}).Cap(3_000_000))

	first := claims(codex.PlanName, "one")
	inTime(t, server.Tasks.Finish, &taskv1.FinishRequest{Lease: first.Lease, Result: &taskv1.FinishRequest_Postpone{
		Postpone: &taskv1.Postponement{WaitingFor: "the next window", Delay: durationpb.New(time.Hour), QuotaLimited: true},
	}})
	claims(codex.PlanName, "")
	claims("claude-plan", "one")
}
