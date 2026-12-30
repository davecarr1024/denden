//go:build integration

package scheduler_test

import (
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/types/known/timestamppb"

	planv1 "github.com/davecarr1024/denden/gen/denden/plan/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/plans"
	"github.com/davecarr1024/denden/internal/scheduler"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

func keepRecentOffers(t *testing.T, pool *pgxpool.Pool, plan string, want int64) {
	t.Helper()
	tag, err := pool.Exec(t.Context(), `UPDATE implementations
		SET seen_at=clock_timestamp()+interval '1 minute'
		WHERE contract=$1 AND contract_version=1 AND plan=$2`, study, plan)
	if err != nil {
		t.Fatal(err)
	}
	if got := tag.RowsAffected(); got != want {
		t.Fatalf("updated %d recent offers for %s, want %d", got, plan, want)
	}
}

func TestRoutingFollowsWhatIsLeftOfEachPlan(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	left, right := writing(t, pool), writing(t, dbtest.Another(t, pool))
	a, b := writer("claude-plan"), writer("codex-plan")
	a.MaxMicrodollars, b.MaxMicrodollars = 200, 100
	retry := postpone(time.Nanosecond)
	retry.GetPostpone().QuotaLimited = true
	read := readings(t, pool)

	right.registered("", b)
	left.submit("job", tt.Study("rail").Cap(1000))
	keepRecentOffers(t, pool, b.Quota, 1)
	left.registered("", a)
	// Nothing is known of either plan, so the smaller reservation wins.
	keepRecentOffers(t, pool, a.Quota, 1)
	first := right.registered("job", b)
	checkChoice(t, left, "claude-plan needed a larger reservation")
	right.finish(first, retry)

	// A plan with more left wins, though it reserves more.
	read("claude-plan", 100, 10, time.Hour)
	read("codex-plan", 80, 70, time.Hour)
	right.registered("", b)
	second := left.registered("job", a)
	left.finish(second, retry)
	if history := left.history("job"); !strings.Contains(fmt.Sprint(history), "(claude-plan was heading to have more left)") {
		t.Errorf("history = %v", history)
	}

	// A window that has reset since the reading is empty again. Being turned
	// away for being full is not a failure, so the plan is chosen again.
	read("codex-plan", 80, 79, -time.Minute)
	read("claude-plan", 100, 50, time.Hour)
	left.registered("", a)
	third := right.registered("job", b)

	// An attempt that waited for something else does count against its plan.
	right.finish(third, postpone(time.Nanosecond))
	right.registered("", b)
	last := left.registered("job", a)
	checkChoice(t, right, "codex-plan had more attempts counted against it")
	left.finish(last, note("done"))
	left.expectNote("job", "done")
}

func TestRoutingPrefersThePlanHeadingToHaveMoreLeft(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	s := writing(t, pool)
	a, b := writer("claude-plan"), writer("codex-plan")
	read := readings(t, pool)
	// The first plan has more left now, but runs out long before its reset.
	read("claude-plan", 100, 30, 6*24*time.Hour)
	read("codex-plan", 100, 60, time.Hour)
	s.registered("", a)
	s.submit("job", tt.Study("rail").Cap(1000))
	keepRecentOffers(t, pool, a.Quota, 1)
	s.registered("job", b)
	checkChoice(t, s, "codex-plan was heading to have more left")
}

// oneBusy leaves "second" ready while the writer of claude-plan is at work on
// "first". Its last offer is old, as it is then.
func oneBusy(t *testing.T, wait time.Duration, claudeUsed int32) (server, *pgxpool.Pool) {
	t.Helper()
	pool := dbtest.New(t)
	s := writing(t, pool)
	s.Service = scheduler.NewService(pool, s.logs.Logger(), scheduler.Options{
		Lease: lease, Human: func(string) bool { return false }, BusyWait: wait,
		Routes: map[string][]string{study: {"claude-plan", "codex-plan"}},
	})
	a := writer("claude-plan")
	read := readings(t, pool)
	read("claude-plan", 100, claudeUsed, time.Hour)
	read("codex-plan", 80, 70, 6*24*time.Hour)
	s.registered("", a)
	s.submit("first", tt.Study("rail").Cap(1000))
	s.registered("first", a)
	s.submit("second", tt.Study("road").Cap(1000))
	if _, err := pool.Exec(t.Context(), "UPDATE implementations SET seen_at='epoch'"); err != nil {
		t.Fatal(err)
	}
	return s, pool
}

func TestATaskWaitsForABusyPlanRatherThanOneThatRunsOut(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		wait    time.Duration
		used    int32
		claimed string
		why     string
	}{
		{"in time", time.Hour, 10, "", ""},
		{"too long", time.Nanosecond, 10, "second", "claude-plan was busy"},
		// The busy plan is used up, so it is no better than the one that asks.
		{"no better", time.Hour, 100, "second", "claude-plan was busy"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			s, _ := oneBusy(t, test.wait, test.used)
			s.registered(test.claimed, writer("codex-plan"))
			if test.claimed == "" {
				return
			}
			if got := fmt.Sprint(s.history("second")); !strings.Contains(got, test.why) {
				t.Errorf("history = %v", got)
			}
		})
	}
}

