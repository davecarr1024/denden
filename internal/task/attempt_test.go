package task_test

import (
	"errors"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	testingv1 "github.com/davecarr1024/denden/gen/denden/testing/v1"
	"github.com/davecarr1024/denden/internal/task"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

// Every command that needs a lease works until the last moment before the
// deadline, and not at the deadline itself.
func TestALeaseEndsExactlyAtItsDeadline(t *testing.T) {
	t.Parallel()
	for name, act := range map[string]func(*tt.Attempt){
		"submit":    func(a *tt.Attempt) { a.Submit("other", tt.Look("x")) },
		"resubmit":  func(a *tt.Attempt) { a.Submit("child", tt.Look("child")) },
		"renew":     func(a *tt.Attempt) { a.Renew() },
		"return":    func(a *tt.Attempt) { a.Return(tt.Note("done")) },
		"hand off":  func(a *tt.Attempt) { a.HandOff("child") },
		"fail":      func(a *tt.Attempt) { a.Fail(notPossible, "no") },
		"retry":     func(a *tt.Attempt) { a.Retry("broke") },
		"postpone":  func(a *tt.Attempt) { a.Postpone(time.Hour, "a limit") },
		"bad value": func(a *tt.Attempt) { a.Return(tt.Yes) },
	} {
		for _, late := range []time.Duration{-time.Nanosecond, 0, time.Nanosecond} {
			t.Run(name+" "+late.String(), func(t *testing.T) {
				t.Parallel()
				s := tt.New(t)
				job := startJob(s)
				job.Submit("child", tt.Look("child"))
				s.Skip(tt.Lease + late)
				if late < 0 {
					act(job)
					return
				}
				act(job.Refused(task.Conflict, "attempt 1 of job is over"))
				s.ExpectAttempts("job", tt.AttemptExpired)
				s.ExpectState(tt.Ready, "job", "job/child")
			})
		}
	}
}

func TestAServerWithShorterLeasesDoesNotShortenOne(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	job := startJob(s)
	tree := task.NewTree(s.Tasks()...)
	deadline := tree.Task("job").Attempts[0].Deadline.AsTime()

	if _, err := task.Apply(tree, task.Renew{Lease: job.Lease}, task.Env{Now: deadline.Add(-10 * time.Second), Lease: time.Second}); err != nil {
		t.Fatal(err)
	}

	if got := tree.Task("job").Attempts[0].Deadline.AsTime(); !got.Equal(deadline) {
		t.Errorf("the deadline moved from %s to %s", deadline, got)
	}
}

func TestRenewingMovesTheDeadline(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	job := startJob(s)
	s.Skip(40 * time.Second)
	job.Renew()
	s.Skip(tt.Lease - time.Nanosecond)
	job.Submit("child", tt.Look("x"))
	s.Skip(time.Nanosecond)
	job.Refused(task.Conflict, "is over").Renew()
}

func TestOnlyTheCurrentAttemptMayAct(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	late := startJob(s)
	s.Advance(tt.Lease)
	s.Advance(time.Second)
	current := s.Claim("job")
	over := late.Refused(task.Conflict, "attempt 1 of job is over")
	over.Return(tt.Note("late"))
	over.Submit("child", tt.Look("x"))
	over.Renew()
	current.Return(tt.Note("in time"))
	over.Return(tt.Note("in time"))
	s.ExpectValue("job", tt.Note("in time"))

	nobody := current.Refused(task.NotFound, "")
	nobody.Lease = &taskv1.Lease{Task: "missing", Attempt: 1}
	nobody.Return(tt.Note("x"))
	nobody.Renew()
	nobody.Spent(1)
	nobody.Submit("child", tt.Look("x"))
}

func TestABrokenAttemptPausesLongerEachTimeAndThenGivesUp(t *testing.T) {
	t.Parallel()
	for name, breakIt := range map[string]func(*tt.Scheduler, *tt.Attempt){
		"broke":         func(_ *tt.Scheduler, a *tt.Attempt) { a.Retry("out of disk") },
		"invalid value": func(_ *tt.Scheduler, a *tt.Attempt) { a.Return(tt.Yes) },
		"expired":       func(s *tt.Scheduler, _ *tt.Attempt) { s.Advance(tt.Lease) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := tt.New(t)
			s.Submit("job", tt.Look("rail"))
			for _, pause := range []time.Duration{time.Second, 2 * time.Second} {
				breakIt(s, s.Claim("job"))
				s.ExpectState(tt.Ready, "job")
				s.Advance(pause - time.Nanosecond)
				s.Refused(task.Conflict, "a pause before trying again").Claim("job")
				s.Advance(time.Nanosecond)
			}
			breakIt(s, s.Claim("job"))
			s.ExpectFailure("job", attemptsUsedUp, "", "gave up after 3 attempts")
			s.Refused(task.Conflict, "not waiting for a worker").Claim("job")
		})
	}
}

func TestPostponingUsesUpNoAttempt(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	s.Submit("job", tt.Look("rail"))
	for range 5 {
		s.Claim("job").Postpone(time.Hour, "the limit to reset")
		s.Advance(time.Hour - time.Nanosecond)
		s.Refused(task.Conflict, "waiting for the limit to reset").Claim("job")
		s.Advance(time.Nanosecond)
	}
	s.Claim("job").Retry("broke")
	s.Advance(time.Second)
	s.Claim("job").Postpone(time.Second, "the limit to reset")
	s.Advance(time.Second)
	s.Claim("job").Retry("broke")
	s.Advance(2 * time.Second)
	s.Claim("job").Return(tt.Note("at last"))
	s.ExpectValue("job", tt.Note("at last"))
}

