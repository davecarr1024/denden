package work_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/durationpb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	testingv1 "github.com/davecarr1024/denden/gen/denden/testing/v1"
	"github.com/davecarr1024/denden/internal/build"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

func TestACallThatBreaksOffIsMadeAgain(t *testing.T) {
	for _, method := range []string{"Claim", "Submit", "Get", "Finish"} {
		t.Run(method, func(t *testing.T) {
			simulate(t, func(_ *testing.T, o *worktest.Office) {
				parent := askStudy(o, "parent")
				// A lost connection has no code of its own.
				o.Tasks.Next(method, worktest.TimedOut, worktest.Refused(connect.CodeUnknown))
				o.Worker("w", echo(), study(func(ctx context.Context, task *work.Task, _ *testingv1.StudyRequest) (noteResult, error) {
					found, err := lookAndAwait(ctx, task, "child")
					if err != nil {
						return noteResult{}, err
					}
					return work.Return(found)
				})).Start()

				o.Ended(parent.ID)
				o.ExpectNote(parent, "child")
				o.ExpectAttempts(parent.ID, succeeded)
				o.ExpectAttempts(parent.ID+"/child", succeeded)
			})
		})
	}
}

func TestAnErrorThatIsNotTextStillEndsTheAttempt(t *testing.T) {
	const bad, readable = "bad \xff byte", "bad \uFFFD byte"
	for _, test := range []struct {
		name string
		err  error
		read func(*taskv1.Task) string
	}{
		{"an error", errors.New(bad), func(t *taskv1.Task) string { return t.Attempts[0].Explanation }},
		{"a failure", &work.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: bad},
			func(t *taskv1.Task) string { return t.Outcome.GetFailure().GetExplanation() }},
		{"a postponement", &work.Postponement{Delay: time.Hour, WaitingFor: bad},
			func(t *taskv1.Task) string { return t.WaitingFor }},
	} {
		t.Run(test.name, func(t *testing.T) {
			simulate(t, func(t *testing.T, o *worktest.Office) {
				asked := askLook(o, "bad")
				o.Worker("w", look(func(context.Context, *work.Task, *testingv1.LookRequest) (noteResult, error) {
					return noteResult{}, test.err
				})).Start()

				ended := o.Until(asked.ID, "tried", func(t *taskv1.Task) bool {
					return len(t.Attempts) > 0 && t.Attempts[0].EndedAt != nil
				})
				if got := test.read(ended); !strings.Contains(got, readable) {
					t.Errorf("explanation is %q, want it to contain %q", got, readable)
				}
			})
		})
	}
}

func TestAKeyThatIsNotTextBreaksTheAttempt(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		asked := askStudy(o, "parent")
		o.Worker("w", study(func(ctx context.Context, task *work.Task, _ *testingv1.StudyRequest) (noteResult, error) {
			return work.HandOff(work.Submit(ctx, task, "\xff", worktest.Look, &testingv1.LookRequest{}))
		})).Start()

		_, err := worktest.Await(o, asked)

		expectError(t, err, "gave up after 3 attempts: attempt 3 broke: submit \uFFFD: internal: ")
	})
}

func TestARefusedResultBreaksTheAttempt(t *testing.T) {
	for _, code := range []connect.Code{connect.CodeInvalidArgument, connect.CodeResourceExhausted} {
		t.Run(code.String(), func(t *testing.T) {
			simulate(t, func(t *testing.T, o *worktest.Office) {
				asked := askLook(o, "asked")
				o.Tasks.Next("Finish", worktest.Refused(code), worktest.Unavailable)
				o.Worker("w", echo()).Start()

				o.ExpectNote(asked, "asked")
				attempts := o.ExpectAttempts(asked.ID, failed, succeeded)
				if want := "the scheduler refused the result: " + code.String() + ": no"; !strings.Contains(attempts[0].Explanation, want) {
					t.Errorf("explanation is %q, want it to contain %q", attempts[0].Explanation, want)
				}
			})
		})
	}
}

