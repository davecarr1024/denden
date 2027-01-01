package develop_test

import (
	"strings"
	"testing"

	"connectrpc.com/connect"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

// markers is what the file of a patch holds if it kept a conflict. text gives its name.
func markers(name string) string { return "<<<<<<< main\n+" + name }

// conflicting is a team whose first head, d1, passes and then does not fit on main.
// The patch that keeps the conflict is e1. The heads of e1 and e2 would pass, if
// anyone asked, and either would be brought up to a main that moved again.
func conflicting(fix func(string) string) *team {
	onto := func(diff, base string) *changev1.Patch {
		moved := patch(diff)
		moved.Request.Repository.Commit = full(base)
		return moved
	}
	return &team{
		good: "d1 e1 e2 c1", fix: fix,
		newer: func(old *changev1.Patch) (*changev1.Patch, error) {
			switch {
			case text(old) == "d1":
				return nil, &work.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "the same lines"}
			case strings.HasPrefix(text(old), "e"):
				return onto("c2", "b8"), nil
			}
			return old, nil
		},
		keep: func(*changev1.Patch) (*changev1.Patch, error) { return onto(markers("e1"), "b9"), nil },
	}
}

func TestAConflictIsRepairedAndLands(t *testing.T) {
	for name, test := range map[string]struct {
		fix           func(string) string
		rounds, fixes int32
	}{
		"at once": {func(string) string { return "c1" }, 2, 1},
		"in two rounds, the first of which leaves a marker": {func(diff string) string {
			if diff == "e1" {
				return markers("e2")
			}
			return "c1"
		}, 3, 2},
	} {
		t.Run(name, func(t *testing.T) {
			simulate(t, func(t *testing.T, o *worktest.Office) {
				s := conflicting(test.fix)
				s.land = func(in *changev1.LandChangeRequest) (*changev1.Landing, error) {
					return &changev1.Landing{Commit: in.PullRequest.Head.Repository.Commit}, nil
				}
				o.Worker("w", s.implementations()...).Start()
				got, err := worktest.Await(o, ask(t, o, &changev1.DevelopChangeRequest{Request: request()}))
				if err != nil {
					t.Fatal(err)
				}
				if got.Landing.GetCommit() != full("c1") || got.GetPullRequest().GetHead().GetBase() != full("b9") || got.Rounds != test.rounds {
					t.Errorf("it ended with %v, want c1 landed from b9 after %d rounds", got, test.rounds)
				}
				// The head is reviewed before the conflict shows, and so is its repair.
				if s.fixes.Load() != test.fixes || s.reviews.Load() != 2 || s.opens.Load() != 1 {
					t.Errorf("there were %d fixes, %d reviews, and %d pull requests", s.fixes.Load(), s.reviews.Load(), s.opens.Load())
				}
				fix := &changev1.FixChangeRequest{}
				if err := o.Task("change/next/next/round/fix").CompleteInput.UnmarshalTo(fix); err != nil {
					t.Fatal(err)
				}
				const want = "Main changed the same lines as this change, in docs/a.md. Keep both changes, and remove every conflict marker."
				if fix.GetChecked().GetResult() != failed || fix.GetChecked().GetLog() != want ||
					fix.GetChecked().GetHead().GetRepository().GetCommit() != full("e1") {
					t.Errorf("the fixer was given %v", fix.GetChecked())
				}
				_, err = o.Tasks.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: "change/next/check"}))
				if connect.CodeOf(err) != connect.CodeNotFound {
					t.Errorf("a check of the head with markers was waited for: %v", err)
				}
			})
		})
	}
}

func TestAConflictThatIsNotRepairedLeavesTheHeadThatPassed(t *testing.T) {
	leave := func(string) string { return markers("e1") }
	for name, test := range map[string]struct {
		change func(*team)
		rounds int32
		fixes  int32
		reason string
	}{
		"the repair fails": {change: func(s *team) {
			s.fixFails = &work.Failure{Reason: taskv1.Reason_REASON_NOT_PERMITTED, Explanation: "no repair"}
		}, fixes: 1, reason: "no repair"},
		"the fixer leaves it as it is":  {change: func(*team) {}, fixes: 1},
		"it cannot be published":        {change: func(s *team) { s.unpublishable = "e1" }, reason: "not published"},
		"no round is left for a repair": {change: func(*team) {}, rounds: 1},
	} {
		t.Run(name, func(t *testing.T) {
			simulate(t, func(t *testing.T, o *worktest.Office) {
				s := conflicting(leave)
				test.change(s)
				o.Worker("w", s.implementations()...).Start()
				got, err := worktest.Await(o, ask(t, o, &changev1.DevelopChangeRequest{Request: request(), MaxRounds: test.rounds}))
				if err != nil {
					t.Fatal(err)
				}
				head := got.GetPullRequest().GetHead()
				if head.GetRepository().GetCommit() != full("d1") || head.GetBase() != full("b0") {
					t.Errorf("it ended with %v, want d1 opened", got)
				}
				if (test.reason == "") != (got.RepairFailed == "") || !strings.Contains(got.RepairFailed, test.reason) {
					t.Errorf("the repair failed with %q, want %q", got.RepairFailed, test.reason)
				}
				if s.fixes.Load() != test.fixes || s.opens.Load() != 1 || s.rechecks.Load() != 0 {
					t.Errorf("there were %d fixes, %d pull requests, and %d second checks", s.fixes.Load(), s.opens.Load(), s.rechecks.Load())
				}
			})
		})
	}
}