func TestAFinishIsChecked(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	job := startJob(s)
	job.Refused(task.Invalid, "needs a delay and a reason").Postpone(0, "nothing")
	job.Refused(task.Invalid, "needs a delay and a reason").Postpone(time.Second, "")
	job.Refused(task.Invalid, "needs a delay and a reason").Finish(&taskv1.FinishRequest{Result: &taskv1.FinishRequest_Postpone{
		Postpone: &taskv1.Postponement{Delay: &durationpb.Duration{Nanos: 1_000_000_000}, WaitingFor: "malformed"},
	}})
	job.Refused(task.Invalid, "needs an explanation").Fail(notPossible, "")
	job.Refused(task.Invalid, "needs a reason").Retry("")
	job.Refused(task.Invalid, "needs a result").Finish(&taskv1.FinishRequest{})
	for reason, name := range taskv1.Reason_name {
		switch taskv1.Reason(reason) {
		case taskv1.Reason_REASON_UNSPECIFIED, attemptsUsedUp, cancelled:
			job.Refused(task.Invalid, "cannot report "+name).Fail(taskv1.Reason(reason), "no")
		case dependencyFailed:
			job.Refused(task.Invalid, "needs the name of the child").Fail(dependencyFailed, "no")
		default:
			other := tt.New(t)
			startJob(other).Fail(taskv1.Reason(reason), "because")
			other.ExpectFailure("job", taskv1.Reason(reason), "", "because")
		}
	}
	s.ExpectState(tt.Running, "job")
}

// The answer to a Finish may be lost, so the worker sends it again.
func TestRepeatingAFinishConfirmsIt(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ first, other func(*tt.Attempt) }{
		"value": {
			func(a *tt.Attempt) { a.Return(tt.Note("done")) },
			func(a *tt.Attempt) { a.Return(tt.Note("other")) },
		},
		"value, then another type": {
			func(a *tt.Attempt) { a.Return(tt.Note("done")) },
			func(a *tt.Attempt) { a.Return(tt.Yes) },
		},
		"handoff": {
			func(a *tt.Attempt) { a.HandOff("child") },
			func(a *tt.Attempt) { a.HandOff("other") },
		},
		"failure": {
			func(a *tt.Attempt) { a.Fail(notPossible, "no map") },
			func(a *tt.Attempt) { a.Fail(notPossible, "no road") },
		},
		"failure, then another reason": {
			func(a *tt.Attempt) { a.Fail(notPossible, "no map") },
			func(a *tt.Attempt) { a.Fail(invalidInput, "no map") },
		},
		"failure, then a value": {
			func(a *tt.Attempt) { a.Fail(notPossible, "no map") },
			func(a *tt.Attempt) { a.Return(tt.Note("done")) },
		},
		"failure, then a retry for the same reason": {
			func(a *tt.Attempt) { a.Fail(notPossible, "no map") },
			func(a *tt.Attempt) { a.Retry("no map") },
		},
		"retry": {
			func(a *tt.Attempt) { a.Retry("offline") },
			func(a *tt.Attempt) { a.Retry("out of disk") },
		},
		"retry, then a postponement for the same reason": {
			func(a *tt.Attempt) { a.Retry("offline") },
			func(a *tt.Attempt) { a.Postpone(time.Minute, "offline") },
		},
		"postponement": {
			func(a *tt.Attempt) { a.Postpone(time.Minute, "a limit") },
			func(a *tt.Attempt) { a.Postpone(time.Minute, "another limit") },
		},
		"postponement, then a longer one": {
			func(a *tt.Attempt) { a.Postpone(time.Minute, "a limit") },
			func(a *tt.Attempt) { a.Postpone(time.Hour, "a limit") },
		},
		"invalid value": {
			func(a *tt.Attempt) { a.Return(tt.Yes) },
			func(a *tt.Attempt) { a.Return(tt.Note("valid")) },
		},
		"invalid value, then another one": {
			func(a *tt.Attempt) { a.Return(tt.Yes) },
			func(a *tt.Attempt) { a.Return(tt.No) },
		},
		"value, then a failure": {
			func(a *tt.Attempt) { a.Return(tt.Note("done")) },
			func(a *tt.Attempt) { a.Fail(notPossible, "") },
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := tt.New(t)
			job := startJob(s)
			job.Submit("child", tt.Look("child"))
			job.Submit("other", tt.Look("other"))
			c.first(job)
			s.Advance(time.Hour)
			c.first(job)
			c.other(job.Refused(task.Conflict, "is over"))
		})
	}
}

func TestAFinishIsConfirmedWhateverHappenedSince(t *testing.T) {
	t.Parallel()
	for name, finish := range map[string]func(*tt.Attempt){
		"retry":         func(a *tt.Attempt) { a.Retry("offline") },
		"postponement":  func(a *tt.Attempt) { a.Postpone(time.Second, "a limit") },
		"invalid value": func(a *tt.Attempt) { a.Return(tt.Yes) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := tt.New(t)
			first := startJob(s)
			finish(first)
			s.Advance(time.Minute)
			s.Claim("job")
			finish(first)
			s.ExpectState(tt.Running, "job")
			s.Cancel("job", "stop")
			finish(first)
			s.ExpectState(tt.Cancelled, "job")
		})
	}
}

