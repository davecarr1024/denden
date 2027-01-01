package develop_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/judge"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/review"
	"github.com/davecarr1024/denden/internal/task"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

const (
	passed = changev1.Checked_RESULT_PASSED
	failed = changev1.Checked_RESULT_FAILED

	roundLimit     = changev1.Developed_STOPPED_ROUND_LIMIT
	nothingChanged = changev1.Developed_STOPPED_NOTHING_CHANGED
)

func request() *changev1.ChangeRequest {
	return &changev1.ChangeRequest{
		Repository: &changev1.Repository{Name: "o/r", Commit: full("b0")}, Text: "do it", MayChange: []string{"a_test.go"},
	}
}

// team stands in for the models and for GitHub. A head passes the check if its
// patch is one that is good.
type team struct {
	good string
	// late is a patch whose head passes the check only the second time.
	late   string
	checks atomic.Int32
	// flaky is a patch whose head passes only when its failed run is run once more.
	flaky string
	// rechecks counts the attempts that were asked for such a run.
	rechecks atomic.Int32
	// checkedAgain runs before the verdict of such a run is given.
	checkedAgain func() error
	// review says what the reviewers find in a patch. By default they find nothing.
	review func(diff string) ([]*reviewv1.Finding, error)
	// opinion is the same for the second opinion.
	opinion func(diff string) ([]*reviewv1.Finding, error)
	// fix makes the next diff. By default it counts up: d1, d2, and so on. An empty
	// one means that there was no patch that may be published.
	fix func(diff string) string
	// fixFails is why no fix can be made, if none can.
	fixFails error
	// check runs before a verdict is given.
	check func(ctx context.Context) error
	// calls count the attempts that did each step.
	writes, fixes, opens, reviews, lands atomic.Int32
	// newer brings a patch up to main. By default main has not moved.
	newer func(*changev1.Patch) (*changev1.Patch, error)
	// keep answers instead of newer if a conflict is to be kept.
	keep func(*changev1.Patch) (*changev1.Patch, error)
	// unpublishable is a patch that cannot be published.
	unpublishable string
	// land answers for the publisher. By default a person has to land every change.
	land func(*changev1.LandChangeRequest) (*changev1.Landing, error)
	// question is what the owner is asked. By default nothing needs the owner.
	question *decisionv1.ApproveRequest
	// ordinary says that a rule may approve the change.
	ordinary bool
	// defects makes the review have a task of its own look for defects, in a repository
	// that is not o/r.
	defects string
	// writers are the tasks that wrote it, if a model may approve it.
	writers []string
	// explain has a model explain a change before the owner is asked, unless it fails.
	explain func() error
	// askAgain says that an approval does not hold on another base.
	askAgain bool
	// shown is what the fixer was last told that reviewers found.
	shown atomic.Pointer[[]*reviewv1.Finding]
}

// patch is a change that adds a file which holds the given text.
func patch(text string) *changev1.Patch {
	diff := "diff --git a/docs/a.md b/docs/a.md\nnew file mode 100644\n--- /dev/null\n+++ b/docs/a.md\n@@ -0,0 +1 @@\n+" + text + "\n"
	return &changev1.Patch{Request: request(), Diff: diff, Title: "Do it", Explanation: "Because."}
}

// moving returns a main that moves each time that it is looked at, for each of the
// names that the patch then gets. After that it stands still.
func moving(names ...string) func(*changev1.Patch) (*changev1.Patch, error) {
	var looks atomic.Int32
	return func(old *changev1.Patch) (*changev1.Patch, error) {
		n := int(looks.Add(1))
		if n > len(names) || names[n-1] == "" {
			return old, nil
		}
		moved := patch(names[n-1])
		moved.Request.Repository.Commit = full(fmt.Sprintf("b%x", n))
		return moved, nil
	}
}

// full makes a commit ID of a name of two digits.
func full(name string) string { return strings.Repeat(name, 20) }

// text returns what the file of a patch holds.
func text(p *changev1.Patch) string {
	return strings.TrimSpace(p.Diff[strings.LastIndexByte(p.Diff, '+')+1:])
}

