package develop_test

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

func TestAFailedHeadIsBroughtUpOnlyWithoutARepair(t *testing.T) {
	conflict := func(*changev1.Patch) (*changev1.Patch, error) {
		return nil, &work.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "the same lines"}
	}
	same := func(diff string) string { return diff }
	for name, test := range map[string]struct {
		team          *team
		head, base    string
		rounds, fixes int32
	}{
		"with a round left it is repaired first": {&team{good: "c1", newer: moving("c1")}, "c1", full("b1"), 2, 1},
		"if nothing was fixed it is brought up":  {&team{good: "c1", newer: moving("c1"), fix: same}, "c1", full("b1"), 2, 1},
		"without a round left it is brought up":  {&team{good: "c2", newer: moving("c1", "", "", "", "c2")}, "c2", full("b5"), 5, 4},
		"main moves during a repair check":       {&team{good: "c2", newer: moving("", "", "", "c1", "c2")}, "c2", full("b5"), 5, 4},
		"a current repair goes to the fixer":     {&team{good: "d3"}, "d3", full("b0"), 3, 2},
		"a conflicting repair goes to the fixer": {&team{good: "d3", newer: conflict}, "d3", full("b0"), 3, 2},
		"not behind it is repaired":              {&team{good: "d2"}, "d2", full("b0"), 2, 1},
		"and so if it does not fit on main":      {&team{good: "d2", newer: conflict}, "d2", full("b0"), 2, 1},
	} {
		t.Run(name, func(t *testing.T) {
			simulate(t, func(t *testing.T, o *worktest.Office) {
				s := test.team
				o.Worker("w", s.implementations()...).Start()
				got, err := worktest.Await(o, ask(t, o, &changev1.DevelopChangeRequest{Request: request()}))
				if err != nil {
					t.Fatal(err)
				}
				head := got.GetPullRequest().GetHead()
				if head.GetRepository().GetCommit() != full(test.head) || head.GetBase() != test.base || got.Rounds != test.rounds {
					t.Errorf("it ended with %v, want %s on %s after %d rounds", got, test.head, test.base, test.rounds)
				}
				if s.writes.Load() != 1 || s.fixes.Load() != test.fixes || s.reviews.Load() != 1 || s.opens.Load() != 1 {
					t.Errorf("there were %d writes, %d fixes, %d reviews, and %d pull requests, want 1, %d, 1, and 1",
						s.writes.Load(), s.fixes.Load(), s.reviews.Load(), s.opens.Load(), test.fixes)
				}
			})
		})
	}
}

// The third move of main would pass, but only two updates are counted.
func TestAFailedHeadWithBothUpdatesUsedStops(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		s := &team{good: "c3", newer: moving("", "", "", "", "c1", "c2", "c3")}
		o.Worker("w", s.implementations()...).Start()
		got, err := worktest.Await(o, ask(t, o, &changev1.DevelopChangeRequest{Request: request()}))
		if err != nil {
			t.Fatal(err)
		}
		head := got.GetChecked().GetHead()
		if head.GetRepository().GetCommit() != full("c2") || head.GetBase() != full("b6") || got.Rounds != 5 || got.GetStopped() != roundLimit {
			t.Errorf("it ended with %v, want c2 on b6 after 5 rounds and the round limit", got)
		}
		if s.fixes.Load() != 4 || s.opens.Load() != 0 {
			t.Errorf("there were %d fixes and %d pull requests, want 4 and 0", s.fixes.Load(), s.opens.Load())
		}
	})
}

// Main moves while the first head is checked. That head is reviewed as it is, and
// only a head that no repair follows is brought up.
func TestAHeadThatPassedIsReviewedBeforeItIsBroughtUp(t *testing.T) {
	blocked := func(diff string) ([]*reviewv1.Finding, error) {
		if diff == "d1" {
			return []*reviewv1.Finding{finding(reviewv1.Rank_RANK_BLOCKING, "wrong")}, nil
		}
		return nil, nil
	}
	for name, test := range map[string]struct {
		team   *team
		head   string
		rounds int32
		// opened is the step that opens the pull request, and update is the look at
		// main that the first step asks for, if it does.
		opened, update string
	}{
		// The repair is brought up before its check, so d1 is the only other head that
		// is checked.
		"the review asks for a repair": {
			team: &team{good: "d1 c1", newer: moving("c1"), review: blocked},
			head: "c1", rounds: 2, opened: "change/next/round/next",
		},
		// The new head is checked and reviewed before it is opened.
		"the review finds nothing": {
			team: &team{good: "d1 c1", newer: moving("c1")},
			head: "c1", rounds: 1, opened: "change/next/next", update: "change/next/update-reviewed",
		},
	} {
		t.Run(name, func(t *testing.T) {
			simulate(t, func(t *testing.T, o *worktest.Office) {
				var checks atomic.Int32
				s := test.team
				s.check = func(context.Context) error { checks.Add(1); return nil }
				o.Worker("w", s.implementations()...).Start()
				got, err := worktest.Await(o, ask(t, o, &changev1.DevelopChangeRequest{Request: request()}))
				if err != nil {
					t.Fatal(err)
				}
				head := got.GetPullRequest().GetHead()
				if head.GetRepository().GetCommit() != full(test.head) || head.GetBase() != full("b1") || got.Rounds != test.rounds {
					t.Errorf("it ended with %v, want %s on b1 after %d rounds", got, test.head, test.rounds)
				}
				if checks.Load() != 2 || s.reviews.Load() != 2 || got.Reviewed.GetReview() != test.opened+"/review" {
					t.Errorf("there were %d checks and %d reviews, and %q was opened with, want 2, 2, and that of %s",
						checks.Load(), s.reviews.Load(), got.Reviewed.GetReview(), test.opened)
				}
				for _, id := range []string{"change/next/update", "change/next/update-reviewed"} {
					_, err := o.Tasks.TaskServiceClient.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: id}))
					if (id == test.update) != (err == nil) {
						t.Errorf("looking up %s gave %v", id, err)
					}
				}
			})
		})
	}
}