// A result that arrives late must not be confirmed because the task happens to
// have ended in a similar way by other means.
func TestOnlyAnAcceptedFinishIsConfirmed(t *testing.T) {
	t.Parallel()
	t.Run("the child's outcome was forwarded", func(t *testing.T) {
		t.Parallel()
		s := tt.New(t)
		job := startJob(s)
		job.Submit("child", tt.Look("child"))
		job.HandOff("child")
		child := s.Claim("job/child")
		child.Return(tt.Note("done"))
		job.HandOff("child")
		job.Refused(task.Conflict, "is over").Return(tt.Note("done"))
		child.Return(tt.Note("done"))
	})
	t.Run("the child's failure was forwarded", func(t *testing.T) {
		t.Parallel()
		s := tt.New(t)
		job := startJob(s)
		job.Submit("child", tt.Look("child"))
		job.HandOff("child")
		fail(s, "job/child")
		job.HandOff("child")
		job.Refused(task.Conflict, "is over").Fail(notPossible, "no map")
	})
	t.Run("the rules gave up", func(t *testing.T) {
		t.Parallel()
		s := tt.New(t)
		s.Submit("job", tt.Look("rail"))
		var last *tt.Attempt
		for range 3 {
			s.Advance(time.Minute)
			last = s.Claim("job")
			last.Retry("broke")
		}
		last.Retry("broke")
		last.Refused(task.Conflict, "is over").Retry("something else")
		last.Refused(task.Conflict, "is over").Fail(attemptsUsedUp, s.Task("job").Outcome.GetFailure().Explanation)
	})
	t.Run("a view was reused", func(t *testing.T) {
		t.Parallel()
		s := tt.New(t)
		s.StoreView(tt.Look("x"), tt.Note("known"))
		job := startJob(s)
		job.Submit("look", tt.Look("x"))
		job.Lease = &taskv1.Lease{Task: "job/look"}
		job.Refused(task.Conflict, "is over").Return(tt.Note("known"))
	})
	t.Run("a person answered", func(t *testing.T) {
		t.Parallel()
		s := tt.New(t)
		job := startJob(s)
		job.Submit("ask", tt.Review("ok?"))
		s.Answer("job/ask", "dave", tt.Yes)
		job.Lease = &taskv1.Lease{Task: "job/ask", Attempt: 1}
		job.Refused(task.Conflict, "is over").Return(tt.Yes)
	})
	t.Run("the attempt expired", func(t *testing.T) {
		t.Parallel()
		s := tt.New(t)
		job := startJob(s)
		s.Advance(tt.Lease)
		s.Cancel("job", "stop")
		over := job.Refused(task.Conflict, "is over")
		over.Return(tt.Note("done"))
		over.Finish(&taskv1.FinishRequest{})
	})
	t.Run("the task was cancelled", func(t *testing.T) {
		t.Parallel()
		s := tt.New(t)
		job := startJob(s)
		s.Cancel("job", "stop")
		job.Refused(task.Conflict, "is over").Return(tt.Note("done"))
		job.Refused(task.Conflict, "is over").Submit("child", tt.Look("x"))
		s.ExpectAttempts("job", tt.AttemptCancelled)
	})
}

func TestAnOfferMustMatchTheContract(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	s.Submit("job", tt.Look("rail"))
	claim := func(contract string, version int32, cost int64) task.Command {
		return task.Claim{Task: "job", Worker: "w", Offer: &taskv1.Offer{Contract: contract, ContractVersion: version,
			Implementation: "test", ImplementationVersion: "1", MaxMicrodollars: cost}}
	}
	name := s.Task("job").Contract
	s.Refused(task.Conflict, "needs "+name+" version 1").Do(claim(name, 2, 0))
	s.Refused(task.Conflict, "needs "+name+" version 1").Do(claim("other", 1, 0))
	s.Refused(task.Invalid, "cannot be negative").Do(claim(name, 1, -1))
	s.Refused(task.NotFound, "no task").Claim("missing")
	for _, unnamed := range []*taskv1.Offer{
		nil,
		{Contract: name, ContractVersion: 1, Implementation: "test"},
		{Contract: name, ContractVersion: 1, ImplementationVersion: "1"},
	} {
		s.Refused(task.Invalid, "name and version of an implementation").Do(task.Claim{Task: "job", Worker: "w", Offer: unnamed})
	}
	s.Do(claim(name, 1, 0))
	s.Refused(task.Conflict, "not waiting for a worker").Do(claim(name, 1, 0))
}