func (s *team) implementations() []work.Implementation {
	return append(develop.Implementations(develop.Lessons{}),
		work.Implement(develop.WriteChange, "fake", "1", func(_ context.Context, _ *work.Task, in *changev1.WriteChangeRequest) (work.Result[*changev1.Patch], error) {
			s.writes.Add(1)
			first := patch("d1")
			first.Request = in.Request
			return work.Return(first)
		}),
		work.Implement(develop.FixChange, "fake", "1", func(_ context.Context, _ *work.Task, in *changev1.FixChangeRequest) (work.Result[*changev1.Patch], error) {
			s.fixes.Add(1)
			s.shown.Store(&in.Findings)
			if in.Checked.Result == failed && in.Checked.Log != "broken "+text(in.Patch) &&
				!strings.Contains(in.Checked.Log, "changed the same lines") {
				return work.Result[*changev1.Patch]{}, fmt.Errorf("the verdict %q is not about the patch %q", in.Checked.Log, text(in.Patch))
			}
			if s.fixFails != nil {
				return work.Result[*changev1.Patch]{}, s.fixFails
			}
			if s.fix != nil {
				diff := s.fix(text(in.Patch))
				if diff == "" {
					return work.Result[*changev1.Patch]{}, &work.Failure{Reason: taskv1.Reason_REASON_NOT_PERMITTED, Explanation: "refused"}
				}
				next := patch(diff)
				next.Request = in.Patch.Request
				return work.Return(next)
			}
			next := patch(fmt.Sprintf("d%c", text(in.Patch)[1]+1))
			next.Request = in.Patch.Request
			return work.Return(next)
		}),
		work.Implement(publish.UpdateChange, "fake", "1", func(_ context.Context, _ *work.Task, in *changev1.UpdateChangeRequest) (work.Result[*changev1.Patch], error) {
			newer := s.newer
			if in.KeepConflict && s.keep != nil {
				newer = s.keep
			}
			if newer == nil {
				return work.Return(in.Patch)
			}
			moved, err := newer(in.Patch)
			if err != nil {
				return work.Result[*changev1.Patch]{}, err
			}
			return work.Return(moved)
		}),
		work.Implement(publish.PublishChange, "fake", "1", func(_ context.Context, _ *work.Task, in *changev1.PublishChangeRequest) (work.Result[*changev1.Head], error) {
			base := in.Patch.Request.Repository
			if s.unpublishable != "" && text(in.Patch) == s.unpublishable {
				return work.Result[*changev1.Head]{}, &work.Failure{Reason: taskv1.Reason_REASON_NOT_PERMITTED, Explanation: "not published"}
			}
			return work.Return(&changev1.Head{
				Repository: &changev1.Repository{Name: base.Name, Commit: full(text(in.Patch))}, Base: base.Commit,
			})
		}),
		work.Implement(publish.CheckChange, "fake", "1", func(ctx context.Context, _ *work.Task, in *changev1.CheckChangeRequest) (work.Result[*changev1.Checked], error) {
			if s.check != nil {
				if err := s.check(ctx); err != nil {
					return work.Result[*changev1.Checked]{}, err
				}
			}
			name := in.Head.Repository.Commit[:2]
			if in.FailedRunUrl != "" {
				if in.FailedRunUrl != "run/"+name {
					return work.Result[*changev1.Checked]{}, fmt.Errorf("the run %q is not of %s", in.FailedRunUrl, name)
				}
				s.rechecks.Add(1)
				if s.checkedAgain != nil {
					if err := s.checkedAgain(); err != nil {
						return work.Result[*changev1.Checked]{}, err
					}
				}
				if name == s.flaky {
					return work.Return(&changev1.Checked{Head: in.Head, Result: passed, FailedBeforeUrl: in.FailedRunUrl})
				}
			}
			if strings.Contains(s.good, name) && (name != s.late || s.checks.Add(1) > 1) {
				return work.Return(&changev1.Checked{Head: in.Head, Result: passed})
			}
			return work.Return(&changev1.Checked{Head: in.Head, Result: failed, Log: "broken " + name, RunUrl: "run/" + name})
		}),
		work.Implement(review.ReviewChange, "fake", "1", func(ctx context.Context, t *work.Task, in *reviewv1.ReviewChangeRequest) (work.Result[*reviewv1.Findings], error) {
			s.reviews.Add(1)
			if s.defects != "" {
				return work.HandOff(work.Submit(ctx, t, "defects", review.FindDefects, &reviewv1.FindDefectsRequest{}))
			}
			if in.Change.Repository != "o/r" || strings.HasPrefix(in.Change.Head, "d") != (in.Change.Base == full("b0")) {
				return work.Result[*reviewv1.Findings]{}, fmt.Errorf("a review of %v was asked for", in.Change)
			}
			return found(s.review, in.Change)
		}),
		work.Implement(review.FindDefects, "codex/a", "1", func(context.Context, *work.Task, *reviewv1.FindDefectsRequest) (work.Result[*reviewv1.Findings], error) {
			return work.Return(&reviewv1.Findings{})
		}),
		work.Implement(review.Prepare, "fake", "1", func(_ context.Context, _ *work.Task, in *reviewv1.PrepareReviewRequest) (work.Result[*reviewv1.Material], error) {
			return work.Return(&reviewv1.Material{Change: in.Change, Files: []*reviewv1.File{{Path: "docs/a.md"}}})
		}),
		work.Implement(review.SecondOpinion, "fake", "1", func(_ context.Context, _ *work.Task, in *reviewv1.SecondOpinionRequest) (work.Result[*reviewv1.Findings], error) {
			return found(s.opinion, in.Material.Change)
		}),
		work.Implement(review.AvailableOpinion, "fake", "1", func(_ context.Context, _ *work.Task, in *reviewv1.AvailableOpinionRequest) (work.Result[*reviewv1.Findings], error) {
			return found(s.opinion, in.Material.Change)
		}),
		work.Implement(publish.AssessChange, "fake", "1", func(context.Context, *work.Task, *changev1.AssessChangeRequest) (work.Result[*changev1.Assessment], error) {
			if s.ordinary {
				return work.Return(&changev1.Assessment{Ordinary: true})
			}
			return work.Return(&changev1.Assessment{Reasons: []string{"a person has to approve it"}, Writers: s.writers})
		}),
		work.Implement(publish.OpenChange, "fake", "1", func(_ context.Context, _ *work.Task, in *changev1.OpenChangeRequest) (work.Result[*changev1.PullRequest], error) {
			s.opens.Add(1)
			if full(text(in.Patch)) != in.Checked.Head.Repository.Commit {
				return work.Result[*changev1.PullRequest]{}, errors.New("the verdict is about another patch")
			}
			return work.Return(&changev1.PullRequest{Number: 7, Head: in.Checked.Head})
		}),
		work.Implement(publish.AskOwner, "fake", "1", func(_ context.Context, t *work.Task, in *changev1.AskOwnerRequest) (work.Result[*changev1.Asked], error) {
			if s.question == nil || in.Approved != "" && !s.askAgain {
				return work.Return(&changev1.Asked{})
			}
			if s.question.Brief == nil {
				return work.Result[*changev1.Asked]{}, &work.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "no question"}
			}
			question := proto.CloneOf(s.question)
			question.Subject = publish.Subject(task.Root(t.ID), in.Patch)
			question.Repository = in.Patch.Request.Repository.Name
			if question.Head == "" {
				question.Head = in.Head
			}
			if in.Explained == "" && s.explain != nil {
				return work.Return(&changev1.Asked{Unexplained: &changev1.ExplainChangeRequest{Patch: in.Patch}})
			}
			return work.Return(&changev1.Asked{Question: question})
		}),
		work.Implement(judge.ExplainChange, "fake", "1", func(context.Context, *work.Task, *changev1.ExplainChangeRequest) (work.Result[*changev1.Consequences], error) {
			if err := s.explain(); err != nil {
				return work.Result[*changev1.Consequences]{}, err
			}
			return work.Return(&changev1.Consequences{Changes: "a", CouldGoWrong: "b", WayBack: "c"})
		}),
		work.Implement(publish.LandChange, "fake", "1", func(_ context.Context, _ *work.Task, in *changev1.LandChangeRequest) (work.Result[*changev1.Landing], error) {
			s.lands.Add(1)
			if s.land == nil {
				return work.Return(&changev1.Landing{Reasons: []string{"a person lands"}})
			}
			landing, err := s.land(in)
			if err != nil {
				return work.Result[*changev1.Landing]{}, err
			}
			return work.Return(landing)
		}))
}

// found is what a reviewer says about a change.
func found(reviewer func(string) ([]*reviewv1.Finding, error), change *reviewv1.Change) (work.Result[*reviewv1.Findings], error) {
	if reviewer == nil {
		return work.Return(&reviewv1.Findings{})
	}
	findings, err := reviewer(change.Head[:2])
	if err != nil {
		return work.Result[*reviewv1.Findings]{}, err
	}
	return work.Return(&reviewv1.Findings{Findings: findings})
}