func TestAResultIsStillReportedAfterTheGracePeriod(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		asked := askLook(o, "asked")
		w := o.Worker("w", echo())
		finishing := make(chan bool)
		o.Tasks.Next("Finish", func(ctx context.Context, _ func() error) error {
			w.Stop()
			close(finishing)
			// The server goes away until just after the grace period.
			select {
			case <-ctx.Done():
			case <-time.After(w.Grace + time.Millisecond):
			}
			return worktest.Unavailable(ctx, nil)
		})
		w.Start()

		receive(t, "the worker to finish", finishing)
		w.Wait()

		o.ExpectAttempts(asked.ID, succeeded)
	})
}

func TestARenewalThatIsRefusedDoesNotHideAnAcceptedResult(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		askLook(o, "asked")
		answered := make(chan error)
		o.Tasks.Next("Finish", func(ctx context.Context, call func() error) error {
			err := call()
			select { // The answer takes longer than the time between renewals.
			case <-ctx.Done():
				err = connect.NewError(connect.CodeCanceled, ctx.Err())
			case <-time.After(lease):
			}
			answered <- err
			return err
		})
		o.Worker("w", echo()).Start()

		if err := receive(t, "the answer", answered); err != nil {
			t.Errorf("the worker stopped listening: %v", err)
		}
		synctest.Wait()
		if warnings := o.Logs.Find("result not accepted", nil); len(warnings) > 0 {
			t.Errorf("logged %v, but the result was accepted", warnings)
		}
	})
}

func TestATaskClaimedDuringAStopIsNotLost(t *testing.T) {
	simulate(t, func(_ *testing.T, o *worktest.Office) {
		asked := askLook(o, "asked")
		w := o.Worker("w", echo())
		o.Tasks.Next("Claim", func(ctx context.Context, call func() error) error {
			err := call()
			w.Stop()
			synctest.Wait()
			if ctx.Err() != nil {
				return connect.NewError(connect.CodeCanceled, ctx.Err())
			}
			return err
		})
		w.Start()
		w.Wait()

		o.ExpectAttempts(asked.ID, succeeded)
	})
}

func TestOneUnansweredRenewalDoesNotLoseTheLease(t *testing.T) {
	simulate(t, func(_ *testing.T, o *worktest.Office) {
		asked := askLook(o, "asked")
		o.Tasks.Next("Renew", worktest.Unanswered)
		o.Worker("w", look(func(ctx context.Context, _ *work.Task, _ *testingv1.LookRequest) (noteResult, error) {
			select {
			case <-ctx.Done():
				return noteResult{}, ctx.Err()
			case <-time.After(3 * lease):
				return work.Return(worktest.Note("slow"))
			}
		})).Start()

		o.ExpectNote(asked, "slow")
		o.ExpectAttempts(asked.ID, succeeded)
	})
}

func TestAnAttemptEndsWhenItsLeaseMustHaveExpired(t *testing.T) {
	for name, fault := range map[string]worktest.Fault{
		"unavailable": worktest.Unavailable, "unanswered": worktest.Unanswered,
	} {
		t.Run(name, func(t *testing.T) {
			simulate(t, func(t *testing.T, o *worktest.Office) {
				// The claim takes a while, and the lease may have begun at any
				// time during it.
				o.Tasks.Next("Claim", func(_ context.Context, call func() error) error {
					err := call()
					time.Sleep(lease / 2)
					return err
				})
				o.Tasks.Next("Renew", worktest.Times(10, fault)...)
				askLook(o, "asked")
				claimed, lost := time.Now(), make(chan error, 10)
				o.Worker("w", look(func(ctx context.Context, _ *work.Task, _ *testingv1.LookRequest) (noteResult, error) {
					<-ctx.Done()
					lost <- context.Cause(ctx)
					return noteResult{}, ctx.Err()
				})).Start()

				cause := receive(t, "the context to end", lost)

				if after := time.Since(claimed); after != lease {
					t.Errorf("the context ended after %s, want %s", after, lease)
				}
				if want := "the scheduler no longer accepts this attempt"; cause.Error() != want {
					t.Errorf("cause is %q, want %q", cause, want)
				}
			})
		})
	}
}