func TestAPersonAnswersOnce(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	job := startJob(s)
	job.Submit("ask", tt.Review("publish?"))
	s.Refused(task.Conflict, "not waiting for a worker").Claim("job/ask")
	s.Advance(30 * time.Second)
	s.Refused(task.Invalid, "the contract needs").Answer("job/ask", "dave", tt.Note("yes"))
	s.Refused(task.Invalid, "who gave it").Answer("job/ask", "", tt.No)
	s.Answer("job/ask", "dave", tt.No)
	s.ExpectValue("job/ask", tt.No)
	s.ExpectAttempts("job/ask", tt.AttemptSucceeded)
	s.Answer("job/ask", "dave", tt.No)
	s.Refused(task.Conflict, "cannot be answered now").Answer("job/ask", "dave", tt.Yes)
	s.Refused(task.Conflict, "cannot be answered now").Answer("job/ask", "ann", tt.No)
	s.Refused(task.Conflict, "under version 1 of its contract, not 2").Do(
		task.Answer{Task: "job/ask", By: "dave", ContractVersion: 2, Value: tt.Pack(tt.No)})
	s.ExpectValue("job/ask", tt.No)
	s.Refused(task.NotFound, "no task").Answer("missing", "dave", tt.Yes)
	s.Refused(task.Invalid, "not waiting for a person").Answer("job", "dave", tt.Note("x"))
}

func TestAPersonHasNoDeadline(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	s.Submit("ask", tt.Review("publish?"))
	s.Advance(1000 * time.Hour)
	s.Answer("ask", "dave", tt.Yes)
	s.ExpectValue("ask", tt.Yes)
}

func TestAnAnswerAfterCancellationIsRefused(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	s.Submit("ask", tt.Review("publish?"))
	s.Cancel("ask", "not needed")
	s.Refused(task.Conflict, "cannot be answered now").Answer("ask", "dave", tt.Yes)
}

func TestAQuestionIsAnsweredOnlyWhenItsEvidenceIsComplete(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	job := startJob(s)
	job.Submit("look", tt.Look("rail"))
	job.Submit("ask", tt.Any(writing+"Review", &testingv1.ReviewRequest{}).Fill("note", "look"))
	s.Refused(task.Conflict, "cannot be answered now").Answer("job/ask", "dave", tt.Yes)
	complete(s, "job/look", "seen")
	s.ExpectInput("job/ask", &testingv1.ReviewRequest{Note: tt.Note("seen")})
	s.Answer("job/ask", "dave", tt.Yes)
}

func TestNothingIsSpentWithoutACap(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	s.Submit("job", tt.Study("rail"))
	s.Refused(task.Conflict, "held by its budget").ClaimCosting("job", 1)
	s.Claim("job").Return(tt.Note("for free"))
}

func TestATaskSaysWhichPriceItWaitsFor(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	expect := func(want int64) {
		t.Helper()
		if got := s.Task("job").UnaffordableMicrodollars; got != want {
			t.Fatalf("the task waits for %d, want %d", got, want)
		}
	}
	s.Submit("job", tt.Study("rail").Cap(100))
	first := s.ClaimCosting("job", 60)
	first.Postpone(time.Second, "a limit")
	s.Refused(task.Conflict, "waiting for a limit").ClaimCosting("job", 90)
	expect(0)
	s.Advance(time.Minute)
	s.Refused(task.Conflict, "held by its budget").ClaimCosting("job", 70)
	expect(70)
	s.Refused(task.Conflict, "held by its budget").ClaimCosting("job", 50)
	expect(50)
	s.Refused(task.Conflict, "held by its budget").ClaimCosting("job", 80)
	expect(50)
	first.Spent(55)
	expect(50)
	s.Claim("job").Postpone(time.Second, "another look")
	expect(0)
	s.Advance(time.Minute)
	s.Refused(task.Conflict, "held by its budget").ClaimCosting("job", 50)
	expect(50)
}

func TestAPriceIsForgottenIfAnOlderProgramMovedTheTaskOn(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	s.Submit("job", tt.Study("rail").Cap(100))
	s.Claim("job")
	tree := task.NewTree(s.Tasks()...)
	tree.Task("job").UnaffordableMicrodollars = 200
	if _, err := task.Apply(tree, task.Expire{}, task.Env{Now: time.Unix(0, 0)}); err != nil {
		t.Fatal(err)
	}
	if got := tree.Task("job").UnaffordableMicrodollars; got != 0 {
		t.Errorf("a running task waits for %d", got)
	}
}

func TestAPriceIsKeptIfTheSameCommandMadeALowerOneAffordable(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	s.Submit("job", tt.Study("rail").Cap(100))
	job := s.Claim("job")
	job.Submit("a", tt.Study("a"))
	job.Submit("b", tt.Study("b"))
	s.ClaimCosting("job/a", 60).Spent(10)
	s.Refused(task.Conflict, "held by its budget").ClaimCosting("job/b", 50)
	s.Skip(tt.Lease * 3 / 4)
	job.Renew()
	s.Skip(tt.Lease / 2) // The next command is the first to see that job/a expired.
	s.Refused(task.Conflict, "held by its budget").ClaimCosting("job/b", 95)
	if got := s.Task("job/b").UnaffordableMicrodollars; got != 95 {
		t.Errorf("the task waits for %d, want 95", got)
	}
}

func TestATaskNoLongerWaitsOnceThereIsEnoughLeft(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	s.Submit("job", tt.Study("rail").Cap(100))
	first := s.ClaimCosting("job", 60)
	first.Postpone(time.Second, "a limit")
	s.Advance(time.Minute)
	s.Refused(task.Conflict, "held by its budget").ClaimCosting("job", 50)
	first.Spent(50)
	if got := s.Task("job").UnaffordableMicrodollars; got != 0 {
		t.Errorf("the task waits for %d, although 50 is left", got)
	}
}