func simulate(t *testing.T, test func(*testing.T, *worktest.Office)) {
	t.Helper()
	t.Parallel()
	synctest.Test(t, func(t *testing.T) { test(t, worktest.Simulated(t, 3*time.Second, decision.Approve.Name)) })
}

func ask(t *testing.T, o *worktest.Office, in *changev1.DevelopChangeRequest) work.Handle[*changev1.Developed] {
	t.Helper()
	h, err := work.Submit(t.Context(), work.Client{Tasks: o.Tasks, CapMicrodollars: 1_000_000}, "change", develop.DevelopChange, in)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestAChangeGoesThroughRoundsUntilItPassesOrStops(t *testing.T) {
	for name, test := range map[string]struct {
		team      *team
		maxRounds int32
		rounds    int32
		head      string
		stopped   changev1.Developed_Stopped
	}{
		"it passes at once":             {team: &team{good: "d1"}, rounds: 1, head: "d1"},
		"a failure is fixed":            {team: &team{good: "d2"}, rounds: 2, head: "d2"},
		"the last round may pass":       {team: &team{good: "d5"}, rounds: 5, head: "d5"},
		"five rounds are the default":   {team: &team{good: "d6"}, rounds: 5, head: "d5", stopped: roundLimit},
		"one round is no fix":           {team: &team{good: "d2"}, maxRounds: 1, rounds: 1, head: "d1", stopped: roundLimit},
		"the most rounds fit in a tree": {team: &team{good: "d6 c1 c2", newer: moving("", "", "", "", "c1", "c2")}, maxRounds: 6, rounds: 6, head: "c2"},
		"a fix that changes nothing": {
			team: &team{fix: func(diff string) string { return diff }}, rounds: 2, head: "d1", stopped: nothingChanged,
		},
	} {
		t.Run(name, func(t *testing.T) {
			simulate(t, func(t *testing.T, o *worktest.Office) {
				o.Worker("w", test.team.implementations()...).Start()
				got, err := worktest.Await(o, ask(t, o, &changev1.DevelopChangeRequest{Request: request(), MaxRounds: test.maxRounds}))
				if err != nil {
					t.Fatal(err)
				}
				if got.Rounds != test.rounds || got.Checked.Head.Repository.Commit != full(test.head) || got.GetStopped() != test.stopped {
					t.Errorf("it ended with %v, want head %s after %d rounds and %s", got, test.head, test.rounds, test.stopped)
				}
				opened := int32(0)
				if test.stopped == changev1.Developed_STOPPED_UNSPECIFIED {
					opened = 1
				}
				if test.team.lands.Load() != opened || len(got.Landing.GetReasons()) != int(opened) {
					t.Errorf("landing was asked for %d times, and gave %v", test.team.lands.Load(), got.Landing)
				}
				if test.team.opens.Load() != opened || got.GetPullRequest().GetNumber() != 7*opened {
					t.Errorf("%d pull requests were opened, and it returned %v", test.team.opens.Load(), got.GetPullRequest())
				}
				if test.team.writes.Load() != 1 || test.team.fixes.Load() != test.rounds-1 {
					t.Errorf("there were %d writes and %d fixes in %d rounds", test.team.writes.Load(), test.team.fixes.Load(), test.rounds)
				}
			})
		})
	}
}

func TestAFailedHeadThatNothingChangedIsCheckedOnceMore(t *testing.T) {
	same := func(diff string) string { return diff }
	// Main moves while the second check runs.
	var moved atomic.Bool
	meanwhile := func(old *changev1.Patch) (*changev1.Patch, error) {
		if !moved.Load() || text(old) != "d1" {
			return old, nil
		}
		next := patch("c1")
		next.Request.Repository.Commit = full("b1")
		return next, nil
	}
	blocks := func(diff string) ([]*reviewv1.Finding, error) {
		if diff == "d1" {
			return []*reviewv1.Finding{finding(reviewv1.Rank_RANK_BLOCKING, "wrong")}, nil
		}
		return nil, nil
	}
	// The fixer leaves d1 as it is, then repairs what blocks, and leaves that too.
	var asked atomic.Int32
	between := func(diff string) string {
		if asked.Add(1) == 1 {
			return diff
		}
		return "d2"
	}
	for name, test := range map[string]struct {
		team                      *team
		head                      string
		rounds, rechecks, reviews int32
		stopped                   changev1.Developed_Stopped
	}{
		"it passes": {team: &team{flaky: "d1", fix: same}, head: "d1", rounds: 2, rechecks: 1, reviews: 1},
		"it fails":  {team: &team{fix: same}, head: "d1", rounds: 2, rechecks: 1, stopped: nothingChanged},
		"main moves meanwhile": {
			team: &team{flaky: "d1", good: "c1", fix: same, newer: meanwhile, checkedAgain: func() error { moved.Store(true); return nil }},
			head: "c1", rounds: 2, rechecks: 1, reviews: 1,
		},
		"a repair gets none": {team: &team{good: "d2"}, head: "d2", rounds: 2, reviews: 1},
		"only once for a change": {
			team: &team{flaky: "d1", fix: between, review: blocks},
			head: "d1", rounds: 4, rechecks: 1, reviews: 1,
		},
	} {
		t.Run(name, func(t *testing.T) {
			simulate(t, func(t *testing.T, o *worktest.Office) {
				s := test.team
				o.Worker("w", s.implementations()...).Start()
				got, err := worktest.Await(o, ask(t, o, &changev1.DevelopChangeRequest{Request: request(), MaxRounds: 4}))
				if err != nil {
					t.Fatal(err)
				}
				if got.Rounds != test.rounds || got.Checked.Head.Repository.Commit != full(test.head) || got.GetStopped() != test.stopped {
					t.Errorf("it ended with %v, want head %s after %d rounds and %s", got, test.head, test.rounds, test.stopped)
				}
				if s.writes.Load() != 1 || s.rechecks.Load() != test.rechecks || s.reviews.Load() != test.reviews {
					t.Errorf("there were %d writes, %d second checks, and %d reviews, want 1, %d, and %d",
						s.writes.Load(), s.rechecks.Load(), s.reviews.Load(), test.rechecks, test.reviews)
				}
			})
		})
	}
}

// As with any check, a second one that gives no verdict ends the change.
func TestASecondCheckWithoutAVerdictFailsTheChange(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		s := &team{fix: func(diff string) string { return diff }, checkedAgain: func() error {
			return &work.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "no run"}
		}}
		o.Worker("w", s.implementations()...).Start()
		got, err := worktest.Await(o, ask(t, o, &changev1.DevelopChangeRequest{Request: request()}))
		if err == nil || !strings.Contains(err.Error(), "no run") || s.opens.Load() != 0 {
			t.Errorf("it ended with %v, %v, want the failure of the second check", got, err)
		}
	})
}

