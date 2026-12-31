package develop_test

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

// The review has a task of its own look for defects, which is as deep as it gets.
func TestTheDefaultRoundsAndBothUpdatesFitInATree(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		s := &team{good: "d5 c1 c2", newer: moving("", "", "", "", "c1", "c2"), defects: "o/r"}
		o.Worker("w", s.implementations()...).Start()
		got, err := worktest.Await(o, ask(t, o, &changev1.DevelopChangeRequest{Request: request()}))
		if err != nil {
			t.Fatal(err)
		}
		head := got.GetPullRequest().GetHead()
		if head.GetRepository().GetCommit() != full("c2") || head.GetBase() != full("b6") || got.Rounds != 5 {
			t.Errorf("it ended with %v, want c2 on b6 after 5 rounds", got)
		}
		if got.Reviewed.GetSkipped() != "" || s.fixes.Load() != 4 {
			t.Errorf("after %d fixes the review was skipped for %q", s.fixes.Load(), got.Reviewed.GetSkipped())
		}
	})
}

// Its steps name no number of rounds, as those of the version before did not.
func TestARoundOfARequestThatBeganWithThreeKeepsThem(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		s := &team{good: "d4"}
		o.Worker("w", s.implementations()...).Start()
		got, err := worktest.Await(o, ask(t, o, &changev1.DevelopChangeRequest{
			Request: request(), FinishedRounds: 2, LastPatch: patch("d2"),
			LastChecked: &changev1.Checked{
				Head:   &changev1.Head{Repository: &changev1.Repository{Name: "o/r", Commit: full("d2")}, Base: full("b0")},
				Result: failed, Log: "broken d2",
			},
		}))
		if err != nil {
			t.Fatal(err)
		}
		if got.Rounds != 3 || got.GetStopped() != roundLimit || s.fixes.Load() != 1 {
			t.Errorf("it ended with %v after %d fixes, want the round limit after 3 rounds", got, s.fixes.Load())
		}
	})
}

func TestAFirstRoundThatTheVersionBeforeAttemptedKeepsThreeRounds(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		attempted := make(chan struct{}, 1)
		before := o.Worker("before", work.Implement(develop.DevelopChange, "plan", "v14",
			func(context.Context, *work.Task, *changev1.DevelopChangeRequest) (work.Result[*changev1.Developed], error) {
				attempted <- struct{}{}
				return work.Result[*changev1.Developed]{}, &work.Postponement{Delay: time.Second, WaitingFor: "the upgrade"}
			})).Start()
		asked := ask(t, o, &changev1.DevelopChangeRequest{Request: request()})
		<-attempted
		before.Stop()
		before.Wait()

		s := &team{good: "d4"}
		o.Worker("after", s.implementations()...).Start()
		got, err := worktest.Await(o, asked)
		if err != nil {
			t.Fatal(err)
		}
		if got.Rounds != 3 || got.GetStopped() != roundLimit || s.fixes.Load() != 2 {
			t.Errorf("it ended with %v after %d fixes, want the round limit after 3 rounds", got, s.fixes.Load())
		}
	})
}

func TestAFirstRoundThatCannotReadItsAttemptsIsAttemptedAgain(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		s := &team{good: "d5"}
		asked := ask(t, o, &changev1.DevelopChangeRequest{Request: request()})
		o.Tasks.Next("Get", worktest.Refused(connect.CodeInvalidArgument))
		o.Worker("w", s.implementations()...).Start()
		// Waiting for the value reads tasks too, so the refusal goes to the worker first.
		time.Sleep(time.Minute)
		got, err := worktest.Await(o, asked)
		if err != nil {
			t.Fatal(err)
		}
		if got.Rounds != 5 || got.GetPullRequest() == nil || len(o.Task("change").Attempts) < 2 {
			t.Errorf("it ended with %v, want a pull request after 5 rounds and a second attempt", got)
		}
	})
}