func TestOnlyContractsThatSpendMayReserveMoney(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	startJob(s).Submit("look", tt.Look("rail"))
	s.Refused(task.Invalid, "does not permit spending").ClaimCosting("job/look", 1)
	if err := s.Claimable("job/look", 1); err == nil {
		t.Error("an offer that costs money is claimable, but claiming it is refused")
	}
	if err := s.Claimable("job/look", 0); err != nil {
		t.Errorf("a free offer is not claimable: %v", err)
	}
}

func TestDescendantsShareTheBudget(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	job := startJob(s)
	job.Submit("a", tt.Study("a"))
	job.Submit("b", tt.Study("b"))
	a := s.ClaimCosting("job/a", 60)
	s.ExpectCommitted(60)
	s.Refused(task.Conflict, "may cost 41 and 40 is left").ClaimCosting("job/b", 41)
	if s.Claimable("job/b", 41) == nil || s.Claimable("job/b", 40) != nil {
		t.Error("b should be claimable for 40, but not for 41")
	}
	// It has 60 until it ends, even if it says that it needs no more than 30.
	a.Spent(30)
	s.ExpectCommitted(60)
	s.Refused(task.Conflict, "40 is left").ClaimCosting("job/b", 41)
	a.Return(tt.Note("A"))
	s.ExpectCommitted(30)
	s.ClaimCosting("job/b", 70)
	s.ExpectCommitted(100)
}

func TestUnknownSpendingCountsUntilItIsReported(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(*tt.Scheduler, *tt.Attempt){
		"expired":   func(s *tt.Scheduler, _ *tt.Attempt) { s.Advance(tt.Lease) },
		"broken":    func(_ *tt.Scheduler, a *tt.Attempt) { a.Retry("broke") },
		"postponed": func(_ *tt.Scheduler, a *tt.Attempt) { a.Postpone(time.Second, "a limit") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := tt.New(t)
			s.Submit("job", tt.Study("rail").Cap(100))
			first := s.ClaimCosting("job", 60)
			end(s, first)
			s.Advance(time.Minute)
			s.ExpectState(tt.Ready, "job")
			s.Refused(task.Conflict, "held by its budget").ClaimCosting("job", 60)
			first.Spent(40)
			second := s.ClaimCosting("job", 60)
			s.ExpectCommitted(100)
			second.Return(tt.Note("done"))
			second.Spent(0)
			s.ExpectCommitted(40)
		})
	}
}

func TestUnknownSpendingCountsAfterTheTaskEnds(t *testing.T) {
	t.Parallel()
	for name, end := range map[string]func(*tt.Attempt){
		"succeeded":  func(a *tt.Attempt) { a.Return(tt.Note("done")) },
		"failed":     func(a *tt.Attempt) { a.Fail(notPossible, "no map") },
		"handed off": func(a *tt.Attempt) { a.Submit("child", tt.Look("x")); a.HandOff("child") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := tt.New(t)
			s.Submit("job", tt.Study("rail").Cap(100))
			job := s.ClaimCosting("job", 60)
			end(job)
			s.ExpectCommitted(60)
			job.Spent(5)
			s.ExpectCommitted(5)
		})
	}
}

// What is recorded must be enough to explain afterwards who did what.
func TestAttemptsRecordWhoHowAndWhen(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	began := timestamppb.New(s.Now())
	s.Submit("job", tt.Study("rail").Cap(100))
	s.Do(task.Claim{Task: "job", Worker: "ann", Offer: &taskv1.Offer{
		Contract: writing + "Study", ContractVersion: 1, Implementation: "pen", ImplementationVersion: "v2", MaxMicrodollars: 60,
		Build: "0123abc",
	}})
	s.Advance(time.Second)
	reported := timestamppb.New(s.Now())
	usage := &taskv1.Usage{Microdollars: 7, InputTokens: 8, OutputTokens: 9}
	s.Do(task.ReportUsage{Lease: &taskv1.Lease{Task: "job", Attempt: 1}, Usage: usage})
	s.Advance(tt.Lease)
	s.Do(task.ReportUsage{Lease: &taskv1.Lease{Task: "job", Attempt: 1}, Usage: usage}) // The answer was lost.
	s.Submit("job", tt.Study("rail").Cap(100))
	expectAttempt(t, s.Task("job").Attempts[0], &taskv1.Attempt{
		Number: 1, Worker: "ann", Implementation: "pen", ImplementationVersion: "v2", State: tt.AttemptExpired,
		StartedAt: began, Deadline: timestamppb.New(began.AsTime().Add(tt.Lease)), EndedAt: timestamppb.New(s.Now()),
		Explanation: "attempt 1 by ann ran out of time", ReservedMicrodollars: 60, Usage: usage,
		Build: "0123abc", UsageReportedAt: reported,
	})
	if got := s.Task("job").SubmittedAt; !proto.Equal(got, began) {
		t.Errorf("submitted at %v, want %v", got, began)
	}

	other := tt.New(t)
	other.Submit("ask", tt.Review("ok?"))
	other.Answer("ask", "dave", tt.Yes)
	at := timestamppb.New(other.Now())
	expectAttempt(t, other.Task("ask").Attempts[0], &taskv1.Attempt{
		Number: 1, Worker: "dave", Implementation: "person", ImplementationVersion: "1", State: tt.AttemptSucceeded, StartedAt: at, EndedAt: at,
	})
}