func TestACancelledAttemptLearnsOfItAtItsNextRenewal(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		asked, started, ended := askLook(o, "asked"), make(chan bool), make(chan bool)
		o.Worker("w", look(func(ctx context.Context, _ *work.Task, _ *testingv1.LookRequest) (noteResult, error) {
			begun := time.Now()
			close(started)
			<-ctx.Done()
			if after := time.Since(begun); after != lease/3 {
				t.Errorf("the context ended after %s, want %s", after, lease/3)
			}
			close(ended)
			return noteResult{}, ctx.Err()
		})).Start()
		receive(t, "the attempt to start", started)

		o.Cancel(asked.ID)

		receive(t, "the attempt to end", ended)
	})
}

func TestRunWaitsForItsLastRenewal(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		asked := askLook(o, "asked")
		renewing, release := make(chan bool), make(chan bool)
		o.Tasks.Next("Renew", func(ctx context.Context, _ func() error) error {
			close(renewing)
			<-ctx.Done()
			<-release // Even a cancelled call takes a moment to return.
			return ctx.Err()
		})
		w := o.Worker("w", look(func(context.Context, *work.Task, *testingv1.LookRequest) (noteResult, error) {
			<-renewing
			return work.Return(worktest.Note("done"))
		})).Start()

		o.ExpectNote(asked, "done")
		w.Stop()
		synctest.Wait()
		if !w.Running() {
			t.Error("Run returned while a renewal was running")
		}
		close(release)
		w.Wait()
	})
}

// stubborn occupies its slot until told to let go, whatever its context says.
func stubborn(started, letGo chan bool) work.Implementation {
	return look(func(context.Context, *work.Task, *testingv1.LookRequest) (noteResult, error) {
		started <- true
		<-letGo
		return work.Return(worktest.Note("stubborn"))
	})
}

func TestALostAttemptDoesNotWaitForASlot(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		started, letGo, awaited := make(chan bool), make(chan bool), make(chan error, 1)
		defer close(letGo)
		parent := askStudy(o, "parent")
		o.Worker("w", stubborn(started, letGo), study(func(ctx context.Context, task *work.Task, _ *testingv1.StudyRequest) (noteResult, error) {
			_, err := lookAndAwait(ctx, task, "child")
			awaited <- err
			return noteResult{}, err
		})).Start()
		receive(t, "the child to take the only slot", started)

		o.Cancel(parent.ID)

		if err := receive(t, "the parent to stop waiting", awaited); err == nil {
			t.Error("await returned a value, want an error")
		}
	})
}

func TestAStoppedAttemptIsGivenBackWithoutASlot(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		started, letGo := make(chan bool), make(chan bool)
		defer close(letGo)
		parent := askStudy(o, "parent")
		w := o.Worker("w", stubborn(started, letGo), study(func(ctx context.Context, task *work.Task, _ *testingv1.StudyRequest) (noteResult, error) {
			_, err := lookAndAwait(ctx, task, "child")
			return noteResult{}, err
		})).Start()
		receive(t, "the child to take the only slot", started)

		w.Stop()

		o.Until(parent.ID, "given back", func(t *taskv1.Task) bool { return t.State != taskv1.State_STATE_RUNNING })
		o.ExpectAttempts(parent.ID, postponed)
	})
}

// A program that was not told its commit says so, and does not guess.
func TestAnAttemptNamesTheCommitOfItsWorker(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		asked := worktest.Ask(o, "asked", worktest.Look, &testingv1.LookRequest{})
		o.Worker("w", echo()).Start()

		o.Ended(asked.ID)

		if got := o.ExpectAttempts(asked.ID, succeeded)[0].Build; got != build.Unknown {
			t.Errorf("the attempt names the commit %q, want %q", got, build.Unknown)
		}
	})
}

