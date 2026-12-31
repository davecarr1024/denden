package ask

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/task"
)

// recent is how many requests, those that changed last, may hold an approval that is
// still to be carried out.
const recent = 200

// landingWait is how long after a step ended without a pull request a person is waited
// for to land its last version, before it is said that the steps after it are not started.
const landingWait = 24 * time.Hour

// proposed reports whether a task is a request for a proposal for this repository that
// was decided on.
func (d Desk) proposed(t *taskv1.Task) bool {
	asked := &proposalv1.ProposeRequest{}
	return t.Contract == propose.Propose.Name && t.State == taskv1.State_STATE_SUCCEEDED &&
		t.Input.UnmarshalTo(asked) == nil && asked.Repository.GetName() == d.Hub.Repository
}

// goOn carries out what was approved, however long ago it was asked for, and wherever.
// Those in the comments that were just read are left out.
func (d Desk) goOn(ctx context.Context, seen []string) error {
	listed, err := d.Tasks.List(ctx, connect.NewRequest(&taskv1.ListRequest{Roots: true, LastChangedFirst: true, Limit: recent}))
	if err != nil {
		return err
	}
	var failed []error
	for _, t := range listed.Msg.Tasks {
		if d.proposed(t) && !slices.Contains(seen, t.Id) {
			_, err := d.carryOut(ctx, t)
			failed = append(failed, err)
		}
	}
	return errors.Join(failed...)
}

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
	// Again, because a worker says what was decided on, and nobody else has checked it.
	if wrong := fault(decided.Proposal); wrong != "" {
		return said + "\nNothing was started: " + wrong + "\n", nil
	}
	var before *taskv1.Task
	for i, step := range decided.Proposal.Steps {
		id := propose.StepKey(proposed.Id, i+1)
		said += fmt.Sprintf("\n%d. %s, %s: ", i+1, step.Title, id)
		found, how, onMain, err := d.step(ctx, id, before, step, decided)
		if err != nil || how == "" {
			return "", err
		}
		said += how + "\n"
		if !onMain {
			return said + "\nThe steps after it are not started.\n", nil
		}
		before = found
	}
	return said + "\nAll of it is on main.\n", nil
}

// step starts a step after the one before it, or looks how it is. It says nothing about
// one that goes on.
func (d Desk) step(ctx context.Context, id string, before *taskv1.Task, step *proposalv1.Step, decided *proposalv1.Decided) (found *taskv1.Task, how string, onMain bool, err error) {
	text := step.Title + "\n\n" + step.Text
	if decided.Note != "" {
		text += "\n\nThis was said on approving the whole feature, of which this is a part:\n" + decided.Note
	}
	wanted := &changev1.ChangeRequest{Text: text, MayChange: step.MayChange, Repository: &changev1.Repository{Name: d.Hub.Repository}}
	found, err = d.find(ctx, id)
	if err != nil {
		return nil, "", false, err
	}
	if found == nil {
		// By then somebody may have asked for it in another way.
		if before != nil && unopened(before) {
			if late, err := d.late(ctx, before); late || err != nil {
				return nil, "not started, because the step before it was not finished within a day", false, err
			}
		}
		base, _, err := d.Hub.Branch(ctx, mainBranch)
		if err == nil {
			if err = d.change(ctx, &taskv1.Origin{Kind: "proposal"}, id, base, int(decided.Proposal.StepCap), step, text); hopeless(err) {
				return nil, "could not be started: " + err.Error(), false, nil
			}
		}
		return nil, "", false, err
	}
	switch {
	case !asksFor(found, wanted):
		return found, "another request has this name", false, nil
	case !task.Final(found.State):
		return found, "", false, nil
	case unopened(found):
		how, onMain, err = d.withoutPull(ctx, found)
	default:
		how, onMain, err = d.became(ctx, found)
	}
	return found, how, onMain, err
}