// A worker from before commits were recorded offers none, and works as before.
func TestAWorkerThatNamesNoCommitStillFinishes(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	s.Submit("job", tt.Study("rail"))
	s.Claim("job").Return(tt.Note("done"))
	if got := s.Task("job").Attempts[0].Build; got != "" {
		t.Errorf("the attempt names the commit %q, want none", got)
	}
}

// An answer is kept whatever its worker says about itself. What is too long or
// too much is dropped, so that records stay small.
func TestARecordOfAWorkerIsBounded(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	s.Submit("job", tt.Study("rail").Cap(100))
	long, fits := strings.Repeat("a", 201), strings.Repeat("a", 200)
	s.Do(task.Claim{Task: "job", Worker: "ann", Offer: &taskv1.Offer{
		Contract: writing + "Study", ContractVersion: 1, Implementation: "pen", ImplementationVersion: "1",
		Build: strings.Repeat("b", 101),
	}})

	many := append([]string{long, fits}, slices.Repeat([]string{"m"}, 20)...)
	s.Do(task.Finish{Request: &taskv1.FinishRequest{
		Lease:  &taskv1.Lease{Task: "job", Attempt: 1},
		Result: &taskv1.FinishRequest_Value{Value: tt.Pack(tt.Note("done"))},
		Models: many,
	}})

	attempt := s.Task("job").Attempts[0]
	kept := append([]string{fits}, slices.Repeat([]string{"m"}, 15)...)
	if attempt.State != tt.AttemptSucceeded || attempt.Build != "unknown" || !slices.Equal(attempt.Models, kept) {
		t.Errorf("the attempt is %s, names the commit %q, and the models %q", attempt.State, attempt.Build, attempt.Models)
	}
}

// A refusal is saved like any other command, so names that came with it would stay.
func TestARefusedResultNamesNoModels(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	s.Submit("job", tt.Look("x"))
	job := s.Claim("job")

	job.Refused(task.Invalid, "needs a result").Finish(&taskv1.FinishRequest{Models: []string{"m"}})

	if models := s.Task("job").Attempts[0].Models; len(models) != 0 {
		t.Errorf("the attempt names the models %q, want none", models)
	}
}

// A server from before this time was recorded stored usage without it. A
// repeat of that report is not when the usage first arrived.
func TestARepeatedReportDoesNotDateOlderUsage(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	s.Submit("job", tt.Study("rail").Cap(100))
	job := s.ClaimCosting("job", 60)
	job.Spent(10)
	s.Rewrite("job", func(stored *taskv1.Task) { stored.Attempts[0].UsageReportedAt = nil })
	job.Spent(10)
	if at := s.Task("job").Attempts[0].UsageReportedAt; at != nil {
		t.Errorf("the usage is dated %v, want no time", at.AsTime())
	}
}

func expectAttempt(t *testing.T, got, want *taskv1.Attempt) {
	t.Helper()
	if !proto.Equal(got, want) {
		t.Errorf("the attempt is\n{%v}, want\n{%v}", got, want)
	}
}

func TestAClaimNamesItsWorker(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	s.Submit("job", tt.Look("rail"))
	s.Refused(task.Invalid, "name of the worker").Do(task.Claim{Task: "job", Offer: &taskv1.Offer{
		Contract: writing + "Look", ContractVersion: 1, Implementation: "test", ImplementationVersion: "1",
	}})
}

func TestARetryWithinTheBudgetNeedsNoReport(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	s.Submit("job", tt.Study("rail").Cap(100))
	s.ClaimCosting("job", 50)
	s.Advance(tt.Lease)
	s.Advance(time.Second)
	s.ClaimCosting("job", 50)
	s.ExpectCommitted(100)
}

func TestUsageIsReportedOnceEvenAfterTheTaskEnded(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	s.Submit("job", tt.Study("rail").Cap(100))
	job := s.ClaimCosting("job", 60)
	s.Cancel("job", "stop")
	s.ExpectCommitted(60)
	job.Refused(task.Invalid, "cannot be negative").Spent(-1)
	s.Refused(task.Invalid, "needs a cost").Do(task.ReportUsage{Lease: job.Lease})
	for _, wrong := range []*taskv1.Usage{{InputTokens: -1}, {OutputTokens: -1}} {
		s.Refused(task.Invalid, "cannot be negative").Do(task.ReportUsage{Lease: job.Lease, Usage: wrong})
	}
	job.Spent(10)
	job.Spent(10)
	job.Refused(task.Conflict, "already reported a different cost").Spent(11)
	s.ExpectCommitted(10)
	for _, number := range []int32{-1, 0, 2} {
		job.Lease = &taskv1.Lease{Task: "job", Attempt: number}
		job.Refused(task.NotFound, "no attempt").Spent(10)
	}
}

// The rules cannot stop a call that costs more than its bound, but they can
// stop the next one.
func TestSpendingBeyondTheReservationHoldsTheRest(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	job := startJob(s)
	for _, key := range []string{"a", "b", "c"} {
		job.Submit(key, tt.Study(key))
	}
	a, b := s.ClaimCosting("job/a", 10), s.ClaimCosting("job/b", 10)
	a.Spent(150)
	s.Refused(task.Conflict, "-60 is left").ClaimCosting("job/c", 1)
	b.Spent(math.MaxInt64)
	s.ExpectCommitted(math.MaxInt64)
	s.Refused(task.Conflict, "held by its budget").ClaimCosting("job/c", 1)
	s.Claim("job/c").Return(tt.Note("free"))
}

