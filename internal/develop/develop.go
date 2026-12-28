// Package develop takes a change to a repository from a request to an open pull
// request whose head passed the check. It works in rounds: write or fix, publish,
// and check. Every step is a task, so nothing has to stay alive between them.
package develop

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"google.golang.org/protobuf/proto"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/work"
	"github.com/davecarr1024/denden/internal/workspace"
)

const (
	version = "v1"

	defaultRounds = 3
	// maxRounds is how many rounds fit into a tree of tasks, which each round
	// makes two levels deeper.
	maxRounds = 7
	// maxDiff is the most bytes of a patch, because the last step of a round
	// holds two of them.
	maxDiff = 256 << 10
)

// The contracts of developing a change.
var (
	DevelopChange = contract.Must[*changev1.DevelopChangeRequest, *changev1.Developed]("denden.change.v1.ChangeService.DevelopChange").
			Promising(ending)
	WriteChange = contract.Must[*changev1.WriteChangeRequest, *changev1.Patch]("denden.change.v1.ChangeService.WriteChange").
			Promising(func(in *changev1.WriteChangeRequest, out *changev1.Patch) error {
			return answering(in.Request, out)
		})
	FixChange = contract.Must[*changev1.FixChangeRequest, *changev1.Patch]("denden.change.v1.ChangeService.FixChange").
			Promising(func(in *changev1.FixChangeRequest, out *changev1.Patch) error {
			return answering(in.Patch.GetRequest(), out)
		})
	NextStep = contract.Must[*changev1.NextStepRequest, *changev1.Developed]("denden.change.v1.ChangeService.NextStep").
			Promising(func(in *changev1.NextStepRequest, out *changev1.Developed) error {
			return ending(in.Develop, out)
		})

	publishChange = contract.Must[*changev1.PublishChangeRequest, *changev1.Head]("denden.change.v1.ChangeService.PublishChange")
	checkChange   = contract.Must[*changev1.CheckChangeRequest, *changev1.Checked]("denden.change.v1.ChangeService.CheckChange")
	openChange    = contract.Must[*changev1.OpenChangeRequest, *changev1.PullRequest]("denden.change.v1.ChangeService.OpenChange")
)

// answering checks that a patch is for the request that was made, so that a
// writer cannot widen what it may change, and names only files that it may.
func answering(request *changev1.ChangeRequest, patch *changev1.Patch) error {
	switch {
	case !proto.Equal(request, patch.Request):
		return errors.New("the patch is for another request")
	case len(patch.Diff) == 0:
		return errors.New("the patch changes nothing")
	case !utf8.ValidString(patch.Diff):
		return errors.New("the patch is not text in UTF-8")
	case len(patch.Diff) > maxDiff:
		return fmt.Errorf("the patch takes more than %d bytes", maxDiff)
	case patch.Title == "" || patch.Explanation == "":
		return errors.New("the patch needs a title and an explanation")
	case strings.ContainsAny(patch.Title, "\r\n"):
		return errors.New("the title of the patch is longer than a line")
	}
	return workspace.CheckPatch([]byte(patch.Diff), request.GetMayChange())
}

// ending checks that the end is about the request, and that only a head that
// passed has a pull request.
func ending(in *changev1.DevelopChangeRequest, out *changev1.Developed) error {
	head, base := out.Checked.GetHead(), in.GetRequest().GetRepository()
	passed := out.Checked.GetResult() == changev1.Checked_RESULT_PASSED
	switch {
	case head.GetRepository().GetName() != base.GetName() || head.GetBase() != base.GetCommit():
		return errors.New("the head is not for this repository and base")
	case out.Rounds <= in.GetFinishedRounds() || out.Rounds > rounds(in):
		return fmt.Errorf("it cannot have taken %d rounds", out.Rounds)
	case passed != (out.GetPullRequest() != nil):
		return errors.New("a head has a pull request if, and only if, it passed the check")
	case passed && !proto.Equal(out.GetPullRequest().Head, head):
		return errors.New("the pull request is for another head")
	case !passed && out.GetStopped() == changev1.Developed_STOPPED_UNSPECIFIED:
		return errors.New("it must say why it stopped")
	}
	return nil
}