func TestAnswersThatAreLostAreAskedForAgain(t *testing.T) {
	for _, method := range []string{"Submit", "Get", "Finish", "Renew", "ReportUsage"} {
		for name, fault := range map[string]worktest.Fault{
			"before the call": worktest.Unavailable, "after the call": worktest.AnswerLost,
		} {
			t.Run(method+" "+name, func(t *testing.T) {
				simulate(t, func(t *testing.T, o *worktest.Office) {
					parent := askStudy(o, "parent")
					o.Tasks.Next(method, fault)
					o.Worker("w", echo(), study(func(ctx context.Context, task *work.Task, _ *testingv1.StudyRequest) (noteResult, error) {
						if err := task.ReportUsage(ctx, &taskv1.Usage{InputTokens: 7}); err != nil {
							return noteResult{}, err
						}
						if _, err := lookAndAwait(ctx, task, "child"); err != nil {
							return noteResult{}, err
						}
						<-time.After(2 * lease) // Long enough to need renewals.
						return work.HandOff(submitLook(ctx, task, "child"))
					})).Start()

					o.ExpectNote(parent, "child")
					attempts := o.ExpectAttempts(parent.ID, handedOff)
					o.ExpectAttempts(parent.ID+"/child", succeeded)
					if got := attempts[0].Usage.GetInputTokens(); got != 7 {
						t.Errorf("reported %d input tokens, want 7", got)
					}
				})
			})
		}
	}
}

func TestRepeatedCallsBackOff(t *testing.T) {
	const outage = 10 * time.Second
	for _, method := range []string{"Get", "Finish"} {
		t.Run(method, func(t *testing.T) {
			simulate(t, func(t *testing.T, o *worktest.Office) {
				asked, back := askLook(o, "asked"), time.Now().Add(outage)
				o.Tasks.Next(method, worktest.Times(50, func(ctx context.Context, call func() error) error {
					if time.Now().Before(back) {
						return worktest.Unavailable(ctx, call)
					}
					return call()
				})...)
				o.Worker("w", echo()).Start()

				o.ExpectNote(asked, "asked")

				o.ExpectAttempts(asked.ID, succeeded)
				// The pause doubles from 20ms up to a second.
				if calls := o.Tasks.Calls(method); calls < 10 || calls > 25 {
					t.Errorf("made %d calls in %s, want 10 to 25", calls, outage)
				}
			})
		})
	}
}

func TestAWorkerKeepsClaimingWhenTheServerIsGone(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		asked := askLook(o, "asked")
		o.Tasks.Next("Claim", worktest.Unavailable, worktest.Refused(connect.CodeInvalidArgument))
		o.Worker("w", echo()).Start()

		o.ExpectNote(asked, "asked")

		if found := o.Logs.Find("claim failed", nil); len(found) != 2 {
			t.Errorf("logged %v, want 2 failed claims", found)
		}
	})
}

func TestAnIdleWorkerPausesBetweenClaims(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		w := o.Worker("w", echo())
		w.Slots, w.Poll = 3, time.Second
		w.Start()

		<-time.After(10*time.Second + time.Millisecond)

		if calls := o.Tasks.Calls("Claim"); calls != 11 {
			t.Errorf("claimed %d times in 10 seconds, want 11", calls)
		}
	})
}

// expectSlots checks that exactly this many attempts can work at once.
func expectSlots(t *testing.T, o *worktest.Office, started, letGo chan bool, want int) {
	t.Helper()
	for i := range want + 1 {
		askLook(o, "slot-"+string(rune('a'+i)))
	}
	for range want {
		receive(t, "an attempt to start", started)
	}
	select {
	case <-started:
		t.Errorf("more than %d attempts work at once", want)
		letGo <- true
	case <-time.After(time.Minute):
	}
	for range want {
		letGo <- true
	}
	receive(t, "a freed slot to be used", started)
	letGo <- true
}

func TestAWorkerRunsAsManyAttemptsAsItHasSlots(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		started, letGo := make(chan bool), make(chan bool)
		w := o.Worker("w", stubborn(started, letGo))
		w.Slots = 2
		w.Start()
		expectSlots(t, o, started, letGo, 2)
	})
}

func TestAwaitingSeveralChildrenLeavesOneSlot(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		started, letGo := make(chan bool), make(chan bool)
		parent := askStudy(o, "parent")
		resumed, end := make(chan bool), make(chan bool)
		w := o.Worker("w", stubborn(started, letGo), study(func(ctx context.Context, task *work.Task, _ *testingv1.StudyRequest) (noteResult, error) {
			var waiting sync.WaitGroup
			for _, key := range []string{"a", "b", "c"} {
				waiting.Go(func() { _, _ = lookAndAwait(ctx, task, key) })
			}
			waiting.Wait()
			resumed <- true
			<-end
			return work.Return(worktest.Note("done"))
		}))
		w.Slots = 2
		w.Start()

		// Two children fill both slots, because the parent has left its own.
		receive(t, "a child to start", started)
		receive(t, "a second child to start", started)
		letGo <- true
		letGo <- true
		receive(t, "the third child to start", started)
		letGo <- true

		// The parent works again, and leaves one slot for others.
		receive(t, "the parent to resume", resumed)
		expectSlots(t, o, started, letGo, 1)
		end <- true
		o.ExpectNote(parent, "done")
	})
}