func TestTheLargestPossibleCostIsRecorded(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	s.Submit("job", tt.Study("rail").Cap(100))
	s.ClaimCosting("job", 10).Spent(math.MaxInt64)
	s.ExpectCommitted(math.MaxInt64)
}

// Leases of an owner and its child may be found to have expired together. If
// the owner has now used up its attempts, the child is not needed any more.
func TestWhenAnOwnerGivesUpItsExpiredChildIsNotRetried(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	startJob(s).Retry("broke")
	s.Advance(time.Minute)
	s.Claim("job").Retry("broke")
	s.Advance(time.Minute)
	s.Claim("job").Submit("child", tt.Study("x"))
	s.ClaimCosting("job/child", 10)
	s.Advance(tt.Lease)
	s.ExpectFailure("job", attemptsUsedUp, "", "ran out of time")
	s.ExpectFailure("job/child", cancelled, "job", "owner")
	s.ExpectAttempts("job/child", tt.AttemptCancelled)
	s.ExpectCommitted(10)
}

func TestATaskEndsOnceNothingIsLeftToPayForIt(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	s.Submit("job", tt.Study("rail").Cap(100))
	giveUp := task.GiveUp{Task: "job"}
	refused := func() {
		t.Helper()
		s.Refused(task.Conflict, "may still be done").Do(giveUp)
	}
	refused() // Nothing waits for a price.
	first := s.ClaimCosting("job", 60)
	first.Postpone(time.Second, "a limit")
	s.Advance(time.Minute)
	s.Refused(task.Conflict, "held by its budget").ClaimCosting("job", 50)
	refused() // What the first attempt reserved may come back.
	first.Spent(60)
	refused() // Something is left for a cheaper offer.
	second := s.ClaimCosting("job", 40)
	second.Postpone(time.Second, "a limit")
	s.Advance(time.Minute)
	s.Refused(task.Conflict, "held by its budget").ClaimCosting("job", 1)
	refused()
	second.Spent(40)
	s.Refused(task.Conflict, "held by its budget").ClaimCosting("job", 1)
	s.Do(giveUp)
	s.ExpectFailure("job", taskv1.Reason_REASON_BUDGET_EXHAUSTED, "", "cap is used up")
	s.Refused(task.NotFound, "no task").Do(task.GiveUp{Task: "nothing"})
}

func TestATaskWithoutACapIsNotGivenUp(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	s.Submit("job", tt.Study("rail"))
	s.Refused(task.Conflict, "held by its budget").ClaimCosting("job", 1)
	s.Refused(task.Conflict, "may still be done").Do(task.GiveUp{Task: "job"})
}

// priceWait is how long a cheaper worker has before a task is given up.
const priceWait = 15 * time.Minute

// tooDear returns a task that has 40 of its cap left and waits for a price of 50
// that was first refused now, as a server records it. Its one attempt reserved 60.
func tooDear(s *tt.Scheduler) {
	s.Submit("job", tt.Study("rail").Cap(100))
	first := s.ClaimCosting("job", 60)
	first.Postpone(time.Second, "a limit")
	s.Advance(time.Minute)
	first.Spent(60)
	s.Refused(task.Conflict, "held by its budget").ClaimCosting("job", 50)
	s.Rewrite("job", func(stored *taskv1.Task) { stored.UnaffordableSince = timestamppb.New(s.Now()) })
}

func TestATaskEndsOnceACheaperWorkerHasHadItsTime(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	tooDear(s)
	giveUp := task.GiveUp{Task: "job"}
	s.Advance(priceWait - time.Nanosecond)
	s.Refused(task.Conflict, "may still be done").Do(giveUp)
	s.Advance(time.Nanosecond)
	s.Do(giveUp)
	s.ExpectFailure("job", taskv1.Reason_REASON_BUDGET_EXHAUSTED, "",
		"only $0.000040 was left of the cap, and the lowest price of an attempt was $0.000050")
	if since := s.Task("job").UnaffordableSince; since != nil {
		t.Errorf("a failed task still waits since %v", since.AsTime())
	}
	s.Refused(task.Conflict, "may still be done").Do(giveUp) // Another server was as quick.
}

// A price that the month refused and the cap cannot pay is no reason to wait.
func TestAPriceBeyondTheCapIsNotWaitedFor(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	tooDear(s)
	s.Rewrite("job", func(stored *taskv1.Task) { stored.MonthlyHeldMicrodollars = 45 })
	s.MonthlyBudget(89) // The attempt spent 60 of it, so 29 are left.
	s.Advance(priceWait)
	s.Do(task.GiveUp{Task: "job"})
	s.ExpectFailure("job", taskv1.Reason_REASON_BUDGET_EXHAUSTED, "",
		"only $0.000040 was left of the cap, and the lowest price of an attempt was $0.000045")
}

func TestTheWaitForACheaperWorkerCountsFromTheEndOfAPause(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	tooDear(s)
	s.Rewrite("job", func(stored *taskv1.Task) { stored.NotBefore = timestamppb.New(s.Now().Add(time.Hour)) })
	s.Advance(time.Hour + priceWait - time.Nanosecond)
	s.Refused(task.Conflict, "may still be done").Do(task.GiveUp{Task: "job"})
	s.Advance(time.Nanosecond)
	s.Do(task.GiveUp{Task: "job"})
	s.ExpectState(tt.Failed, "job")
}

