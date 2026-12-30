//go:build integration

package develop_test

import (
	"testing"
	"time"

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
)

// Draft cannot spend. Use Study for both scripted questions and claim them
// directly so a refused offer needs neither a provider nor a timeout.
func TestSourceTrialCapCoversOnlyTheFirstQuestion(t *testing.T) {
	const price = 25
	o := worktest.Real(t, time.Minute)
	submit := func(key string, owner *taskv1.Lease, study tt.Work) {
		t.Helper()
		if _, err := o.Tasks.Submit(t.Context(), connect.NewRequest(study.Request(key, owner))); err != nil {
			t.Fatal(err)
		}
	}
	claim := func(worker string, cost int64) *taskv1.ClaimResponse {
		t.Helper()
		got, err := o.Tasks.Claim(t.Context(), connect.NewRequest(&taskv1.ClaimRequest{
			Worker: worker, Offers: []*taskv1.Offer{{
				Contract: worktest.Study.Name, ContractVersion: worktest.Study.Version,
				Implementation: worker, ImplementationVersion: "1", MaxMicrodollars: cost, Quota: "trial-plan",
			}},
		}))
		if err != nil {
			t.Fatal(err)
		}
		return got.Msg
	}

	submit("trial", nil, tt.Study("plan").Cap(price))
	plan := claim("planner", 0)
	if plan.Lease.GetTask() != "trial" {
		t.Fatalf("planner got %v", plan.Lease)
	}
	submit("first", plan.Lease, tt.Study("edit "+trialTarget))
	first := claim("first", price)
	if first.Lease.GetTask() != "trial/first" {
		t.Fatalf("first writer got %v", first.Lease)
	}
	if _, err := o.Tasks.ReportUsage(t.Context(), connect.NewRequest(&taskv1.ReportUsageRequest{
		Lease: first.Lease, Usage: &taskv1.Usage{Microdollars: price},
	})); err != nil {
		t.Fatal(err)
	}
	if _, err := o.Tasks.Finish(t.Context(), connect.NewRequest(&taskv1.FinishRequest{
		Lease: first.Lease, Result: &taskv1.FinishRequest_Value{Value: tt.Pack(tt.Note("need " + trialSource))},
	})); err != nil {
		t.Fatal(err)
	}
	attempt := o.ExpectAttempts("trial/first", tt.AttemptSucceeded)[0]
	if attempt.ReservedMicrodollars != price || attempt.Usage.GetMicrodollars() != price {
		t.Fatalf("first question reserved %d and spent %d", attempt.ReservedMicrodollars, attempt.Usage.GetMicrodollars())
	}

	submit("resume", plan.Lease, tt.Study("edit "+trialTarget+" with "+trialSource))
	if got := claim("replacement", price); got.Task != nil || got.Lease != nil {
		t.Fatalf("replacement got work after the original cap was spent: %v", got)
	}
	resume := o.Task("trial/resume")
	if resume.State != tt.Ready || resume.UnaffordableMicrodollars != price || resume.MonthlyHeldMicrodollars != 0 || len(resume.Attempts) != 0 {
		t.Fatalf("expected a request budget hold before any replacement attempt: %v", resume)
	}
	if got := o.Task("trial").CapMicrodollars; got != price {
		t.Fatalf("original cap changed to %d", got)
	}
	o.Cancel("trial")
}
