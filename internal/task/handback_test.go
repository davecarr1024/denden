package task_test

import (
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/task"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

// handBack says that the plan of the running attempt cannot take the input.
func handBack(s *tt.Scheduler) {
	f := holdPlan(s, time.Hour)
	f.Request.GetPostpone().QuotaLimited = false
	f.Request.GetPostpone().Incompatible = true
	s.Do(f)
}

// refuseForPrice has a plan ask for more than is left of the cap, and dates the
// refusal, as a server does.
func refuseForPrice(s *tt.Scheduler, plan string) {
	dear := otherClaim(s)
	dear.Offer.Quota = plan
	s.Refused(task.Conflict, "held by its budget").Do(dear)
	s.Rewrite("job", func(stored *taskv1.Task) { stored.UnaffordableSince = timestamppb.New(s.Now()) })
}

// handedBack returns a task that the first plan has handed back, with 300 of its
// cap left, which another plan has just been refused 400 of.
func handedBack(t *testing.T) *tt.Scheduler {
	s := monthly(t, 1_000_000)
	first := s.ClaimOnQuota("job", 700, firstPlan)
	handBack(s)
	s.Refused(task.Conflict, "waiting for").ClaimCosting("job", 300)
	first.Spent(700)
	refuseForPrice(s, otherPlan)
	return s
}

func TestAHandedBackTaskEndsAfterTheWaitForACheaperWorker(t *testing.T) {
	t.Parallel()
	s := handedBack(t)
	giveUp := task.GiveUp{Task: "job"}
	s.Advance(priceWait - time.Nanosecond)
	s.Refused(task.Conflict, "may still be done").Do(giveUp)
	s.Advance(time.Nanosecond)
	s.Do(giveUp)
	s.ExpectFailure("job", taskv1.Reason_REASON_BUDGET_EXHAUSTED, "",
		"only $0.000300 was left of the cap, and the lowest price of an attempt was $0.000400")
}

func TestAWorkerThatCanPayStillTakesAHandedBackTask(t *testing.T) {
	t.Parallel()
	for name, plan := range map[string]string{"another routed plan": "third", "no plan": ""} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := handedBack(t)
			s.Advance(priceWait - time.Nanosecond)
			s.Refused(task.Conflict, "waiting for plan").ClaimOnQuota("job", 300, firstPlan)
			cheap := otherClaim(s)
			cheap.Offer.Quota, cheap.Offer.MaxMicrodollars, cheap.Routed = plan, 300, plan != ""
			s.Do(cheap)
			s.ExpectState(taskv1.State_STATE_RUNNING, "job")
		})
	}
}

func TestOtherPausesStillDelayTheEndOfATask(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		quota bool
		pause time.Duration
		wait  func(*tt.Scheduler)
	}{
		"a used-up quota": {true, time.Hour, func(s *tt.Scheduler) {
			first := s.ClaimOnQuota("job", 700, firstPlan)
			s.Do(holdPlan(s, time.Hour))
			first.Spent(700)
			refuseForPrice(s, otherPlan)
		}},
		"an outage": {false, time.Hour, func(s *tt.Scheduler) {
			first := s.ClaimOnQuota("job", 700, firstPlan)
			f := holdPlan(s, time.Hour)
			f.Request.GetPostpone().QuotaLimited, f.Request.GetPostpone().Unavailable = false, true
			s.Do(f)
			first.Spent(700)
			refuseForPrice(s, otherPlan)
		}},
		"a used-up quota of another plan than the one that handed back": {true, 2 * time.Hour, func(s *tt.Scheduler) {
			other := s.ClaimOnQuota("job", 10, otherPlan)
			s.Do(holdPlan(s, 2*time.Hour))
			other.Spent(10)
			first := otherClaim(s)
			first.Offer.Quota, first.Offer.MaxMicrodollars = firstPlan, 700
			s.Do(first)
			handBack(s)
			s.Do(task.ReportUsage{Lease: &taskv1.Lease{Task: "job", Attempt: 2}, Usage: &taskv1.Usage{Microdollars: 700}})
			refuseForPrice(s, "third")
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := monthly(t, 1_000_000)
			test.wait(s)
			s.Refused(task.Conflict, "waiting for").ClaimCosting("job", 200)
			s.Advance(test.pause + priceWait - time.Nanosecond)
			s.Refused(task.Conflict, "may still be done").Do(task.GiveUp{Task: "job"})
			s.Advance(time.Nanosecond)
			s.Do(task.GiveUp{Task: "job"})
			s.ExpectState(tt.Failed, "job")
		})
	}
}
