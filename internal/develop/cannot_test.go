package develop_test

import (
	"context"
	"encoding/json"
	"os/exec"
	"strings"
	"testing"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

const cannot = "the fixer says that nothing within the limits of the request does what it is for"

// givingUp is an editor that says the request cannot be done.
type givingUp struct{ *editor }

func (g givingUp) Edit(ctx context.Context, question, schema string, run func(context.Context, func(string) *exec.Cmd) error) (model.Answer, error) {
	answer, err := g.editor.Edit(ctx, question, schema, run)
	answer.Output, _ = json.Marshal(map[string]any{"title": g.title, "explanation": g.explanation, "cannot_be_done": true})
	return answer, err
}

func TestAFixerThatCannotDoTheRequestFailsTheRepairWithItsReason(t *testing.T) {
	t.Parallel()
	root, base, head := repository(t)
	fix := &changev1.FixChangeRequest{
		Patch: &changev1.Patch{Request: asking(base), Title: "Add a page", Explanation: "Because.", Diff: "d"},
		Checked: &changev1.Checked{
			Head: &changev1.Head{Repository: &changev1.Repository{Name: "o/r", Commit: head}, Base: base}, Result: failed,
		},
	}
	// It changes nothing, which would otherwise keep the change.
	fixer := givingUp{&editor{script: "true", title: "Add a page", explanation: "The way cannot work."}}

	task, _, err := run(t, develop.Writer{Editor: fixer, LocalRepositories: root}, develop.FixChange, fix)

	if err == nil || !strings.Contains(err.Error(), cannot+": The way cannot work.") {
		t.Errorf("it ended with %v", err)
	}
	if failure := task.Outcome.GetFailure(); failure.GetReason() != taskv1.Reason_REASON_NOT_POSSIBLE {
		t.Errorf("the task failed as %v", failure)
	}
}

func TestAFixerThatGivesUpIsHeardWhateverElseItDid(t *testing.T) {
	for name, test := range map[string]struct{ script, explanation, want string }{
		"it gave no reason":        {"true", " \n ", cannot + ": it gave no reason"},
		"it made an edit it can't": {"mkdir -p scripts && echo no >scripts/new.sh", "No way.", cannot + ": No way."},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root, base, head := repository(t)
			fix := &changev1.FixChangeRequest{
				Patch: &changev1.Patch{Request: asking(base), Title: "Add a page", Explanation: "Because.", Diff: "d"},
				Checked: &changev1.Checked{
					Head: &changev1.Head{Repository: &changev1.Repository{Name: "o/r", Commit: head}, Base: base}, Result: failed,
				},
			}
			fixer := givingUp{&editor{script: test.script, title: "Add a page", explanation: test.explanation}}

			task, _, err := run(t, develop.Writer{Editor: fixer, LocalRepositories: root}, develop.FixChange, fix)

			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("it ended with %v", err)
			}
			if failure := task.Outcome.GetFailure(); failure.GetReason() != taskv1.Reason_REASON_NOT_POSSIBLE {
				t.Errorf("the task failed as %v", failure)
			}
		})
	}
}

func TestAHeadThatPassedIsNotLandedAfterARepairThatIsNotPossible(t *testing.T) {
	for name, rank := range map[string]reviewv1.Rank{
		"blocking":   reviewv1.Rank_RANK_BLOCKING,
		"should fix": reviewv1.Rank_RANK_SHOULD_FIX,
	} {
		t.Run(name, func(t *testing.T) {
			simulate(t, func(t *testing.T, o *worktest.Office) {
				s := &team{good: "d1", review: func(string) ([]*reviewv1.Finding, error) {
					return []*reviewv1.Finding{finding(rank, "wrong")}, nil
				}}
				all := s.implementations()
				// The implementations are opaque, so the fixer is found by its place:
				// after those of develop and the writer.
				all[len(develop.Implementations())+1] = work.Implement(develop.FixChange, "fake", "1",
					func(context.Context, *work.Task, *changev1.FixChangeRequest) (work.Result[*changev1.Patch], error) {
						return work.Result[*changev1.Patch]{}, &work.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "in other words: why"}
					})
				o.Worker("w", all...).Start()

				got, err := worktest.Await(o, ask(t, o, &changev1.DevelopChangeRequest{Request: request()}))
				if err != nil {
					t.Fatal(err)
				}

				reasons := got.Landing.GetReasons()
				if got.GetPullRequest() == nil || s.lands.Load() != 0 || len(reasons) != 1 || reasons[0] != got.RepairFailed || !strings.Contains(reasons[0], "in other words: why") {
					t.Errorf("it ended with %v after %d landings", got, s.lands.Load())
				}
			})
		})
	}
}