func TestAClaimFailsWhenABusyPlanCannotBeRead(t *testing.T) {
	t.Parallel()
	for name, damage := range map[string][]string{
		"the running tasks": {`UPDATE tasks SET record='\xff' WHERE id='first'`},
		"its last offer":    {`ALTER TABLE implementations ALTER COLUMN cost DROP NOT NULL`, `UPDATE implementations SET cost=NULL`},
		"the history":       {`UPDATE transitions SET record='\xff' WHERE root='second'`},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s, pool := oneBusy(t, time.Hour, 10)
			for _, statement := range damage {
				if _, err := pool.Exec(t.Context(), statement); err != nil {
					t.Fatal(err)
				}
			}
			_, err := s.Claim(t.Context(), connect.NewRequest(&taskv1.ClaimRequest{
				Worker: "codex", Registrations: []*taskv1.Offer{writer("codex-plan")},
			}))
			if connect.CodeOf(err) != connect.CodeUnavailable {
				t.Errorf("claim: %v", err)
			}
		})
	}
}

func TestAPlanThatCostsMoreThanTheCapDoesNotHoldTheTask(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	s := writing(t, pool)
	a, b := writer("claude-plan"), writer("codex-plan")
	a.MaxMicrodollars, b.MaxMicrodollars = 200, 100
	read := readings(t, pool)
	read("claude-plan", 100, 10, time.Hour)
	s.registered("", a)
	// A worker from an older configuration must not affect the choice or
	// the public record of it.
	if _, err := pool.Exec(t.Context(), `INSERT INTO implementations
		(contract,contract_version,plan,implementation,version,cost,seen_at)
		VALUES ($1,1,'old-plan','other','v1',1,clock_timestamp())`, study); err != nil {
		t.Fatal(err)
	}
	s.submit("job", tt.Study("rail").Cap(150))
	keepRecentOffers(t, pool, "old-plan", 1)
	keepRecentOffers(t, pool, "claude-plan", 1)
	s.registered("job", b)
	history := s.history("job")
	want := "(claude-plan had no offer within the remaining cap, codex-plan had no recent reading, codex-plan was taken although another was heading to have more left)"
	if got := history[len(history)-1].Why; !strings.HasSuffix(got, want) {
		t.Errorf("history = %q, want suffix %q", got, want)
	}
}

func TestOneOfferWithinTheCapKeepsItsPlanInTheRunning(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	s := writing(t, pool)
	cheap, costly := writer("claude-plan"), writer("claude-plan")
	cheap.Implementation, cheap.MaxMicrodollars = "pencil", 150
	costly.MaxMicrodollars = 400
	other := writer("codex-plan")
	other.MaxMicrodollars = 100
	s.registered("", cheap)
	s.registered("", costly)
	s.submit("job", tt.Study("rail").Cap(150))
	keepRecentOffers(t, pool, "claude-plan", 2)
	s.registered("job", other)
	history := s.history("job")
	if got := history[len(history)-1].Why; strings.Contains(got, "cap") {
		t.Errorf("the cheaper offer fits exactly, history = %q", got)
	}
	checkChoice(t, s, "claude-plan needed a larger reservation")
}