func rounds(in *changev1.DevelopChangeRequest) int32 {
	if in.GetMaxRounds() == 0 {
		return defaultRounds
	}
	return in.GetMaxRounds()
}

// Implementations returns the programs that drive the rounds. They cost nothing
// and touch nothing outside Denden.
func Implementations() []work.Implementation {
	return []work.Implementation{
		work.Implement(DevelopChange, "plan", version, developChange),
		work.Implement(NextStep, "plan", version, nextStep),
	}
}

// developChange plans one round and hands off to its last step.
func developChange(ctx context.Context, t *work.Task, in *changev1.DevelopChangeRequest) (work.Result[*changev1.Developed], error) {
	p := work.NewPlan(ctx, t)
	if err := valid(in); err != nil {
		p.Err = &work.Failure{Reason: taskv1.Reason_REASON_INVALID_INPUT, Explanation: err.Error()}
	}
	var patch work.Handle[*changev1.Patch]
	if in.FinishedRounds == 0 {
		patch = work.Step(p, "write", WriteChange, &changev1.WriteChangeRequest{Request: in.Request})
	} else {
		patch = work.Step(p, "fix", FixChange, &changev1.FixChangeRequest{Patch: in.LastPatch, Checked: in.LastChecked})
	}
	head := work.Step(p, "publish", publishChange, &changev1.PublishChangeRequest{}, work.Bind("patch", patch))
	checked := work.Step(p, "check", checkChange, &changev1.CheckChangeRequest{}, work.Bind("head", head))
	next := work.Step(p, "next", NextStep, &changev1.NextStepRequest{Develop: in},
		work.Bind("patch", patch), work.Bind("checked", checked))
	return work.HandOff(next, p.Err)
}

func valid(in *changev1.DevelopChangeRequest) error {
	switch {
	case in.Request.GetRepository().GetName() == "" || in.Request.GetRepository().GetCommit() == "" || in.Request.GetText() == "":
		return errors.New("a request needs a repository, a commit, and a text")
	case in.MaxRounds < 0 || in.MaxRounds > maxRounds:
		return fmt.Errorf("a change can have at most %d rounds", maxRounds)
	case in.FinishedRounds < 0 || in.FinishedRounds >= rounds(in):
		return errors.New("no round is left")
	case (in.FinishedRounds > 0) != (in.LastPatch != nil && in.LastChecked != nil):
		return errors.New("only a finished round has a patch and a verdict")
	}
	return nil
}

// nextStep decides from recorded facts only, so an attempt that starts over
// decides the same.
func nextStep(ctx context.Context, t *work.Task, in *changev1.NextStepRequest) (work.Result[*changev1.Developed], error) {
	finished := in.Develop.GetFinishedRounds() + 1
	end := &changev1.Developed{Checked: in.Checked, Rounds: finished}
	switch {
	case in.Checked.GetResult() == changev1.Checked_RESULT_PASSED:
		p := work.NewPlan(ctx, t)
		opened := work.Step(p, "open", openChange, &changev1.OpenChangeRequest{Patch: in.Patch, Checked: in.Checked})
		pull, err := work.Outcome(p, opened)
		if err != nil {
			return work.Result[*changev1.Developed]{}, err
		}
		end.End = &changev1.Developed_PullRequest{PullRequest: pull}
	case in.Develop.GetLastPatch() != nil && in.Develop.LastPatch.Diff == in.Patch.GetDiff():
		end.End = &changev1.Developed_Stopped_{Stopped: changev1.Developed_STOPPED_NOTHING_CHANGED}
	case finished >= rounds(in.Develop):
		end.End = &changev1.Developed_Stopped_{Stopped: changev1.Developed_STOPPED_ROUND_LIMIT}
	default:
		return work.HandOff(work.Submit(ctx, t, "round", DevelopChange, &changev1.DevelopChangeRequest{
			Request: in.Develop.GetRequest(), MaxRounds: in.Develop.GetMaxRounds(),
			FinishedRounds: finished, LastPatch: in.Patch, LastChecked: in.Checked,
		}))
	}
	return work.Return(end)
}
