package develop_test

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

// afterAReview is a step whose head passed, after an earlier review of d1 found
// something. The head is that of the given patch.
func afterAReview(head string) *changev1.NextStepRequest {
	verdict := func(name string) *changev1.Checked {
		return &changev1.Checked{
			Head:   &changev1.Head{Repository: &changev1.Repository{Name: "o/r", Commit: full(name)}, Base: full("b0")},
			Result: passed,
		}
	}
	return &changev1.NextStepRequest{
		Develop: &changev1.DevelopChangeRequest{
			Request: request(), FinishedRounds: 1, LastPatch: patch("d1"), LastChecked: verdict("d1"),
			LastReviewed: &changev1.Reviewed{Findings: []*reviewv1.Finding{finding(reviewv1.Rank_RANK_SHOULD_FIX, "long")}},
		},
		Patch: patch(head), Checked: verdict(head),
	}
}

func submitStep(t *testing.T, o *worktest.Office, in *changev1.NextStepRequest) work.Handle[*changev1.Developed] {
	t.Helper()
	h, err := work.Submit(t.Context(), work.Client{Tasks: o.Tasks, CapMicrodollars: 1_000_000}, "change", develop.NextStep, in)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func longInD2(diff string) ([]*reviewv1.Finding, error) {
	if diff != "d2" {
		return nil, nil
	}
	return []*reviewv1.Finding{finding(reviewv1.Rank_RANK_SHOULD_FIX, "long")}, nil
}

// The version before may have opened the pull request already, so a further
// round or a judgment would submit other steps under the same names.
func TestAStepThatTheVersionBeforeAttemptedDecidesAsItDid(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		head string
		// absent is a step that only this version would have submitted.
		absent string
	}{
		"after a second review":     {head: "d2", absent: "change/round"},
		"after an unchanged repair": {head: "d1", absent: "change/assess"},
	} {
		t.Run(name, func(t *testing.T) {
			simulate(t, func(t *testing.T, o *worktest.Office) {
				attempted := make(chan struct{}, 1)
				before := o.Worker("before", work.Implement(develop.NextStep, "plan", "v15",
					func(context.Context, *work.Task, *changev1.NextStepRequest) (work.Result[*changev1.Developed], error) {
						attempted <- struct{}{}
						return work.Result[*changev1.Developed]{}, &work.Postponement{Delay: time.Second, WaitingFor: "the upgrade"}
					})).Start()
				asked := submitStep(t, o, afterAReview(test.head))
				<-attempted
				before.Stop()
				before.Wait()

				s := &team{good: "d1 d2 d3", review: longInD2}
				o.Worker("after", s.implementations()...).Start()
				got, err := worktest.Await(o, asked)
				if err != nil {
					t.Fatal(err)
				}
				if got.Rounds != 2 || got.GetPullRequest() == nil || s.fixes.Load() != 0 {
					t.Errorf("it ended with %v after %d fixes, want a pull request after 2 rounds", got, s.fixes.Load())
				}
				_, err = o.Tasks.TaskServiceClient.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: test.absent}))
				if connect.CodeOf(err) != connect.CodeNotFound {
					t.Errorf("%s was submitted: %v", test.absent, err)
				}
			})
		})
	}
}

// The version before may have submitted its update already, so the head is brought
// up before its review, as that version did. An update that could not be submitted
// is submitted by a further attempt, still before any review.
func TestAStepThatTheVersionBeforeAttemptedBringsItsHeadUpFirst(t *testing.T) {
	for name, lost := range map[string]bool{"at once": false, "after a lost submission": true} {
		t.Run(name, func(t *testing.T) {
			simulate(t, func(t *testing.T, o *worktest.Office) {
				in := afterAReview("d1")
				in.Develop = &changev1.DevelopChangeRequest{Request: request()}
				attempted := make(chan struct{}, 1)
				before := o.Worker("before", work.Implement(develop.NextStep, "plan", "v16",
					func(context.Context, *work.Task, *changev1.NextStepRequest) (work.Result[*changev1.Developed], error) {
						attempted <- struct{}{}
						return work.Result[*changev1.Developed]{}, &work.Postponement{Delay: time.Second, WaitingFor: "the upgrade"}
					})).Start()
				asked := submitStep(t, o, in)
				<-attempted
				before.Stop()
				before.Wait()

				s := &team{good: "d1 c1", newer: moving("c1")}
				if lost {
					// The first task that this version submits is the update.
					o.Tasks.Next("Submit", worktest.Refused(connect.CodeInvalidArgument))
				}
				o.Worker("after", s.implementations()...).Start()
				got, err := worktest.Await(o, asked)
				if err != nil {
					t.Fatal(err)
				}
				if got.GetPullRequest().GetHead().GetRepository().GetCommit() != full("c1") || s.reviews.Load() != 1 {
					t.Errorf("it ended with %v after %d reviews, want c1 after 1", got, s.reviews.Load())
				}
				if lost && len(o.Task("change").Attempts) < 3 {
					t.Error("no attempt followed the one that lost its submission")
				}
				o.Task("change/update") // It fails the test if there is no such task.
				_, err = o.Tasks.TaskServiceClient.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: "change/review"}))
				if connect.CodeOf(err) != connect.CodeNotFound {
					t.Errorf("the head that main had left behind was reviewed: %v", err)
				}
			})
		})
	}
}

func TestAStepThatCannotReadItsAttemptsIsAttemptedAgain(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		s := &team{good: "d1 d2 d3", review: longInD2}
		asked := submitStep(t, o, afterAReview("d2"))
		o.Tasks.Next("Get", worktest.Refused(connect.CodeInvalidArgument))
		o.Worker("w", s.implementations()...).Start()
		// Waiting for the value reads tasks too, so the refusal goes to the worker first.
		time.Sleep(time.Minute)
		got, err := worktest.Await(o, asked)
		if err != nil {
			t.Fatal(err)
		}
		if got.Rounds != 3 || s.fixes.Load() != 1 || len(o.Task("change").Attempts) < 2 {
			t.Errorf("it ended with %v after %d fixes, want 3 rounds and a second attempt", got, s.fixes.Load())
		}
	})
}