func finding(rank reviewv1.Rank, problem string) *reviewv1.Finding {
	return &reviewv1.Finding{Rank: rank, File: "docs/a.md", Problem: problem, Source: "defects"}
}

func problems(found []*reviewv1.Finding) string {
	var all []string
	for _, f := range found {
		all = append(all, f.Problem)
	}
	return strings.Join(all, ", ")
}

func TestWhatReviewersFindGoesBackToTheWriter(t *testing.T) {
	const (
		blocking  = reviewv1.Rank_RANK_BLOCKING
		shouldFix = reviewv1.Rank_RANK_SHOULD_FIX
		minor     = reviewv1.Rank_RANK_MINOR
	)
	// in returns reviewers that find the same in some patches and nothing in others.
	in := func(diffs string, found ...*reviewv1.Finding) func(string) ([]*reviewv1.Finding, error) {
		return func(diff string) ([]*reviewv1.Finding, error) {
			if strings.Contains(diffs, diff) {
				return found, nil
			}
			return nil, nil
		}
	}
	all := []*reviewv1.Finding{finding(blocking, "wrong"), finding(shouldFix, "long"), finding(minor, "ugly")}
	broken := func(string) ([]*reviewv1.Finding, error) {
		return nil, &work.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "too large"}
	}
	same := func(diff string) string { return diff }
	for name, test := range map[string]struct {
		team          *team
		withoutReview bool
		rounds        int32
		reviews       int32
		head          string
		// open is what is left open at the end, and shown is what the fixer saw last.
		open, shown, skipped string
		repairFailed         string
	}{
		"what blocks is repaired": {
			team: &team{good: "d1 d2", review: in("d1", all...)}, rounds: 2, reviews: 2, head: "d2", shown: "wrong, long",
		},
		"what should be fixed is repaired twice, and then only told": {
			team: &team{good: "d1 d2 d3", review: in("d1 d2 d3", all[1:]...)}, rounds: 3, reviews: 3, head: "d3", open: "long, ugly", shown: "long",
		},
		"what should be fixed is only told after the last round": {
			team: &team{good: "d5", review: in("d5", all[1])}, rounds: 5, reviews: 1, head: "d5", open: "long",
		},
		"what should be fixed elsewhere is only told": {
			team: &team{good: "d1", review: in("d1", &reviewv1.Finding{Rank: shouldFix, File: "docs/b.md", Problem: "old"})}, rounds: 1, reviews: 1, head: "d1", open: "old",
		},
		"what is minor is only told": {
			team: &team{good: "d1", review: in("d1", all[2])}, rounds: 1, reviews: 1, head: "d1", open: "ugly",
		},
		"what still blocks after the last round is told": {
			team: &team{good: "d1 d2 d3 d4 d5", review: in("d1 d2 d3 d4 d5", all[0])}, rounds: 5, reviews: 5, head: "d5", open: "wrong", shown: "wrong",
		},
		"a dispute costs no second review": {
			team: &team{good: "d1", fix: same, review: in("d1", all...)}, rounds: 2, reviews: 1, head: "d1", open: "wrong, long, ugly", shown: "wrong, long",
		},
		"a repair that breaks the check is repaired with the findings in view": {
			team: &team{good: "d1 d3", review: in("d1", all...)}, rounds: 3, reviews: 2, head: "d3", shown: "wrong, long",
		},
		"a head that passed is not lost to a repair that fails": {
			team: &team{good: "d1", review: in("d1", all[0])}, rounds: 5, reviews: 1, head: "d1", open: "wrong", shown: "wrong",
		},
		"a head that passed is not lost to a repair that gives no patch": {
			team:   &team{good: "d1", review: in("d1", all[0]), fix: func(string) string { return "" }},
			rounds: 2, reviews: 1, head: "d1", open: "wrong", shown: "wrong", repairFailed: "change/next/round failed: ",
		},
		"a head that passed is not lost to a repair that cannot be paid": {
			team: &team{good: "d1", review: in("d1", all[0]), fixFails: &work.Failure{
				Reason: taskv1.Reason_REASON_BUDGET_EXHAUSTED, Explanation: "every price was refused",
			}},
			rounds: 2, reviews: 1, head: "d1", open: "wrong", shown: "wrong", repairFailed: "change/next/round failed: ",
		},
		// Three rounds were begun, but the first one can only know of two.
		"a repair that fails after a failed check counts as begun": {
			team: &team{good: "d1", review: in("d1", all[0]), fix: func(diff string) string {
				if diff == "d1" {
					return "d2"
				}
				return ""
			}},
			rounds: 2, reviews: 1, head: "d1", open: "wrong", shown: "wrong", repairFailed: "change/next/round failed: ",
		},
		"what breaks on a newer main is repaired with the findings in view": {
			team: &team{good: "d1 c3", newer: moving("", "c2"), review: in("d1", all[1]), fix: func(diff string) string {
				if diff == "c2" {
					return "c3"
				}
				return "d1"
			}},
			rounds: 3, reviews: 2, head: "c3", shown: "long",
		},
		"a head that passes late is reviewed": {
			team: &team{good: "d1", late: "d1", fix: same, review: in("d1", all[2])}, rounds: 2, reviews: 1, head: "d1", open: "ugly",
		},
		"a repair that passes late has a review of its own": {
			team:   &team{good: "d1 d2", late: "d2", fix: func(string) string { return "d2" }, review: in("d1", all[0])},
			rounds: 3, reviews: 2, head: "d2", shown: "wrong",
		},
		"a review that fails loses no change": {
			team: &team{good: "d1", review: broken, opinion: broken}, rounds: 1, reviews: 1, head: "d1",
			skipped: "change/next/review failed: too large\nchange/next/second-opinion failed: too large",
		},
		"what only the second opinion finds is repaired": {
			team: &team{good: "d1 d2", review: in("d1", all[2]), opinion: in("d1", all[0])}, rounds: 2, reviews: 2, head: "d2", shown: "wrong",
		},
		"a second opinion that fails hides nothing": {
			team: &team{good: "d1 d2", review: in("d1", all[0]), opinion: broken}, rounds: 2, reviews: 2, head: "d2", shown: "wrong",
			skipped: "change/next/round/next/second-opinion failed: too large",
		},
		"a review that fails does not hide the second opinion": {
			team: &team{good: "d1 d2", review: broken, opinion: in("d1", all[0])}, rounds: 2, reviews: 2, head: "d2", shown: "wrong",
			skipped: "change/next/round/next/review failed: too large",
		},
		"a person may do without": {
			team: &team{good: "d1", review: in("d1", all...)}, withoutReview: true, rounds: 1, head: "d1",
		},
	} {
		t.Run(name, func(t *testing.T) {
			simulate(t, func(t *testing.T, o *worktest.Office) {
				o.Worker("w", test.team.implementations()...).Start()
				got, err := worktest.Await(o, ask(t, o, &changev1.DevelopChangeRequest{Request: request(), WithoutReview: test.withoutReview}))
				if err != nil {
					t.Fatal(err)
				}
				if got.Rounds != test.rounds || got.GetPullRequest().GetHead().GetRepository().GetCommit() != full(test.head) || test.team.opens.Load() != 1 {
					t.Errorf("it ended with %v after %d pull requests, want one for %s after %d rounds", got, test.team.opens.Load(), test.head, test.rounds)
				}
				if open := problems(got.Reviewed.GetFindings()); open != test.open || got.Reviewed.GetSkipped() != test.skipped {
					t.Errorf("%q is open and the review was skipped for %q, want %q and %q", open, got.Reviewed.GetSkipped(), test.open, test.skipped)
				}
				if why := got.RepairFailed; (why != "") != (test.repairFailed != "") || !strings.HasPrefix(why, test.repairFailed) || why != "" && !strings.HasSuffix(why, "refused") {
					t.Errorf("the repair failed for %q, want %q and the reason", why, test.repairFailed)
				}
				if test.team.reviews.Load() != test.reviews {
					t.Errorf("there were %d reviews, want %d", test.team.reviews.Load(), test.reviews)
				}
				shown := ""
				if last := test.team.shown.Load(); last != nil {
					shown = problems(*last)
				}
				if shown != test.shown {
					t.Errorf("the fixer was last shown %q, want %q", shown, test.shown)
				}
			})
		})
	}
}