func TestATaskThatMayStillBeDoneOutlivesItsWait(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*tt.Scheduler){
		"a cheaper worker takes it": func(s *tt.Scheduler) { s.ClaimCosting("job", 40) },
		"the month's budget holds it": func(s *tt.Scheduler) {
			s.Rewrite("job", func(stored *taskv1.Task) { stored.MonthlyHeldMicrodollars = 30 })
			s.MonthlyBudget(89) // The attempt spent 60 of it, so 29 are left.
		},
		"an older server refused it": func(s *tt.Scheduler) {
			s.Rewrite("job", func(stored *taskv1.Task) { stored.UnaffordableSince = nil })
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := tt.New(t)
			tooDear(s)
			change(s)
			s.Advance(priceWait)
			s.Refused(task.Conflict, "may still be done").Do(task.GiveUp{Task: "job"})
		})
	}
}

func TestATaskIsNotGivenUpWhileMoneyMayComeBack(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	s.Submit("job", tt.Study("rail").Cap(100))
	first := s.ClaimCosting("job", 60)
	first.Postpone(time.Second, "a limit")
	s.Advance(time.Minute)
	s.Refused(task.Conflict, "held by its budget").ClaimCosting("job", 50)
	s.Rewrite("job", func(stored *taskv1.Task) { stored.UnaffordableSince = timestamppb.New(s.Now()) })
	s.Advance(priceWait)
	s.Refused(task.Conflict, "may still be done").Do(task.GiveUp{Task: "job"})
	first.Spent(10)
	s.Refused(task.Conflict, "may still be done").Do(task.GiveUp{Task: "job"})
	if got := s.Task("job"); got.UnaffordableMicrodollars != 0 || got.UnaffordableSince != nil {
		t.Errorf("a task that can be paid for still waits: {%v}", got)
	}
}

// An older server can move a task on, record a new price, and keep the time of
// the wait before. That time must not count.
func TestATimeFromBeforeAnAttemptDoesNotCount(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	before := s.Now()
	tooDear(s)
	s.Rewrite("job", func(stored *taskv1.Task) { stored.UnaffordableSince = timestamppb.New(before.Add(-time.Hour)) })
	s.Refused(task.Conflict, "may still be done").Do(task.GiveUp{Task: "job"})
	if since := s.Task("job").UnaffordableSince; since != nil {
		t.Errorf("the task still waits since %v", since.AsTime())
	}
}

// No worker could take the task while work was stopped.
func TestTheWaitForACheaperWorkerCountsFromTheLastStart(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	tooDear(s)
	tree := task.NewTree(s.Tasks()...)
	started := s.Now().Add(time.Hour)
	giveUp := func(after time.Duration) error {
		_, err := task.Apply(tree, task.GiveUp{Task: "job"}, task.Env{Now: started.Add(after), Started: func() time.Time { return started }})
		return err
	}
	if err := giveUp(priceWait - time.Nanosecond); err == nil {
		t.Error("the task was given up before a cheaper worker had its time")
	}
	if err := giveUp(priceWait); err != nil {
		t.Errorf("the task was not given up: %v", err)
	}
}

// The wait begins when a price is first refused, however long the task was
// ready before, and a lower price does not begin it anew.
func TestAPriceIsDatedWhenItIsFirstRefused(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	s.Submit("job", tt.Study("rail").Cap(100))
	tree := task.NewTree(s.Tasks()...)
	first := s.Now().Add(time.Hour)
	apply := func(command task.Command, after time.Duration) error {
		_, err := task.Apply(tree, command, task.Env{Now: first.Add(after), DatePrices: true})
		return err
	}
	refuse := func(after time.Duration, price int64, since time.Duration, lowest int64) {
		t.Helper()
		err := apply(task.Claim{Task: "job", Worker: "ann", Offer: &taskv1.Offer{
			Contract: writing + "Study", ContractVersion: 1, Implementation: "pen", ImplementationVersion: "1", MaxMicrodollars: price,
		}}, after)
		if !errors.Is(err, task.ErrUnaffordable) {
			t.Fatalf("the claim returned %v", err)
		}
		got := tree.Task("job")
		if got.UnaffordableMicrodollars != lowest || !got.UnaffordableSince.AsTime().Equal(first.Add(since)) {
			t.Errorf("the task waits for %d since %v, want %d since %v", got.UnaffordableMicrodollars, got.UnaffordableSince.AsTime(), lowest, first.Add(since))
		}
	}
	refuse(0, 300, 0, 300)
	if err := apply(task.GiveUp{Task: "job"}, priceWait-time.Nanosecond); err == nil {
		t.Error("the task was given up before a cheaper worker had its time")
	}
	refuse(time.Minute, 200, 0, 200)
	// As a server from before the time was recorded leaves it.
	tree.Task("job").UnaffordableSince = nil
	refuse(2*time.Minute, 250, 2*time.Minute, 200)
	if err := apply(task.GiveUp{Task: "job"}, 2*time.Minute+priceWait); err != nil {
		t.Errorf("the task was not given up: %v", err)
	}
}
