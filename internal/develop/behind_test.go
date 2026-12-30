package develop_test

import (
	"errors"
	"testing"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

func TestAFailedFirstHeadIsBroughtUpBeforeItIsRepaired(t *testing.T) {
	conflict := func(*changev1.Patch) (*changev1.Patch, error) {
		return nil, &work.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "the same lines"}
	}
	for name, test := range map[string]struct {
		team          *team
		head, base    string
		rounds, fixes int32
	}{
		"behind main it is checked again":    {&team{good: "c1", newer: moving("c1")}, "c1", full("b1"), 1, 0},
		"still failing it is repaired first": {&team{good: "c2", newer: moving("c1", "c2")}, "c2", full("b2"), 2, 1},
		"not behind it is repaired":          {&team{good: "d2"}, "d2", full("b0"), 2, 1},
		"and so if it does not fit on main":  {&team{good: "d2", newer: conflict}, "d2", full("b0"), 2, 1},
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

// The look at main for the failed first head comes before those of the repairs,
// so both counted updates still follow the last round, as deep as a tree gets.
func TestTheMostRoundsAndBothUpdatesFitInATree(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		s := &team{good: "d6 c1 c2", newer: moving("", "", "", "", "", "", "c1", "c2")}
		o.Worker("w", s.implementations()...).Start()
		got, err := worktest.Await(o, ask(t, o, &changev1.DevelopChangeRequest{Request: request(), MaxRounds: 6}))
		if err != nil {
			t.Fatal(err)
		}
		head := got.GetPullRequest().GetHead()
		if head.GetRepository().GetCommit() != full("c2") || head.GetBase() != full("b8") || got.Rounds != 6 {
			t.Errorf("it ended with %v, want c2 on b8 after 6 rounds", got)
		}
		if s.writes.Load() != 1 || s.fixes.Load() != 5 {
			t.Errorf("there were %d writes and %d fixes, want 1 and 5", s.writes.Load(), s.fixes.Load())
		}
	})
}

func TestAFailedHeadBroughtUpToMainFailsAsItsRepairDoes(t *testing.T) {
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
		fix := &changev1.FixChangeRequest{}
		if err := o.Task("change/next/next/round/fix").CompleteInput.UnmarshalTo(fix); err != nil {
			t.Fatal(err)
		}
		head := fix.GetChecked().GetHead()
		if head.GetRepository().GetCommit() != full("c1") || head.GetBase() != full("b1") {
			t.Errorf("the fixer was given %v, want c1 on b1", head)
		}
	})
}