// unopened reports whether a step has a checked version and ended without a pull request.
func unopened(ended *taskv1.Task) bool {
	end := &changev1.Developed{}
	return returned(ended, end) && end.GetPullRequest() == nil && lastHead(ended) != ""
}

// withoutPull says what came of a step that has a checked version and ended without a
// pull request. A person may still land that version, so it is waited for, and nothing is
// said meanwhile.
func (d Desk) withoutPull(ctx context.Context, ended *taskv1.Task) (how string, onMain bool, err error) {
	landed, err := d.landedLater(ctx, ended)
	if err != nil || landed {
		return "its last version is on main", landed, err
	}
	if late, err := d.late(ctx, ended); err != nil || !late {
		return "", false, err
	}
	return d.became(ctx, ended)
}

// late reports whether a step ended longer ago than a person is waited for.
func (d Desk) late(ctx context.Context, ended *taskv1.Task) (bool, error) {
	// A task does not say when it ended, but its history does. Both times are the database's.
	history, err := d.Tasks.History(ctx, connect.NewRequest(&taskv1.HistoryRequest{Root: ended.Id}))
	read, readErr := d.Tasks.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: ended.Id}))
	if err := errors.Join(err, readErr); err != nil {
		return false, err
	}
	var at time.Time
	for _, change := range history.Msg.Transitions {
		if change.Task == ended.Id && task.Final(change.To) {
			at = change.At.AsTime()
		}
	}
	return read.Msg.ReadAt.AsTime().Sub(at) >= landingWait, nil
}

// change asks for a change to the project at a commit, as a person would.
func (d Desk) change(ctx context.Context, origin *taskv1.Origin, id, base string, dollars int, step *proposalv1.Step, text string) error {
	args := []string{"change", "-key", id, "-cap", strconv.Itoa(dollars)}
	for _, path := range step.MayChange {
		args = append(args, "-may-change", path)
	}
	_, err := d.run(ctx, origin, append(args, d.Hub.Repository+"@"+base, text))
	return err
}

// became says what came of a request for a change that has ended, and nothing while its
// pull request waits for a person.
func (d Desk) became(ctx context.Context, ended *taskv1.Task) (how string, onMain bool, err error) {
	end := &changev1.Developed{}
	if !returned(ended, end) || end.GetPullRequest() == nil {
		return "did not end with a pull request", false, nil
	}
	pull := end.GetPullRequest()
	if end.Landing.GetCommit() != "" {
		return "on main with " + pull.Url, true, nil
	}
	// It was left to a person, who may land it at any time, also between these two looks.
	head := pull.Head.GetRepository().GetCommit()
	if d.landed[head] {
		return "on main with " + pull.Url, true, nil
	}
	now, nowErr := d.Hub.Pull(ctx, int(pull.Number))
	common, commonErr := d.Hub.MergeBase(ctx, mainBranch, head)
	switch err := errors.Join(commonErr, nowErr); {
	case err != nil:
		return "", false, err
	case common == head:
		d.landed[head] = true
		return "on main with " + pull.Url, true, nil
	case now.State == "open":
		return "", false, nil
	}
	return pull.Url + " was closed", false, nil
}

// fault says why the steps of a proposal cannot be carried out, or nothing.
func fault(p *proposalv1.Proposal) string {
	if err := propose.Complete(p); err != nil {
		return err.Error()
	}
	return ""
}

// asksFor reports whether a task is this request for a change, from whatever commit.
func asksFor(t *taskv1.Task, wanted *changev1.ChangeRequest) bool {
	asked := &changev1.DevelopChangeRequest{}
	if t.Contract != develop.DevelopChange.Name || t.Input.UnmarshalTo(asked) != nil {
		return false
	}
	if at := asked.Request.GetRepository(); at != nil {
		at.Commit = ""
	}
	return proto.Equal(asked.Request, wanted)
}

// returned reads what a task returned, if it did.
func returned(t *taskv1.Task, value proto.Message) bool {
	return t.State == taskv1.State_STATE_SUCCEEDED && t.Outcome.GetValue().UnmarshalTo(value) == nil
}
