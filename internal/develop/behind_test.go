package develop_test

import (
	"context"
	"strings"
	"testing"

	"connectrpc.com/connect"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

func TestAFailedFirstHeadIsBroughtUpToMainBeforeItIsRepaired(t *testing.T) {
	conflict := func(*changev1.Patch) (*changev1.Patch, error) {
		return nil, &work.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "the same lines"}
	}
	for name, test := range map[string]struct {
		team          *team
		head, base    string
		rounds, fixes int32
	}{
		"behind main, it is checked again":   {&team{good: "c1", newer: moving("c1")}, "c1", full("b1"), 1, 0},
		"not behind, it is repaired":         {&team{good: "d2"}, "d2", full("b0"), 2, 1},
		"not fitting onto main, it is fixed": {&team{good: "d2", newer: conflict}, "d2", full("b0"), 2, 1},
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
				if s.fixes.Load() != test.fixes || s.opens.Load() != 1 {
					t.Errorf("there were %d fixes and %d pull requests, want %d and 1", s.fixes.Load(), s.opens.Load(), test.fixes)
				}
			})
		})
	}
}

func TestAnUpdateOfAFailedHeadThatCouldNotBeSubmittedIsSubmittedAgain(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		s := &team{good: "d2"}
		asked := ask(t, o, &changev1.DevelopChangeRequest{Request: request()})
		// The update follows the write, the publication, the check, and the next step.
		through := func(_ context.Context, call func() error) error { return call() }
		o.Tasks.Next("Submit", append(worktest.Times(4, through), worktest.Refused(connect.CodeInvalidArgument))...)
		o.Worker("w", s.implementations()...).Start()
		got, err := worktest.Await(o, asked)
		if err != nil || got.Rounds != 2 || got.GetPullRequest().GetHead().GetRepository().GetCommit() != full("d2") {
			t.Errorf("it ended with %v, %v, want a pull request for d2 after 2 rounds", got, err)
		}
		if attempts := o.Task("change/next").Attempts; len(attempts) != 2 {
			t.Errorf("the next step had %d attempts, want one that could not submit the update and one more", len(attempts))
		}
		if s.writes.Load() != 1 || s.fixes.Load() != 1 {
			t.Errorf("there were %d writes and %d fixes, want 1 of each", s.writes.Load(), s.fixes.Load())
		}
	})
}

// The head that failed first is nothing to fall back on.
func TestAFailedRepairOfANewerHeadFailsTheChange(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		s := &team{newer: moving("c1"), fix: func(string) string { return "" }}
		o.Worker("w", s.implementations()...).Start()
		got, err := worktest.Await(o, ask(t, o, &changev1.DevelopChangeRequest{Request: request()}))
		if err == nil || !strings.Contains(err.Error(), "refused") {
			t.Errorf("it ended with %v, %v, want the refusal of the repair", got, err)
		}
		if s.fixes.Load() != 1 || s.opens.Load() != 0 {
			t.Errorf("there were %d fixes and %d pull requests, want 1 and 0", s.fixes.Load(), s.opens.Load())
		}
	})
}