func TestAnAwaitLeftBehindDoesNotKeepASlot(t *testing.T) {
	for name, end := range map[string]func() (noteResult, error){
		"by a value": func() (noteResult, error) { return work.Return(worktest.Note("early")) },
		"by a panic": func() (noteResult, error) { panic("early") },
	} {
		t.Run(name, func(t *testing.T) {
			simulate(t, func(t *testing.T, o *worktest.Office) {
				started, letGo := make(chan bool), make(chan bool)
				left := make(chan error)
				parent := askStudy(o, "parent")
				first := true
				w := o.Worker("w", stubborn(started, letGo), study(func(ctx context.Context, task *work.Task, _ *testingv1.StudyRequest) (noteResult, error) {
					if !first {
						return work.Return(worktest.Note("late"))
					}
					first = false
					child, err := submitLook(ctx, task, "child")
					if err != nil {
						return noteResult{}, err
					}
					go func() {
						// This does not notice that the attempt is over.
						_, err := work.Await(context.WithoutCancel(ctx), task, child)
						left <- err
					}()
					<-started
					return end()
				}))
				w.Slots = 2
				w.Start()

				o.Until(parent.ID, "tried", func(t *taskv1.Task) bool {
					return len(t.Attempts) > 0 && t.Attempts[0].EndedAt != nil
				})
				letGo <- true
				if err := receive(t, "the await to end", left); name == "by a value" && err == nil {
					t.Error("await returned a value, want the child to be cancelled")
				}
				o.Ended(parent.ID)
				expectSlots(t, o, started, letGo, 2)
			})
		})
	}
}

func TestAnAwaitLeftBehindDoesNotAddASlot(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		started, letGo, left := make(chan bool), make(chan bool), make(chan error)
		parent := askStudy(o, "parent")
		w := o.Worker("w", stubborn(started, letGo), study(func(ctx context.Context, task *work.Task, _ *testingv1.StudyRequest) (noteResult, error) {
			child, err := submitLook(ctx, task, "child")
			if err != nil {
				return noteResult{}, err
			}
			go func() {
				_, err := work.Await(context.WithoutCancel(ctx), task, child)
				left <- err
			}()
			<-started
			return noteResult{}, &work.Postponement{Delay: time.Hour, WaitingFor: "later"}
		}))
		w.Slots = 2
		w.Start()
		o.Until(parent.ID, "postponed", func(t *taskv1.Task) bool { return t.WaitingFor == "later" })

		// The child still works in one slot, so only one is free.
		askLook(o, "a")
		askLook(o, "b")
		receive(t, "a task to start", started)
		select {
		case <-started:
			t.Error("three attempts work in two slots")
		case <-time.After(time.Minute):
			letGo <- true
			receive(t, "the last task to start", started)
		}
		letGo <- true
		letGo <- true
		if err := receive(t, "the await to end", left); err != nil {
			t.Error(err)
		}
	})
}

func TestAnAwaitThatGivesUpTakesItsSlotBack(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		started, letGo := make(chan bool), make(chan bool)
		parent := askStudy(o, "parent")
		impatient := errors.New("impatient")
		resumed := make(chan error)
		o.Worker("w", stubborn(started, letGo), study(func(ctx context.Context, task *work.Task, _ *testingv1.StudyRequest) (noteResult, error) {
			brief, cancel := context.WithTimeoutCause(ctx, time.Second, impatient)
			defer cancel()
			_, err := lookAndAwait(brief, task, "child")
			resumed <- err
			return work.Return(worktest.Note("alone"))
		})).Start()
		receive(t, "the child to take the only slot", started)

		select {
		case err := <-resumed:
			t.Errorf("the parent resumed without a slot, after %v", err)
		case <-time.After(time.Minute):
		}
		letGo <- true

		if err := receive(t, "the parent to resume", resumed); !errors.Is(err, impatient) {
			t.Errorf("await returned %v, want %v", err, impatient)
		}
		o.ExpectNote(parent, "alone")
	})
}

