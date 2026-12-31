//go:build integration

package scheduler_test

import (
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5/pgxpool"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/scheduler"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

func writing(t *testing.T, pool *pgxpool.Pool) server {
	s := serve(t, pool, lease)
	s.Service = scheduler.NewService(pool, s.logs.Logger(), scheduler.Options{
		Lease: lease, Human: func(string) bool { return false }, Routes: map[string][]string{study: {"claude-plan", "codex-plan"}},
	})
	return s
}

func writer(plan string) *taskv1.Offer {
	o := costing(study, 400)
	o.Quota = plan
	return o
}

func quotaPause() *taskv1.FinishRequest {
	r := postpone(30 * time.Minute)
	r.GetPostpone().QuotaLimited = true
	return r
}

func (s server) registered(want string, o *taskv1.Offer, others ...*taskv1.Offer) *taskv1.Lease {
	s.t.Helper()
	r, err := s.Claim(s.t.Context(), connect.NewRequest(&taskv1.ClaimRequest{Worker: o.Quota, Offers: others, Registrations: []*taskv1.Offer{o}}))
	if err != nil {
		s.t.Fatal(err)
	}
	if got := r.Msg.Task.GetId(); got != want {
		s.t.Fatalf("%s claimed %q, want %q", o.Quota, got, want)
	}
	return r.Msg.Lease
}

func TestRoutingSurvivesRestartAndKeepsOneLease(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	left := writing(t, pool)
	a, b := writer("claude-plan"), writer("codex-plan")
	left.registered("", a)
	left.submit("a", tt.Study("first").Cap(1000))
	left.registered("", b)
	first := left.registered("a", a)
	left.finish(first, quotaPause())
	right := writing(t, dbtest.Another(t, pool))
	serve(t, pool, lease).registered("", b)
	right.registered("", a)
	right.submit("review", tt.Look("review"))
	right.finish(right.registered("review", b, offer(look)), note("read"))
	second := right.registered("a", b)
	left.finish(first, quotaPause())
	left.registered("", a)
	left.registered("", b)
	if err := left.tryReportUsage(first, 100); err != nil {
		t.Fatal(err)
	}
	right.finish(second, note("written"))
	left.expectNote("a", "written")
	attempts := left.get("a").Attempts
	if len(attempts) != 2 || attempts[0].Usage.GetMicrodollars() != 100 || attempts[1].Quota != b.Quota {
		t.Fatalf("attempts %v", attempts)
	}
}

func TestAnOlderVersionOfOtherWorkDoesNotKeepAPlanFromSteppingIn(t *testing.T) {
	t.Parallel()
	takesOlder(t, look)
	s := writing(t, dbtest.New(t))
	s.submit("a", tt.Study("first").Cap(1000))
	s.finish(s.registered("a", writer("claude-plan")), quotaPause())
	// The other work comes first in the offer, with two versions that it takes.
	s.registered("a", writer("codex-plan"), offer(look))
}

func TestRoutingUsesCostAvailabilityAndAttemptHistory(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	left, right := writing(t, pool), writing(t, dbtest.Another(t, pool))
	a, b := writer("claude-plan"), writer("codex-plan")
	b.MaxMicrodollars = 200
	right.registered("", b)
	left.submit("a", tt.Study("first").Cap(2000))
	left.registered("", a)
	first := right.registered("a", b)
	right.finish(first, quotaPause())
	second := left.registered("a", a)
	left.finish(second, quotaPause())
	left.registered("", a)
	right.registered("", b)
	// Busy or disconnected implementations stop competing, even if cheaper.
	left.submit("b", tt.Study("second").Cap(1000))
	if _, err := pool.Exec(t.Context(), "UPDATE implementations SET seen_at=clock_timestamp()-interval '1 minute'"); err != nil {
		t.Fatal(err)
	}
	left.registered("b", a)
	// The first task cannot hold up unrelated work.
	right.submit("c", tt.Study("third").Cap(1000))
	right.registered("c", b)
}

func TestRacingRegistrationsStartOneAttempt(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	left, right := writing(t, pool), writing(t, dbtest.Another(t, pool))
	left.submit("a", tt.Study("first").Cap(1000))
	var one *taskv1.ClaimResponse
	wait := background(t, func() error {
		var err error
		one, err = left.tryClaim("one", writer("claude-plan"))
		return err
	})
	two, err := right.tryClaim("two", writer("codex-plan"))
	if err := wait(); err != nil {
		t.Fatal(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	if (one.Lease == nil) == (two.Lease == nil) {
		t.Fatal("expected exactly one lease")
	}
}

func TestRegistrationFailureStartsNothing(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	s := writing(t, pool)
	s.submit("a", tt.Study("first").Cap(1000))
	for statement, action := range map[string]string{"INSERT INTO implementations": "register implementation", "FROM implementations": "claim"} {
		broken := writing(t, dbtest.Breaking(t, pool, statement))
		o := writer("claude-plan")
		if action == "register implementation" {
			o.ContractVersion++
		}
		_, err := broken.tryClaim("one", o)
		broken.expectHiddenFailure(action, err)
		s.expectState("a", tt.Ready)
	}
}

func TestSchedulingCanBeDisabledWithoutDroppingCustomPlans(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	s := serve(t, pool, lease)
	s.Service = scheduler.NewService(pool, s.logs.Logger(), scheduler.Options{
		Lease: lease, Human: func(string) bool { return false }, Routes: map[string][]string{study: {"claude-plan"}}, Disabled: []string{"codex-plan"},
	})
	s.submit("a", tt.Study("first").Cap(1000))
	s.registered("", writer("codex-plan"))
	s.claim("", writer("codex-plan"))
	s.submit("review", tt.Look("review"))
	review := offer(look)
	review.Quota = "codex-plan"
	s.finish(s.registered("review", writer("claude-plan"), review), note("reviewed"))
	s.finish(s.registered("a", writer("custom")), quotaPause())
	s.registered("", writer("claude-plan"))
}

func TestAnotherPlanStandsInOnlyWhileTheFirstIsUsedUp(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	s := serve(t, pool, lease)
	s.Service = scheduler.NewService(pool, s.logs.Logger(), scheduler.Options{
		Lease: lease, Human: func(string) bool { return false },
		Routes: map[string][]string{study: {"claude-plan", "codex-plan"}}, StandIns: []string{study},
	})
	first, other := writer("claude-plan"), writer("codex-plan")
	other.MaxMicrodollars = 1 // Being cheaper does not help it.
	s.submit("a", tt.Study("first").Cap(2000))
	// Nobody stands in for a plan that only is not there, or that waits for something else.
	s.registered("", other)
	unsure := quotaPause()
	unsure.GetPostpone().QuotaLimited, unsure.GetPostpone().Unavailable = false, true
	s.finish(s.registered("a", first), unsure)
	s.registered("", other)

	s.submit("b", tt.Study("second").Cap(2000))
	s.finish(s.registered("b", first), quotaPause())
	s.finish(s.registered("b", other), note("read"))
	s.expectNote("b", "read")
	attempts := s.get("b").Attempts
	if len(attempts) != 2 || !attempts[0].QuotaLimited || attempts[1].QuotaLimited || attempts[1].Quota != other.Quota ||
		attempts[0].StandsInFor != "" || attempts[1].StandsInFor != first.Quota {
		t.Errorf("attempts %v", attempts)
	}

	// A plan that nobody listed is no stand-in, however it offers itself.
	s.submit("c", tt.Study("third").Cap(2000))
	stranger := writer("another-plan")
	s.registered("", stranger, stranger)
	s.finish(s.registered("c", first), quotaPause())
	s.registered("", stranger, stranger)
	s.registered("c", other)
}