func TestAChangeIsBroughtUpToAMainThatMoved(t *testing.T) {
	base, first, second := full("b0"), full("b1"), full("b2")
	conflict := func(*changev1.Patch) (*changev1.Patch, error) {
		return nil, &work.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "the same lines"}
	}
	blocked := func(diff string) ([]*reviewv1.Finding, error) {
		if diff == "c1" {
			return []*reviewv1.Finding{finding(reviewv1.Rank_RANK_BLOCKING, "wrong")}, nil
		}
		return nil, nil
	}
	longer := func(string) ([]*reviewv1.Finding, error) {
		return []*reviewv1.Finding{finding(reviewv1.Rank_RANK_SHOULD_FIX, "long")}, nil
	}
	for name, test := range map[string]struct {
		team                   *team
		head, base             string
		rounds, fixes, reviews int32
	}{
		"before the review":           {&team{good: "d1 c1", newer: moving("c1")}, "c1", first, 1, 0, 1},
		"after the review":            {&team{good: "d1 c2", newer: moving("", "c2")}, "c2", second, 1, 0, 2},
		"twice":                       {&team{good: "d1 c1 c2 c3", newer: moving("c1", "c2", "c3")}, "c2", second, 1, 0, 1},
		"but not if it does not fit":  {&team{good: "d1", newer: conflict}, "d1", base, 1, 0, 1},
		"but not if it is blocked":    {&team{good: "d1 c1", newer: moving("c1", "", "c2"), fix: func(string) string { return "c1" }, review: blocked}, "c1", first, 2, 1, 1},
		"a repair before its check":   {&team{good: "c1", newer: moving("c1")}, "c1", first, 2, 1, 1},
		"in no round of its own":      {&team{good: "d1 c4", newer: moving("", "", "c4"), review: longer}, "c4", full("b3"), 3, 2, 2},
		"which is not counted":        {&team{good: "c1 c2 c3", newer: moving("c1", "c2", "c3")}, "c3", full("b3"), 2, 1, 1},
		"but not if that conflicts":   {&team{good: "d2", newer: conflict}, "d2", base, 2, 1, 1},
		"and repaired if that breaks": {&team{good: "d1 c3", newer: moving("c1"), fix: func(string) string { return "c3" }}, "c3", first, 2, 1, 1},
		"and back if that fails":      {&team{good: "d1", newer: moving("c1"), fix: func(old string) string { return old }}, "d1", base, 2, 1, 1},
		"or fails after the review":   {&team{good: "d1", newer: moving("", "c2"), fix: func(old string) string { return old }}, "d1", base, 2, 1, 1},
		"and back if nobody fixes it": {&team{good: "d1", newer: moving("c1"), fix: func(string) string { return "" }}, "d1", base, 1, 1, 1},
		"nor after the review":        {&team{good: "d1", newer: moving("", "c2"), fix: func(string) string { return "" }}, "d1", base, 1, 1, 1},
		"and repaired after a review": {&team{good: "d1 c1 c3", newer: moving("c1"), fix: func(string) string { return "c3" }, review: blocked}, "c3", first, 2, 1, 2},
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
				if s.writes.Load() != 1 || s.fixes.Load() != test.fixes || s.reviews.Load() != test.reviews || s.opens.Load() != 1 {
					t.Errorf("there were %d writes, %d fixes, %d reviews, and %d pull requests, want 1, %d, %d, and 1",
						s.writes.Load(), s.fixes.Load(), s.reviews.Load(), s.opens.Load(), test.fixes, test.reviews)
				}
			})
		})
	}
}

