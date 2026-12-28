package ask

import (
	"context"
	"errors"
	"fmt"

	"google.golang.org/protobuf/proto"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/task"
)

// carryOut starts the steps of an approved proposal, each once the last is on main,
// and says how that ended. It says nothing as long as it goes on.
//
// Each step is a request of its own, like any other for a change, so an approval
// opens nothing that landing a change would refuse. Its key follows from the
// proposal's, so a step is started once however often this is called.
func (d Desk) carryOut(ctx context.Context, proposed *taskv1.Task) (string, error) {
	decided := &proposalv1.Decided{}
	read := returned(proposed, decided)
	title := decided.Proposal.GetTitle()
	if !read || !decided.Approved {
		return "not approved: " + title + "\n", nil
	}
	said := "approved: " + title + "\n"
	for i, step := range decided.Proposal.GetSteps() {
		id := propose.StepKey(proposed.Id, i+1)
		said += fmt.Sprintf("\n%d. %s, %s: ", i+1, step.Title, id)
		how, onMain, err := d.step(ctx, id, step, decided)
		if err != nil || how == "" {
			return "", err
		}
		said += how + "\n"
		if !onMain {
			return said + "\nThe steps after it are not started.\n", nil
		}
	}
	return said + "\nAll of it is on main.\n", nil
}

// step starts a step, or looks how it is. It says nothing about one that goes on.
func (d Desk) step(ctx context.Context, id string, step *proposalv1.Step, decided *proposalv1.Decided) (how string, onMain bool, err error) {
	found, err := d.find(ctx, id)
	if err != nil || found != nil && !task.Final(found.State) {
		return "", false, err
	}
	if found == nil {
		base, _, err := d.Hub.Branch(ctx, mainBranch)
		args := []string{"change", "-key", id, "-cap", fmt.Sprint(decided.Proposal.StepCap)}
		for _, path := range step.MayChange {
			args = append(args, "-may-change", path)
		}
		text := step.Title + "\n\n" + step.Text
		if decided.Note != "" {
			text += "\n\nThe owner said this on approving the whole feature, of which this is a part:\n" + decided.Note
		}
		if err == nil {
			_, err = d.run(ctx, append(args, d.Hub.Repository+"@"+base, text))
		}
		if refused(err) {
			return "could not be started: " + err.Error(), false, nil
		}
		return "", false, err
	}
	end := &changev1.Developed{}
	if !returned(found, end) || end.GetPullRequest() == nil {
		return "did not end with a pull request", false, nil
	}
	pull := end.GetPullRequest()
	if end.Landing.GetCommit() != "" {
		return "on main with " + pull.Url, true, nil
	}
	// It was left to a person, who may land it at any time.
	head := pull.Head.GetRepository().GetCommit()
	common, commonErr := d.Hub.MergeBase(ctx, mainBranch, head)
	now, nowErr := d.Hub.Pull(ctx, int(pull.Number))
	switch err := errors.Join(commonErr, nowErr); {
	case err != nil:
		return "", false, err
	case common == head:
		return "on main with " + pull.Url, true, nil
	case now.State == "open":
		return "", false, nil
	}
	return pull.Url + " was closed", false, nil
}

// returned reads what a task returned, if it did.
func returned(t *taskv1.Task, value proto.Message) bool {
	return t.State == taskv1.State_STATE_SUCCEEDED && t.Outcome.GetValue().UnmarshalTo(value) == nil
}