func TestAValueReturnedAfterTheGracePeriodIsKept(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		asked, started := askLook(o, "asked"), make(chan bool)
		w := o.Worker("w", look(func(ctx context.Context, _ *work.Task, _ *testingv1.LookRequest) (noteResult, error) {
			close(started)
			<-ctx.Done()
			return work.Return(worktest.Note(context.Cause(ctx).Error()))
		})).Start()
		receive(t, "the attempt to start", started)

		w.Stop()
		w.Wait()

		o.ExpectNote(asked, "the worker is stopping")
		o.ExpectAttempts(asked.ID, succeeded)
	})
}

func TestAStopLastsNoLongerThanTheGracePeriod(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		askLook(o, "asked")
		started := make(chan bool)
		w := o.Worker("w", look(func(ctx context.Context, _ *work.Task, _ *testingv1.LookRequest) (noteResult, error) {
			close(started)
			<-ctx.Done()
			return noteResult{}, ctx.Err()
		}))
		w.Grace = 5 * time.Second
		w.Start()
		receive(t, "the attempt to start", started)
		o.Tasks.Next("Finish", worktest.Times(100, worktest.Unavailable)...)
		stopped := time.Now()

		w.Stop()
		w.Wait()

		// The scheduler cannot be reached, so the worker tries for one second.
		if took := time.Since(stopped); took != 6*time.Second {
			t.Errorf("stopping took %s, want 6s", took)
		}
	})
}

func TestAClaimThatIsNeverAnsweredCannotPreventAStop(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		o.Tasks.Next("Claim", worktest.Unanswered)
		w := o.Worker("w", echo()).Start()
		synctest.Wait()
		stopped := time.Now()

		w.Stop()
		w.Wait()

		if took := time.Since(stopped); took != w.Grace {
			t.Errorf("stopping took %s, want %s", took, w.Grace)
		}
	})
}

func TestAnInputOfTheWrongTypeBreaksTheAttempt(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		asked := askLook(o, "asked")
		o.Tasks.Alter(func(response any) {
			if claimed, ok := response.(*taskv1.ClaimResponse); ok && claimed.Task != nil {
				claimed.Task.CompleteInput = pack(t, worktest.Note("not a request"))
			}
		})
		o.Worker("w", echo()).Start()

		_, err := worktest.Await(o, asked)

		expectError(t, err, "decode input: ")
	})
}

// The scheduler granted the lease long ago, and another worker has the task.
func TestAClaimThatArrivesTooLateStartsNoWork(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		asked := askLook(o, "asked")
		o.Tasks.Next("Claim", func(_ context.Context, call func() error) error {
			err := call()
			time.Sleep(2 * lease)
			return err
		})
		runs := 0
		o.Worker("w", look(func(context.Context, *work.Task, *testingv1.LookRequest) (noteResult, error) {
			runs++
			return work.Return(worktest.Note("done"))
		})).Start()

		o.ExpectNote(asked, "done")

		o.ExpectAttempts(asked.ID, expired, succeeded)
		if runs != 1 {
			t.Errorf("the work was done %d times, want once", runs)
		}
	})
}

func TestAResultThatNoServerCanCheckIsGivenUp(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		first := askLook(o, "a")
		// Before that, no server can be reached for longer than the limit.
		const outage = 2 * time.Minute
		back := time.Now().Add(outage)
		o.Tasks.Next("Finish", worktest.Times(1000, func(ctx context.Context, call func() error) error {
			if time.Now().Before(back) {
				return worktest.Unavailable(ctx, call)
			}
			return worktest.Refused(connect.CodeAborted)(ctx, call)
		})...)
		o.Worker("w", echo()).Start()

		time.Sleep(outage + time.Minute - time.Second)
		o.ExpectAttempts(first.ID, running)

		// The worker gives up, and once the lease has run out it tries again.
		o.Until(first.ID, "tried again", func(t *taskv1.Task) bool { return len(t.Attempts) == 2 })
		if after := time.Since(back); after > time.Minute+2*lease {
			t.Errorf("the task was tried again %s after the first refusal", after)
		}
		o.Tasks.Repair("Finish")
		o.ExpectNote(first, "a")
		o.ExpectAttempts(first.ID, expired, succeeded)
	})
}