// A second review after an update counts as the second, not as a later one: what
// should be fixed is repaired once more. The third review only tells it.
func TestASecondReviewAfterAnUpdateMayStillAskForARepair(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		s := &team{good: "d1 c1 c2", newer: moving("c1"), review: func(diff string) ([]*reviewv1.Finding, error) {
			if diff == "d1" {
				return nil, nil
			}
			return []*reviewv1.Finding{finding(reviewv1.Rank_RANK_SHOULD_FIX, "long")}, nil
		}}
		// The only repair is of c1, the head that the update made.
		s.fix = func(string) string { return "c2" }
		o.Worker("w", s.implementations()...).Start()
		got, err := worktest.Await(o, ask(t, o, &changev1.DevelopChangeRequest{Request: request()}))
		if err != nil {
			t.Fatal(err)
		}
		head := got.GetPullRequest().GetHead()
		if head.GetRepository().GetCommit() != full("c2") || got.Rounds != 2 || problems(got.Reviewed.GetFindings()) != "long" {
			t.Errorf("it ended with %v, want c2 after 2 rounds with its finding told", got)
		}
		if s.fixes.Load() != 1 || s.reviews.Load() != 3 {
			t.Errorf("there were %d fixes and %d reviews, want 1 and 3", s.fixes.Load(), s.reviews.Load())
		}
	})
}

// Both counted updates follow the sixth round, as deep as a tree gets. Main
// stays put until the last repair. The review has a task of its own look for
// defects, which is the deepest task: 15 levels below the request.
func TestTheMostRoundsAndBothUpdatesFitInATree(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		s := &team{good: "d6 c1 c2", newer: moving("", "", "", "", "", "c1", "c2"), defects: "o/r"}
		o.Worker("w", s.implementations()...).Start()
		got, err := worktest.Await(o, ask(t, o, &changev1.DevelopChangeRequest{Request: request(), MaxRounds: 6}))
		if err != nil {
			t.Fatal(err)
		}
		head := got.GetPullRequest().GetHead()
		if head.GetRepository().GetCommit() != full("c2") || head.GetBase() != full("b7") || got.Rounds != 6 {
			t.Errorf("it ended with %v, want c2 on b7 after 6 rounds", got)
		}
		if s.writes.Load() != 1 || s.fixes.Load() != 5 {
			t.Errorf("there were %d writes and %d fixes, want 1 and 5", s.writes.Load(), s.fixes.Load())
		}
		deepest := "change/next" + strings.Repeat("/round/next", 5) + "/next/next/review/defects"
		if got.Reviewed.GetReview()+"/defects" != deepest {
			t.Errorf("the last review is %s, want that above %s", got.Reviewed.GetReview(), deepest)
		}
		o.Task(deepest) // It fails the test if there is no such task.
	})
}

func TestAFailedHeadWithARoundLeftAsksForTheRepairAndNoUpdate(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		s := &team{newer: moving("c1"), fix: func(string) string { return "" }}
		o.Worker("w", s.implementations()...).Start()
		got, err := worktest.Await(o, ask(t, o, &changev1.DevelopChangeRequest{Request: request()}))
		var failure *work.Failure
		if !errors.As(err, &failure) || failure.Reason != taskv1.Reason_REASON_NOT_PERMITTED || failure.Explanation != "refused" {
			t.Errorf("it ended with %v, %v, want the failure of the repair", got, err)
		}
		if s.fixes.Load() != 1 || s.opens.Load() != 0 {
			t.Errorf("there were %d fixes and %d pull requests, want 1 and 0", s.fixes.Load(), s.opens.Load())
		}
		_, err = o.Tasks.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: "change/next/update"}))
		if connect.CodeOf(err) != connect.CodeNotFound {
			t.Errorf("an update of the failed head was asked for, or cannot be looked up: %v", err)
		}
		fix := &changev1.FixChangeRequest{}
		if err := o.Task("change/next/round/fix").CompleteInput.UnmarshalTo(fix); err != nil {
			t.Fatal(err)
		}
		head := fix.GetChecked().GetHead()
		if head.GetRepository().GetCommit() != full("d1") || head.GetBase() != full("b0") {
			t.Errorf("the fixer was given %v, want d1 on b0", head)
		}
	})
}