func TestAStepThatCouldNotBeSubmittedIsSubmittedAgain(t *testing.T) {
	// Two rounds, with a review of each and four looks at main submit
	// this many tasks after the first.
	const afterFirst = 24
	for n := range afterFirst {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			simulate(t, func(t *testing.T, o *worktest.Office) {
				s := &team{good: "d1 d2", review: func(diff string) ([]*reviewv1.Finding, error) {
					if diff == "d2" {
						return nil, nil
					}
					return []*reviewv1.Finding{finding(reviewv1.Rank_RANK_BLOCKING, "wrong")}, nil
				}}
				asked := ask(t, o, &changev1.DevelopChangeRequest{Request: request()})
				through := func(_ context.Context, call func() error) error { return call() }
				o.Tasks.Next("Submit", append(worktest.Times(n, through), worktest.Refused(connect.CodeInvalidArgument))...)
				o.Worker("w", s.implementations()...).Start()
				got, err := worktest.Await(o, asked)
				if err != nil || got.Rounds != 2 || got.GetPullRequest().GetHead().GetRepository().GetCommit() != full("d2") {
					t.Errorf("it ended with %v, %v, want a pull request for d2 after 2 rounds", got, err)
				}
				if s.writes.Load() != 1 || s.fixes.Load() != 1 || s.reviews.Load() != 2 || s.opens.Load() != 1 {
					t.Errorf("there were %d writes, %d fixes, %d reviews, and %d pull requests, want 1, 1, 2, and 1",
						s.writes.Load(), s.fixes.Load(), s.reviews.Load(), s.opens.Load())
				}
				// The first case repeats nothing but the step that it lost.
				if calls := o.Tasks.Calls("Submit"); n == 0 && calls != afterFirst+2 {
					t.Errorf("%d calls submitted tasks, want %d, so that each case loses one", calls, afterFirst+2)
				}
			})
		})
	}
}

func TestAWorkerThatStopsDuringACheckLosesNoPaidWork(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		checking := make(chan struct{}, 1)
		first := &team{check: func(ctx context.Context) error {
			checking <- struct{}{}
			<-ctx.Done()
			return ctx.Err()
		}}
		w := o.Worker("first", first.implementations()...).Start()
		asked := ask(t, o, &changev1.DevelopChangeRequest{Request: request()})
		<-checking
		w.Stop()
		w.Wait()

		second := &team{good: "d2"}
		o.Worker("second", second.implementations()...).Start()
		got, err := worktest.Await(o, asked)
		if err != nil {
			t.Fatal(err)
		}
		if got.Rounds != 2 || got.GetPullRequest() == nil {
			t.Errorf("it ended with %v, want a pull request after 2 rounds", got)
		}
		if first.writes.Load() != 1 || second.writes.Load() != 0 || second.fixes.Load() != 1 {
			t.Errorf("there were %d and %d writes, and %d fixes, want 1, 0, and 1",
				first.writes.Load(), second.writes.Load(), second.fixes.Load())
		}
	})
}

func TestTheOpenedHeadIsAskedToBeLandedWithItsReview(t *testing.T) {
	found := []*reviewv1.Finding{finding(reviewv1.Rank_RANK_MINOR, "ugly")}
	land := func(in *changev1.LandChangeRequest) (*changev1.Landing, error) {
		head := in.PullRequest.Head.Repository.Commit
		if in.PullRequest.Number != 7 || full(text(in.Patch)) != head || in.Review != "change/next/review" || in.SecondOpinion != "change/next/second-opinion" {
			return nil, &work.Failure{Reason: taskv1.Reason_REASON_INVALID_INPUT, Explanation: "refused"}
		}
		return &changev1.Landing{Commit: head}, nil
	}
	for name, test := range map[string]struct {
		withoutReview bool
		commit        string
		reasons       []string
	}{
		"it lands":                          {commit: full("d1")},
		"a failure leaves the pull request": {withoutReview: true, reasons: []string{"change/next/land failed: refused"}},
	} {
		t.Run(name, func(t *testing.T) {
			simulate(t, func(t *testing.T, o *worktest.Office) {
				s := &team{good: "d1", land: land, review: func(string) ([]*reviewv1.Finding, error) { return found, nil }}
				o.Worker("w", s.implementations()...).Start()
				got, err := worktest.Await(o, ask(t, o, &changev1.DevelopChangeRequest{Request: request(), WithoutReview: test.withoutReview}))
				if err != nil {
					t.Fatal(err)
				}
				if got.GetPullRequest() == nil || got.Landing.GetCommit() != test.commit || !slices.Equal(got.Landing.GetReasons(), test.reasons) {
					t.Errorf("it ended with %v, want %q landed, or left for %q", got, test.commit, test.reasons)
				}
			})
		})
	}
}

func TestAPullRequestThatCannotBeOpenedFailsTheChange(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		implementations := (&team{good: "d1"}).implementations()
		implementations[len(implementations)-4] = work.Implement(publish.OpenChange, "fake", "1", func(context.Context, *work.Task, *changev1.OpenChangeRequest) (work.Result[*changev1.PullRequest], error) {
			return work.Result[*changev1.PullRequest]{}, &work.Failure{Reason: taskv1.Reason_REASON_INVALID_INPUT, Explanation: "refused"}
		})
		o.Worker("w", implementations...).Start()
		if got, err := worktest.Await(o, ask(t, o, &changev1.DevelopChangeRequest{Request: request()})); err == nil || !strings.Contains(err.Error(), "refused") {
			t.Errorf("it ended with %v, %v, want the refusal", got, err)
		}
	})
}

func TestARequestThatCannotBeWorkedOnIsRefused(t *testing.T) {
	without := func(change func(*changev1.ChangeRequest)) *changev1.DevelopChangeRequest {
		r := request()
		change(r)
		return &changev1.DevelopChangeRequest{Request: r}
	}
	for name, test := range map[string]struct {
		in   *changev1.DevelopChangeRequest
		want string
	}{
		"nothing":          {&changev1.DevelopChangeRequest{}, "needs a repository"},
		"no repository":    {without(func(r *changev1.ChangeRequest) { r.Repository.Name = "" }), "needs a repository"},
		"no commit":        {without(func(r *changev1.ChangeRequest) { r.Repository.Commit = "" }), "needs a repository"},
		"no text":          {without(func(r *changev1.ChangeRequest) { r.Text = "" }), "needs a repository"},
		"too many rounds":  {&changev1.DevelopChangeRequest{Request: request(), MaxRounds: 8}, "at most 6 rounds"},
		"negative rounds":  {&changev1.DevelopChangeRequest{Request: request(), MaxRounds: -1}, "at most 6 rounds"},
		"too many updates": {&changev1.DevelopChangeRequest{Request: request(), Updates: 3}, "at most 2 times"},
		"no round left":    {&changev1.DevelopChangeRequest{Request: request(), FinishedRounds: 3}, "no round is left"},
		"a negative past":  {&changev1.DevelopChangeRequest{Request: request(), FinishedRounds: -1}, "no round is left"},
		"a past without a patch": {
			&changev1.DevelopChangeRequest{Request: request(), FinishedRounds: 1, LastChecked: &changev1.Checked{}}, "only a finished round",
		},
		"a patch without a past": {
			&changev1.DevelopChangeRequest{Request: request(), LastPatch: patch("d1"), LastChecked: &changev1.Checked{}}, "only a finished round",
		},
	} {
		t.Run(name, func(t *testing.T) {
			simulate(t, func(t *testing.T, o *worktest.Office) {
				s := &team{}
				o.Worker("w", s.implementations()...).Start()
				_, err := worktest.Await(o, ask(t, o, test.in))
				var failure *work.Failure
				if !errors.As(err, &failure) || failure.Reason != taskv1.Reason_REASON_INVALID_INPUT || !strings.Contains(failure.Explanation, test.want) {
					t.Errorf("the error is %v, want invalid input that says %q", err, test.want)
				}
				if s.writes.Load()+s.fixes.Load() != 0 {
					t.Error("a model was asked")
				}
			})
		})
	}
}

