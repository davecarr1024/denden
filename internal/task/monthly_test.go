package task_test

import (
	"testing"
	"time"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/task"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

const heldByMonth = "held by the monthly budget"

// monthly returns a scheduler whose tree may spend far more than a month allows.
func monthly(t *testing.T, budget int64) *tt.Scheduler {
	s := tt.New(t)
	s.MonthlyBudget(budget)
	s.Submit("job", tt.Study("rail").Cap(1000))
	return s
}

func expectHeld(t *testing.T, s *tt.Scheduler, want int64) {
	t.Helper()
	if got := s.Task("job").MonthlyHeldMicrodollars; got != want {
		t.Errorf("the task waits for %d of the month, want %d", got, want)
	}
}

// A hold that is over keeps no task waiting for good, although it is still
// stored. The worker that the month refused first has its time again.
func TestOnlyAHoldThatTheMonthStillHasKeepsATaskFromEnding(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	tooDear(s)
	s.Rewrite("job", func(stored *taskv1.Task) { stored.MonthlyHeldMicrodollars = 30 })
	s.Advance(priceWait)
	s.MonthlyBudget(90)
	s.SpentElsewhere(1) // With the 60 of the tree, 29 are left.
	s.Refused(task.Conflict, "may still be done").Do(task.GiveUp{Task: "job"})
	s.SpentElsewhere(0)
	s.Do(task.GiveUp{Task: "job"}) // This only begins the wait again.
	s.ExpectState(tt.Ready, "job")
	expectHeld(t, s, 0)
	s.Advance(priceWait - time.Nanosecond)
	s.Refused(task.Conflict, "may still be done").Do(task.GiveUp{Task: "job"})
	s.Advance(time.Nanosecond)
	s.Do(task.GiveUp{Task: "job"})
	s.ExpectState(tt.Failed, "job")
}

func TestNoBilledAttemptStartsWithoutAMonthlyBudget(t *testing.T) {
	t.Parallel()
	s := monthly(t, 0)

	s.Refused(task.Conflict, heldByMonth).ClaimCosting("job", 1)

	expectHeld(t, s, 1)
	s.ExpectState(tt.Ready, "job")
	s.Claim("job").Return(tt.Note("for free"))
	expectHeld(t, s, 0)
}

func TestTheMonthlyBudgetCountsEveryTree(t *testing.T) {
	t.Parallel()
	s := monthly(t, 100)
	s.SpentElsewhere(60)

	s.Refused(task.Conflict, heldByMonth).ClaimCosting("job", 41)
	s.Refused(task.Conflict, heldByMonth).ClaimCosting("job", 50)

	expectHeld(t, s, 41)
	s.ClaimCosting("job", 40)
	expectHeld(t, s, 0)
}

func TestWhatCountsAgainstAMonth(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		after func(*tt.Attempt)
		left  int64
	}{
		"a running attempt reserves":        {func(*tt.Attempt) {}, 70},
		"a running attempt that cost more":  {func(a *tt.Attempt) { a.Spent(45) }, 55},
		"a running attempt that cost less":  {func(a *tt.Attempt) { a.Spent(5) }, 70},
		"an unknown cost counts in full":    {func(a *tt.Attempt) { a.Postpone(time.Second, "a limit") }, 70},
		"a reported cost replaces the rest": {func(a *tt.Attempt) { a.Postpone(time.Second, "a limit"); a.Spent(5) }, 95},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := monthly(t, 100)
			test.after(s.ClaimCosting("job", 30))

			got := 100 - task.CommittedSince(s.Tasks(), task.MonthStart(s.Now()))

			if got != test.left {
				t.Errorf("%d is left of the month, want %d", got, test.left)
			}
		})
	}
}

func TestANewMonthStartsAfresh(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		report bool
		left   int64
	}{
		"ended attempts of the last month no longer count": {false, 100},
		"a cost reported this month counts":                {true, 80},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := monthly(t, 100)
			first := s.ClaimCosting("job", 100)
			first.Postpone(time.Second, "a limit")
			s.Skip(31 * 24 * time.Hour)
			if test.report {
				first.Spent(20)
			}

			s.Refused(task.Conflict, heldByMonth).ClaimCosting("job", test.left+1)
			s.ClaimCosting("job", test.left)
		})
	}
}

func TestARunningAttemptCountsInEveryMonth(t *testing.T) {
	t.Parallel()
	attempts := []*taskv1.Attempt{{State: tt.AttemptActive, ReservedMicrodollars: 7}}
	tree := []*taskv1.Task{{Id: "job", Attempts: attempts}}

	if got := task.CommittedSince(tree, time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)); got != 7 {
		t.Errorf("%d counts, want 7", got)
	}
}

func TestMonthsAreThoseOfUTC(t *testing.T) {
	t.Parallel()
	west := time.FixedZone("west", -5*60*60)

	got := task.MonthStart(time.Date(2026, 1, 31, 23, 0, 0, 0, west))

	if want := time.Date(2026, 2, 1, 0, 0, 0, 0, time.UTC); !got.Equal(want) {
		t.Errorf("the month began %s, want %s", got, want)
	}
}

func TestAQuotaAttemptBillsNothing(t *testing.T) {
	t.Parallel()
	s := monthly(t, 0)

	first := s.ClaimOnQuota("job", 600, "claude-plan")

	if quota := s.Task("job").Attempts[0].Quota; quota != "claude-plan" {
		t.Errorf("the attempt records quota %q", quota)
	}
	if got := task.CommittedSince(s.Tasks(), task.MonthStart(s.Now())); got != 0 {
		t.Errorf("%d counts against the month, want nothing", got)
	}
	// The request's own cap still holds it, as a limit on effort.
	first.Postpone(time.Second, "a limit")
	s.Advance(time.Second)
	s.Refused(task.Conflict, "held by its budget").ClaimOnQuota("job", 401, "claude-plan")
}

func TestAQuotaNameIsBounded(t *testing.T) {
	t.Parallel()
	s := monthly(t, 0)

	s.Refused(task.Invalid, "at most 100 bytes").ClaimOnQuota("job", 1, string(make([]byte, 101)))
}