func TestAStoppedWorkerClaimsNothing(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		ctx, stop := context.WithCancel(t.Context())
		stop()
		for range 100 { // A free slot must not win over the stop, not even by chance.
			o.Worker("w", echo()).Run(ctx)
		}
		if calls := o.Tasks.Calls("Claim"); calls != 0 {
			t.Errorf("claimed %d times after the stop", calls)
		}
	})
}

func TestAClaimThatTookLongerThanItsLeaseIsStillGood(t *testing.T) {
	simulate(t, func(_ *testing.T, o *worktest.Office) {
		asked := askLook(o, "asked")
		o.Tasks.Next("Claim", func(_ context.Context, call func() error) error {
			time.Sleep(2 * lease) // The scheduler waits before it grants the lease.
			return call()
		})
		o.Tasks.Next("Renew", worktest.Unavailable)
		o.Worker("w", look(func(ctx context.Context, _ *work.Task, _ *testingv1.LookRequest) (noteResult, error) {
			select {
			case <-ctx.Done():
				return noteResult{}, ctx.Err()
			case <-time.After(3 * lease):
				return work.Return(worktest.Note("slow"))
			}
		})).Start()

		o.ExpectNote(asked, "slow")
		o.ExpectAttempts(asked.ID, succeeded)
	})
}

// Servers may be set up with different leases, and any of them may renew.
func TestRenewalsFollowTheLeaseOfTheServerThatAnswers(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		askLook(o, "asked")
		const short = lease / 10
		o.Tasks.Alter(func(response any) {
			if renewed, ok := response.(*taskv1.RenewResponse); ok {
				renewed.LeaseDuration = durationpb.New(short)
			}
		})
		claimed, ended := time.Now(), make(chan bool)
		o.Worker("w", look(func(ctx context.Context, _ *work.Task, _ *testingv1.LookRequest) (noteResult, error) {
			<-ctx.Done()
			close(ended)
			return noteResult{}, ctx.Err()
		})).Start()

		// The first renewal comes after a third of the first lease.
		time.Sleep(lease/3 + short + time.Millisecond)
		if calls := o.Tasks.Calls("Renew"); calls != 4 {
			t.Errorf("renewed %d times, want once, and then three times within the short lease", calls)
		}

		// The first lease still counts when the short ones have run out.
		o.Tasks.Next("Renew", worktest.Times(1000, worktest.Unavailable)...)
		receive(t, "the attempt to end", ended)
		if after := time.Since(claimed); after != lease {
			t.Errorf("the attempt ended after %s, want %s", after, lease)
		}
	})
}

func TestAWorkerRefusesTwoImplementationsOfOneContract(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		defer func() {
			if got, want := recover(), "two implementations of "+worktest.Look.Name; got != want {
				t.Errorf("panic is %v, want %q", got, want)
			}
		}()
		o.Worker("w", echo(), echo().Costing(5))
	})
}

func TestUsageIsReportedAfterTheAttemptIsOver(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		asked, started := askLook(o, "asked"), make(chan bool)
		reported := make(chan error, 1)
		w := o.Worker("w", look(func(ctx context.Context, task *work.Task, _ *testingv1.LookRequest) (noteResult, error) {
			close(started)
			<-ctx.Done()
			reported <- task.ReportUsage(ctx, &taskv1.Usage{InputTokens: 7})
			return noteResult{}, ctx.Err()
		})).Start()
		receive(t, "the attempt to start", started)
		o.Tasks.Next("ReportUsage", worktest.Unavailable)

		w.Stop()
		w.Wait()

		if err := receive(t, "the report", reported); err != nil {
			t.Error(err)
		}
		if got := o.ExpectAttempts(asked.ID, postponed)[0].Usage.GetInputTokens(); got != 7 {
			t.Errorf("reported %d input tokens, want 7", got)
		}
	})
}