func TestAPatchMustAnswerItsRequest(t *testing.T) {
	for name, test := range map[string]struct {
		change func(*changev1.Patch)
		want   string
	}{
		"good":                 {func(*changev1.Patch) {}, ""},
		"a wider permission":   {func(p *changev1.Patch) { p.Request.MayChange = append(p.Request.MayChange, "b_test.go") }, "another request"},
		"no request":           {func(p *changev1.Patch) { p.Request = nil }, "another request"},
		"no change":            {func(p *changev1.Patch) { p.Diff = "" }, "changes nothing"},
		"too large":            {func(p *changev1.Patch) { p.Diff = strings.Repeat("x", 256<<10+1) }, "takes more than"},
		"as large as allowed":  {func(p *changev1.Patch) { p.Diff += strings.Repeat("x", 256<<10-len(p.Diff)) }, ""},
		"no title":             {func(p *changev1.Patch) { p.Title = "" }, "a title and an explanation"},
		"a title of two lines": {func(p *changev1.Patch) { p.Title = "a\nb" }, "longer than a line"},
		"a file it may not change": {
			func(p *changev1.Patch) { p.Diff = strings.ReplaceAll(p.Diff, "docs/a.md", "Makefile") }, "is not under cmd/",
		},
		"no explanation": {func(p *changev1.Patch) { p.Explanation = "" }, "a title and an explanation"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := patch("d1")
			test.change(p)
			expect(t, check(t, develop.WriteChange, &changev1.WriteChangeRequest{Request: request()}, p), test.want)
			expect(t, check(t, develop.FixChange, &changev1.FixChangeRequest{Patch: patch("d0")}, p), test.want)
		})
	}
}

func TestAnEndMustFitItsRequest(t *testing.T) {
	pull := &changev1.Developed_PullRequest{PullRequest: &changev1.PullRequest{Number: 7, Head: &changev1.Head{
		Repository: &changev1.Repository{Name: "o/r", Commit: "d2"}, Base: full("b0"),
	}}}
	stop := &changev1.Developed_Stopped_{Stopped: roundLimit}
	for name, test := range map[string]struct {
		change func(*changev1.Developed)
		want   string
	}{
		"passed":                     {func(*changev1.Developed) {}, ""},
		"stopped":                    {func(d *changev1.Developed) { d.Checked.Result, d.End, d.Landing = failed, stop, nil }, ""},
		"another repository":         {func(d *changev1.Developed) { d.Checked.Head.Repository.Name = "o/other" }, "not for this repository"},
		"no more rounds than before": {func(d *changev1.Developed) { d.Rounds = 1 }, "cannot have taken 1 rounds"},
		"more rounds than allowed":   {func(d *changev1.Developed) { d.Rounds = 6 }, "cannot have taken 6 rounds"},
		"opened for another head":    {func(d *changev1.Developed) { d.Checked.Head.Repository.Commit = "d3" }, "for another head"},
		"passed and stopped":         {func(d *changev1.Developed) { d.End = stop }, "if, and only if"},
		"failed and opened":          {func(d *changev1.Developed) { d.Checked.Result, d.End = failed, pull }, "if, and only if"},
		"not reviewed":               {func(d *changev1.Developed) { d.Reviewed = nil }, "must be reviewed"},
		"landed":                     {func(d *changev1.Developed) { d.Landing = &changev1.Landing{Commit: "d2"} }, ""},
		"another commit landed":      {func(d *changev1.Developed) { d.Landing = &changev1.Landing{Commit: "d3"} }, "than the head was landed"},
		"landed, and why not":        {func(d *changev1.Developed) { d.Landing.Commit = "d2" }, "or there are reasons why not"},
		"failed and landed":          {func(d *changev1.Developed) { d.Checked.Result, d.End = failed, stop }, "a head that passed was landed"},
		"no word on landing":         {func(d *changev1.Developed) { d.Landing = nil }, "a head that passed was landed"},
		"no reason":                  {func(d *changev1.Developed) { d.Checked.Result, d.End, d.Landing = failed, nil, nil }, "why it stopped"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			in := &changev1.DevelopChangeRequest{Request: request(), FinishedRounds: 1}
			out := &changev1.Developed{
				Checked: &changev1.Checked{
					Head: &changev1.Head{Repository: &changev1.Repository{Name: "o/r", Commit: "d2"}, Base: full("b0")}, Result: passed,
				},
				Rounds: 2, End: pull, Reviewed: &changev1.Reviewed{}, Landing: &changev1.Landing{Reasons: []string{"a person lands"}},
			}
			test.change(out)
			expect(t, check(t, develop.DevelopChange, in, out), test.want)
			expect(t, check(t, develop.NextStep, &changev1.NextStepRequest{Develop: in}, out), test.want)
		})
	}
}

func expect(t *testing.T, err error, want string) {
	t.Helper()
	if (err == nil) != (want == "") || err != nil && !strings.Contains(err.Error(), want) {
		t.Errorf("the error is %v, want %q", err, want)
	}
}

// check applies a contract's rules, as the server and the workers do.
func check[In, Out proto.Message](t *testing.T, c contract.Contract[In, Out], in In, out Out) error {
	t.Helper()
	input, err := anypb.New(in)
	if err != nil {
		t.Fatal(err)
	}
	output, err := anypb.New(out)
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.CheckOutput(input, output)
	return err
}

