package develop_test

import (
	"strings"
	"testing"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

// Every review finds something that should be fixed.
func TestAHeadIsKeptAndJudgedWhenAFurtherRepairComesToNothing(t *testing.T) {
	t.Parallel()
	// repairs returns a fixer that makes d2 of d1, and then what is given for d2.
	repairs := func(then string) func(string) string {
		return func(diff string) string {
			if diff == "d1" {
				return "d2"
			}
			return then
		}
	}
	unpaid := &team{}
	unpaid.fix = func(string) string {
		unpaid.fixFails = &work.Failure{Reason: taskv1.Reason_REASON_BUDGET_EXHAUSTED, Explanation: "every price was refused"}
		return "d2"
	}
	const second, further = "change/next/round/next", "change/next/round/next/round"
	for name, test := range map[string]struct {
		team *team
		// step is the one that opens the pull request.
		step           string
		head           string
		rounds, fixes  int32
		reviews        int32
		repairHasEnded bool
	}{
		"a third review finds something too": {
			team: &team{}, step: further + "/next", head: "d3", rounds: 3, fixes: 2, reviews: 3,
		},
		"the further round gives no patch": {
			team: &team{fix: repairs("")}, step: second, head: "d2", rounds: 3, fixes: 2, reviews: 2, repairHasEnded: true,
		},
		"the further round cannot be paid": {
			team: unpaid, step: second, head: "d2", rounds: 3, fixes: 2, reviews: 2, repairHasEnded: true,
		},
		"the further round repairs nothing": {
			team: &team{fix: repairs("d2")}, step: further + "/next", head: "d2", rounds: 3, fixes: 2, reviews: 2,
		},
		"the first round after a review repairs nothing": {
			team: &team{fix: func(diff string) string { return diff }}, step: second, head: "d1", rounds: 2, fixes: 1, reviews: 1,
		},
	} {
		t.Run(name, func(t *testing.T) {
			simulate(t, func(t *testing.T, o *worktest.Office) {
				s := test.team
				s.good, s.writers = "d1 d2 d3", []string{"change/write"}
				s.review = func(string) ([]*reviewv1.Finding, error) {
					return []*reviewv1.Finding{finding(reviewv1.Rank_RANK_SHOULD_FIX, "long")}, nil
				}
				o.Worker("w", s.implementations()...).Start()
				o.Worker("other", opinionated("other/judge", nil)).Start()
				got, err := worktest.Await(o, ask(t, o, &changev1.DevelopChangeRequest{Request: request()}))
				if err != nil {
					t.Fatal(err)
				}
				if got.Rounds != test.rounds || got.GetPullRequest().GetHead().GetRepository().GetCommit() != full(test.head) {
					t.Errorf("it ended with %v, want %s after %d rounds", got, test.head, test.rounds)
				}
				if problems(got.Reviewed.GetFindings()) != "long" || strings.HasSuffix(got.RepairFailed, "refused") != test.repairHasEnded {
					t.Errorf("it ended with %v, want the finding told, and a failed repair: %t", got, test.repairHasEnded)
				}
				if s.fixes.Load() != test.fixes || s.reviews.Load() != test.reviews || s.opens.Load() != 1 {
					t.Errorf("there were %d fixes, %d reviews, and %d pull requests, want %d, %d, and 1",
						s.fixes.Load(), s.reviews.Load(), s.opens.Load(), test.fixes, test.reviews)
				}
				opened := &changev1.OpenChangeRequest{}
				if err := o.Task(test.step + "/open").Input.UnmarshalTo(opened); err != nil {
					t.Fatal(err)
				}
				if opened.Judgment != test.step+"/judge" {
					t.Errorf("the pull request names the judgment %q, want one of %s", opened.Judgment, test.step)
				}
			})
		})
	}
}