func TestAPlanWaitIsNotReportedAsARefusalForCost(t *testing.T) {
	t.Parallel()
	s := writing(t, dbtest.New(t))
	a, b := writer("claude-plan"), writer("codex-plan")
	a.MaxMicrodollars, b.MaxMicrodollars = 400, 100
	s.submit("job", tt.Study("rail").Cap(500))
	s.finish(s.registered("job", a), quotaPause())

	// Only 100 remains, but the scheduler ruled out the first plan
	// because it was waiting, before it checked the cost.
	s.registered("", a)
	s.registered("job", b)
	history := s.history("job")
	if got := history[len(history)-1].Why; strings.Contains(got, "cap") {
		t.Errorf("the other plan is waiting, history = %q", got)
	}
	checkChoice(t, s, "claude-plan was waiting to retry")
}

func checkChoice(t *testing.T, s server, want string) {
	t.Helper()
	history := s.history("job")
	if got := history[len(history)-1].Why; !strings.Contains(got, want) {
		t.Errorf("history = %q, want %q", got, want)
	}
}

func TestRoutingExplainsATieAgainstTheBestEligibleOffer(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	s := writing(t, pool)
	a, b := writer("claude-plan"), writer("codex-plan")
	other := writer(b.Quota)
	other.Implementation, other.MaxMicrodollars = "private-writer", b.MaxMicrodollars+1
	s.registered("", other)
	s.registered("", b)
	s.submit("job", tt.Study("rail").Cap(1000))
	keepRecentOffers(t, pool, b.Quota, 2)
	s.registered("job", a)
	checkChoice(t, s, "codex-plan came later in the configured order")
	history := s.history("job")
	if got := history[len(history)-1].Why; strings.Contains(got, other.Implementation) || strings.Contains(got, "larger reservation") {
		t.Errorf("history reported the wrong competitor: %q", got)
	}
}

func TestRoutingDistinguishesMissingAndIneligibleOffers(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ name, change, want string }{
		{"stale", "seen_at='epoch'", "had no recent offer"},
		{"another version", "contract_version=2", "had no recent offer"},
		{"invalid", "version=''", "had no eligible offer"},
	} {
		t.Run(test.name, func(t *testing.T) {
			pool := dbtest.New(t)
			s := writing(t, pool)
			s.registered("", writer("codex-plan"))
			s.submit("job", tt.Study("rail").Cap(1000))
			keepRecentOffers(t, pool, "codex-plan", 1)
			if _, err := pool.Exec(t.Context(), "UPDATE implementations SET "+test.change); err != nil {
				t.Fatal(err)
			}
			s.registered("job", writer("claude-plan"))
			checkChoice(t, s, "codex-plan "+test.want)
		})
	}
}

func TestRoutingExplainsAnIncompatiblePlanEvenAfterItStopsPolling(t *testing.T) {
	t.Parallel()
	s := writing(t, dbtest.New(t))
	s.submit("job", tt.Study("rail").Cap(1000))
	hold := postpone(time.Minute)
	hold.GetPostpone().Incompatible = true
	s.finish(s.registered("job", writer("codex-plan")), hold)
	s.registered("job", writer("claude-plan"))
	checkChoice(t, s, "codex-plan could not take this input")
}

func TestAClaimFailsIfTheReadingsCannotBeRead(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	s := writing(t, pool)
	s.submit("job", tt.Study("rail").Cap(1000))
	if _, err := pool.Exec(t.Context(), "DROP TABLE plan_readings"); err != nil {
		t.Fatal(err)
	}
	_, err := s.Claim(t.Context(), connect.NewRequest(&taskv1.ClaimRequest{Worker: "w", Registrations: []*taskv1.Offer{writer("codex-plan")}}))
	if connect.CodeOf(err) != connect.CodeUnavailable {
		t.Errorf("claim = %v", err)
	}
}

// readings returns a function that reports how much of a plan is used.
func readings(t *testing.T, pool *pgxpool.Pool) func(plan string, stop, used int32, resets time.Duration) {
	t.Helper()
	service := plans.NewService(pool, slog.New(slog.DiscardHandler))
	return func(plan string, stop, used int32, resets time.Duration) {
		t.Helper()
		_, err := service.ReportReading(t.Context(), connect.NewRequest(&planv1.ReportReadingRequest{Reading: &planv1.Reading{
			Plan: plan, ReadAt: timestamppb.Now(), StopPercent: stop,
			Windows: []*planv1.Window{{Name: "weekly", UsedPercent: used, ResetsAt: timestamppb.New(time.Now().Add(resets))}},
		}}))
		if err != nil {
			t.Fatal(err)
		}
	}
}
