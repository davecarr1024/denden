package task_test

import (
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/durationpb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/task"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

const firstPlan, otherPlan = "first", "second"

func otherClaim(s *tt.Scheduler) task.Claim {
	t := s.Task("job")
	return task.Claim{Task: t.Id, Worker: "backup", Routed: true, Offer: &taskv1.Offer{
		Contract: t.Contract, ContractVersion: t.ContractVersion, Implementation: "alternate", ImplementationVersion: "1",
		MaxMicrodollars: 400, Quota: otherPlan,
	}}
}

func holdPlan(s *tt.Scheduler, delay time.Duration) task.Finish {
	t := s.Task("job")
	return task.Finish{Routed: func(contract, plan string) bool {
		return contract == t.Contract && (plan == firstPlan || plan == otherPlan)
	}, Request: &taskv1.FinishRequest{
		Lease: &taskv1.Lease{Task: t.Id, Attempt: int32(len(t.Attempts))},
		Result: &taskv1.FinishRequest_Postpone{Postpone: &taskv1.Postponement{
			Delay: durationpb.New(delay), WaitingFor: "a plan", QuotaLimited: true,
		}},
	}}
}

func TestOnlyAConfirmedPlanWaitMayUseTheOtherPlan(t *testing.T) {
	t.Parallel()
	for name, alter := range map[string]func(*task.Finish){
		"old server":            func(f *task.Finish) { f.Routed = nil },
		"another contract":      func(f *task.Finish) { f.Routed = func(contract, _ string) bool { return contract == "another" } },
		"another quota":         func(f *task.Finish) { f.Routed = func(_, plan string) bool { return plan == otherPlan } },
		"ordinary postponement": func(f *task.Finish) { f.Request.GetPostpone().QuotaLimited = false },
	} {
		t.Run(name, func(t *testing.T) {
			s := monthly(t, 0)
			s.ClaimOnQuota("job", 100, firstPlan)
			f := holdPlan(s, time.Hour)
			alter(&f)
			s.Do(f)
			s.Refused(task.Conflict, "waiting for").Do(otherClaim(s))
			s.Refused(task.Conflict, "waiting for").ClaimOnQuota("job", 100, firstPlan)
			s.Advance(time.Hour)
			s.ClaimOnQuota("job", 100, firstPlan)
		})
	}
}

func TestPlanWaitsKeepOneTaskAndOneCap(t *testing.T) {
	t.Parallel()
	s := monthly(t, 0)
	other := otherClaim(s)
	first := s.ClaimOnQuota("job", 700, firstPlan)
	hold := holdPlan(s, time.Hour)
	s.Do(hold)
	same := otherClaim(s)
	same.Offer.Quota = firstPlan
	s.Refused(task.Conflict, "waiting for").Do(same)
	same.Offer.Quota = ""
	s.Refused(task.Conflict, "waiting for").Do(same)
	s.Refused(task.Conflict, "held by its budget").Do(other)
	first.Spent(200)
	s.Do(other)
	s.Do(hold)
	s.Refused(task.Conflict, "not waiting for a worker").ClaimOnQuota("job", 100, firstPlan)
	s.ExpectAttempts("job", tt.AttemptPostponed, tt.AttemptActive)
	if got := s.Committed(); got != 600 {
		t.Fatalf("committed %d, want 600", got)
	}
	first.Refused(task.Conflict, "is over").Return(tt.Note("stale"))
	s.Do(task.Finish{Request: &taskv1.FinishRequest{
		Lease: &taskv1.Lease{Task: "job", Attempt: 2}, Result: &taskv1.FinishRequest_Value{Value: tt.Pack(tt.Note("done"))},
	}})
	s.ExpectValue("job", tt.Note("done"))
}

func TestBothPlansWaitAndRecoverIndependently(t *testing.T) {
	t.Parallel()
	s := monthly(t, 0)
	other := otherClaim(s)
	s.ClaimOnQuota("job", 10, firstPlan)
	s.Do(holdPlan(s, time.Hour))
	s.Do(other)
	hold := holdPlan(s, 90*time.Minute)
	hold.Request.GetPostpone().QuotaLimited = false
	hold.Request.GetPostpone().Unavailable = true
	s.Do(hold)
	s.Advance(time.Hour - time.Nanosecond)
	s.Refused(task.Conflict, "waiting for").Do(other)
	s.Refused(task.Conflict, "waiting for").ClaimOnQuota("job", 10, firstPlan)
	s.Advance(time.Nanosecond)
	s.Refused(task.Conflict, "waiting for").Do(other)
	s.Refused(task.Conflict, "waiting for").ClaimOnQuota("job", 10, firstPlan)
	first := otherClaim(s)
	first.Offer.Quota, first.Offer.MaxMicrodollars = firstPlan, 10
	s.Do(first)
	s.Do(holdPlan(s, time.Hour))
	s.Advance(30*time.Minute - time.Nanosecond)
	s.Refused(task.Conflict, "waiting for").Do(other)
	s.Advance(time.Nanosecond)
	s.Do(other)
	s.Do(holdPlan(s, time.Minute))
	s.Advance(30 * time.Minute)
	s.ClaimOnQuota("job", 10, firstPlan).Return(tt.Note("done"))
	s.ExpectValue("job", tt.Note("done"))
}

func TestExpiredLeaseDoesNotForgetTheOtherPlanWait(t *testing.T) {
	t.Parallel()
	s := monthly(t, 0)
	s.ClaimOnQuota("job", 10, firstPlan)
	s.Do(holdPlan(s, time.Hour))
	s.Do(otherClaim(s))
	s.Advance(tt.Lease + time.Second)
	job := s.Task("job")
	if !job.NotBefore.AsTime().Equal(job.Attempts[0].PlanRetryAt.AsTime()) || !task.FirstPlanRetry(job).Equal(s.Now().Add(time.Second)) {
		t.Fatalf("lost the legacy deadline or retry pause: %v", job)
	}
	s.Refused(task.Conflict, "waiting for").ClaimOnQuota("job", 10, firstPlan)
	s.Refused(task.Conflict, "waiting for").Do(otherClaim(s))
	s.Advance(time.Second)
	s.Refused(task.Conflict, "waiting for").ClaimOnQuota("job", 10, firstPlan)
	s.Do(otherClaim(s)) // A broken attempt keeps its own backoff.
	s.Cancel("job", "stopped")
	s.Advance(time.Hour)
	s.Refused(task.Conflict, "not waiting for").Do(otherClaim(s))
}

func TestRoutingIgnoresAWaitChangedByAnOlderServer(t *testing.T) {
	t.Parallel()
	s := monthly(t, 0)
	s.ClaimOnQuota("job", 10, firstPlan)
	s.Do(holdPlan(s, time.Hour))
	s.Rewrite("job", func(t *taskv1.Task) { t.NotBefore.Seconds++ })
	s.Refused(task.Conflict, "waiting for").Do(otherClaim(s))
}

func TestAnyRoutedPlanCanGoFirstAndKeepItsOwnDeadline(t *testing.T) {
	t.Parallel()
	s := monthly(t, 0)
	if task.PlanWindow(s.Task("job")) {
		t.Fatal("a new task has no plan wait")
	}
	s.Do(otherClaim(s))
	hold := holdPlan(s, time.Hour)
	hold.Request.GetPostpone().QuotaLimited = false
	hold.Request.GetPostpone().Unavailable = true
	s.Do(hold)
	first := otherClaim(s)
	first.Offer.Quota = firstPlan
	first.Offer.MaxMicrodollars = 10
	job := s.Task("job")
	if err := task.NewTree(job).Routable(job, first.Offer, s.Now()); err != nil {
		t.Fatal(err)
	}
	s.Do(first)
	s.Do(holdPlan(s, time.Minute))
	job = s.Task("job")
	if !job.NotBefore.AsTime().Equal(s.Now().Add(time.Hour)) || !task.PlanWindow(job) ||
		!task.FirstPlanRetry(job).Equal(s.Now().Add(time.Minute)) {
		t.Fatalf("expected latest global delay and earlier plan retry, got %v", job.NotBefore)
	}
	third := otherClaim(s)
	third.Offer.Quota = "third"
	s.Do(third)
	pause := holdPlan(s, time.Second)
	pause.Request.GetPostpone().QuotaLimited = false
	s.Do(pause)
	s.Refused(task.Conflict, "waiting for").Do(third)
	s.Advance(time.Minute)
	s.Refused(task.Conflict, "waiting for").Do(otherClaim(s))
	s.Do(first)
}

func TestAnAttemptWithoutAPlanCanOnlyPostponeTheWholeTask(t *testing.T) {
	t.Parallel()
	s := monthly(t, 0)
	s.Claim("job")
	hold := holdPlan(s, time.Hour)
	hold.Routed = func(_, _ string) bool { return true }
	s.Do(hold)
	if waits := task.PlanWaits(s.Task("job")); len(waits) != 0 {
		t.Fatalf("unexpected plan waits: %v", waits)
	}
	s.Refused(task.Conflict, "waiting for").Do(otherClaim(s))
}

func TestIncompatiblePlanDoesNotChargeAgainOrBlockAnotherPlan(t *testing.T) {
	t.Parallel()
	s := monthly(t, 0)
	s.Do(otherClaim(s))
	hold := holdPlan(s, time.Hour)
	hold.Request.GetPostpone().QuotaLimited = false
	hold.Request.GetPostpone().Incompatible = true
	s.Do(hold)
	job := s.Task("job")
	if !task.PlanWindow(job) || !task.FirstPlanRetry(job).IsZero() ||
		!job.NotBefore.AsTime().Equal(s.Now().Add(time.Hour)) {
		t.Fatal("incompatible plan must leave a finite delay for older servers")
	}
	first := otherClaim(s)
	first.Offer.Quota, first.Offer.MaxMicrodollars = firstPlan, 10
	s.Do(first)
	s.Do(holdPlan(s, 5*time.Minute))
	job = s.Task("job")
	if !job.NotBefore.AsTime().Equal(s.Now().Add(5*time.Minute)) ||
		!task.FirstPlanRetry(job).Equal(job.NotBefore.AsTime()) {
		t.Fatal("the real retry should be visible")
	}
	s.Advance(24 * time.Hour)
	s.Refused(task.Conflict, "waiting for").Do(otherClaim(s))
	s.ClaimOnQuota("job", 10, firstPlan).Return(tt.Note("done"))
}

func TestAPlanIsUsedUpUntilItsWindowOpensOrItIsTriedAgain(t *testing.T) {
	t.Parallel()
	s := monthly(t, 0)
	s.ClaimOnQuota("job", 100, firstPlan)
	refused := s.Now()
	s.Do(holdPlan(s, time.Hour))
	for after, want := range map[time.Duration]bool{0: true, time.Hour - 1: true, time.Hour: false} {
		if got := task.UsedUp(s.Task("job"), firstPlan, refused.Add(after)); got != want {
			t.Errorf("used up after %s: %t", after, got)
		}
	}
	if task.UsedUp(s.Task("job"), otherPlan, refused) {
		t.Error("a plan that was never tried is used up")
	}
	s.Advance(time.Hour)
	s.ClaimOnQuota("job", 100, firstPlan)
	// What cannot take the input says nothing about the quota.
	f := holdPlan(s, time.Hour)
	f.Request.GetPostpone().Incompatible = true
	s.Do(f)
	if task.UsedUp(s.Task("job"), firstPlan, s.Now()) {
		t.Error("a plan that cannot take the input is used up")
	}
}