// The project of Denden wants two reviews of different providers and needs one. Another
// needs both, and waits for them.
func TestASecondOpinionIsAskedForAsTheProjectSays(t *testing.T) {
	t.Parallel()
	byCodex := []*taskv1.Attempt{{Implementation: "codex/a"}}
	for name, test := range map[string]struct {
		repository  string
		by          []*taskv1.Attempt
		want, skips string
	}{
		"both needed":      {"davecarr1024/elsewhere", byCodex, review.SecondOpinion.Name, ""},
		"one needed":       {"davecarr1024/denden", byCodex, review.AvailableOpinion.Name, ""},
		"Codex was out":    {"davecarr1024/denden", append(byCodex, &taskv1.Attempt{Quota: "codex-plan", QuotaLimited: true}, &taskv1.Attempt{Implementation: "claude-code/b", StandsInFor: "codex-plan"}), "", "one of two reviews, Codex was out"},
		"Codex was spared": {"davecarr1024/denden", append(byCodex, &taskv1.Attempt{Implementation: "claude-code/b", StandsInFor: "codex-plan"}), "", "one of two reviews, Codex was being spared"},
		"Claude reviewed":  {"davecarr1024/denden", []*taskv1.Attempt{{Implementation: "claude-code/b"}}, "", "one of two reviews, both would have been Claude's"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o := worktest.Simulated(t, time.Minute)
			o.Tasks.Alter(func(response any) {
				if got, ok := response.(*taskv1.GetResponse); ok && got.Task.GetId() == "change/next/review/defects" && len(got.Task.Attempts) > 0 {
					got.Task.Attempts = test.by
				}
			})
			s := &team{good: "d1", defects: test.repository}
			o.Worker("w", s.implementations()...).Start()
			asked := request()
			asked.Repository.Name = test.repository
			got, err := worktest.Await(o, ask(t, o, &changev1.DevelopChangeRequest{Request: asked}))
			if err != nil {
				t.Fatal(err)
			}
			var contract string
			if id := got.Reviewed.GetSecondOpinion(); id != "" {
				contract = o.Task(id).Contract
			}
			if contract != test.want || got.Reviewed.GetSkipped() != test.skips {
				t.Errorf("the second opinion is asked for as %q, and %q was skipped", contract, got.Reviewed.GetSkipped())
			}
		})
	}
}

// opinionated says no to every change, or fails to.
func opinionated(name string, err error) work.Implementation {
	return answering(name, changev1.Judgment_ANSWER_NO, err)
}

func answering(name string, answer changev1.Judgment_Answer, err error) work.Implementation {
	return work.Implement(judge.JudgeChange, name, "1", func(_ context.Context, _ *work.Task, in *changev1.JudgeChangeRequest) (work.Result[*changev1.Judgment], error) {
		if err != nil {
			return work.Result[*changev1.Judgment]{}, err
		}
		return work.Return(&changev1.Judgment{Answer: answer, Reason: strings.Join(in.Reasons, "; ")})
	})
}

func TestAModelThatDidNotWriteAChangeSaysWhetherItMayLand(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		s     *team
		fails error
		asked bool
		want  string
	}{
		"a model may approve it": {&team{good: "d1", writers: []string{"change/write"}}, nil, true, "change/next/judge"},
		"the judge fails":        {&team{good: "d1", writers: []string{"change/write"}}, &work.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "no"}, true, ""},
		"only a person may":      {&team{good: "d1"}, nil, false, ""},
		"a review failed": {&team{good: "d1", writers: []string{"change/write"}, review: func(string) ([]*reviewv1.Finding, error) {
			return nil, &work.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "no"}
		}}, nil, true, "change/next/judge"},
		"something is blocking it": {&team{good: "d1", writers: []string{"change/write"}, review: func(string) ([]*reviewv1.Finding, error) {
			return []*reviewv1.Finding{finding(reviewv1.Rank_RANK_BLOCKING, "wrong")}, nil
		}}, nil, false, ""},
		"the judge cannot be paid": {&team{good: "d1", writers: []string{"change/write"}},
			&work.Failure{Reason: taskv1.Reason_REASON_BUDGET_EXHAUSTED, Explanation: "no price fits"}, true, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o := worktest.Simulated(t, time.Minute)
			// The writer of the team is "fake", so its own judge gets nothing.
			o.Worker("w", append(test.s.implementations(), opinionated("fake/judge", errors.New("it judges its own work")))...).Start()
			o.Worker("other", opinionated("other/judge", test.fails)).Start()
			if _, err := worktest.Await(o, ask(t, o, &changev1.DevelopChangeRequest{Request: request(), MaxRounds: 1})); err != nil {
				t.Fatal(err)
			}
			opened := &changev1.OpenChangeRequest{}
			if err := o.Task("change/next/open").Input.UnmarshalTo(opened); err != nil {
				t.Fatal(err)
			}
			_, err := o.Tasks.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: "change/next/judge"}))
			if opened.Judgment != test.want || (err == nil) != test.asked {
				t.Errorf("the pull request names the judgment %q, want %q, and one was asked for: %t", opened.Judgment, test.want, err == nil)
			}
			if test.want != "" {
				if attempts := o.Task(test.want).Attempts; len(attempts) != 1 || attempts[0].Implementation != "other/judge" {
					t.Errorf("it was judged by %v", attempts)
				}
			}
		})
	}
}

func TestAJudgmentThatCouldNotBeAskedForIsAskedForAgain(t *testing.T) {
	t.Parallel()
	for n := range 12 {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			simulate(t, func(t *testing.T, o *worktest.Office) {
				s := &team{good: "d1", writers: []string{"change/write"}}
				asked := ask(t, o, &changev1.DevelopChangeRequest{Request: request(), MaxRounds: 1})
				through := func(_ context.Context, call func() error) error { return call() }
				o.Tasks.Next("Submit", append(worktest.Times(n, through), worktest.Refused(connect.CodeInvalidArgument))...)
				o.Worker("w", s.implementations()...).Start()
				o.Worker("other", opinionated("other/judge", nil)).Start()
				if got, err := worktest.Await(o, asked); err != nil || s.opens.Load() != 1 {
					t.Errorf("it ended with %v, %v after %d pull requests", got, err, s.opens.Load())
				}
				if state := o.Task("change/next/judge").State; state != taskv1.State_STATE_SUCCEEDED {
					t.Errorf("the judgment is %v", state)
				}
			})
		})
	}
}
