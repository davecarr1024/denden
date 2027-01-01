package ask

import (
	"context"
	"flag"
	"fmt"
	"io"
	"math"
	"slices"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/task"
	"github.com/davecarr1024/denden/internal/work"
)

const (
	// repairRounds is how many rounds a repair of an open pull request may take.
	repairRounds = 2
	// byOwner is the source of the finding that a comment asks to have repaired.
	byOwner = "the owner, in a comment"
	// stillGoing is why nothing else goes on from a pull request meanwhile.
	stillGoing = "a change of this pull request is still going on"
)

// repair starts a change that goes on from the one that opened the pull request of
// a comment, with what the comment says as a finding.
func (d Desk) repair(ctx context.Context, me string, r request) error {
	flags := flag.NewFlagSet("repair", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	dollars := flags.Float64("cap", 0, "")
	var refused string
	switch {
	case flags.Parse(r.words[1:]) != nil || flags.NArg() != 0:
		return d.say(ctx, me, outcome, r, usage)
	case !(*dollars >= 0 && *dollars <= maxCap):
		refused = fmt.Sprintf("the cap must be from 0 to %v dollars", maxCap)
	case *dollars == 0:
		refused = "writing costs money, so say with -cap how many dollars it may take"
	case r.text == "":
		refused = "say in the lines below the first what is wrong"
	}
	var next *changev1.DevelopChangeRequest
	if refused == "" {
		var err error
		if next, refused, err = d.repairOf(ctx, r); err != nil {
			return err
		}
	}
	if refused != "" {
		return d.say(ctx, me, outcome, r, refused+"\n")
	}
	client := work.Client{
		Tasks: d.Tasks, CapMicrodollars: int64(math.Round(*dollars * 1e6)),
		Origin: &taskv1.Origin{Kind: "github", Link: r.url},
	}
	started, err := work.Submit(ctx, client, r.key(), develop.DevelopChange, next)
	switch {
	case err != nil && !hopeless(err):
		return err // The next look finds the task, if it was started.
	case err != nil:
		return d.say(ctx, me, outcome, r, err.Error()+"\n")
	}
	return d.say(ctx, me, answer, r, "started "+started.ID+"\n")
}

// repairOf returns the request that repairs the pull request of a comment, or why
// there is none. It goes on from the newest finished change that ended with that
// pull request, as if a round of it had found what the comment says. That change
// says what may be changed and whether it is reviewed, and the comment does not.
func (d Desk) repairOf(ctx context.Context, r request) (next *changev1.DevelopChangeRequest, refused string, err error) {
	pull, err := d.Hub.Pull(ctx, r.pull)
	if err != nil {
		return nil, "", err
	}
	if pull.State != "open" {
		return nil, "the pull request is closed or merged", nil
	}
	listed, err := d.Tasks.List(ctx, connect.NewRequest(&taskv1.ListRequest{Roots: true}))
	if err != nil {
		return nil, "", err
	}
	tasks := listed.Msg.Tasks
	slices.SortStableFunc(tasks, func(a, b *taskv1.Task) int { return b.SubmittedAt.AsTime().Compare(a.SubmittedAt.AsTime()) })
	var from *taskv1.Task
	var opened *changev1.OpenChangeRequest
	var first *changev1.DevelopChangeRequest
	// All of them are looked at, because any that goes on stands in the way.
	for _, t := range tasks {
		asked, end := &changev1.DevelopChangeRequest{}, &changev1.Developed{}
		if t.Contract != develop.DevelopChange.Name || t.Input.UnmarshalTo(asked) != nil {
			continue
		}
		going := !task.Final(t.State)
		// A repair that has not opened anything yet says which head it started from.
		if going && asked.GetLastChecked().GetHead().GetRepository().GetCommit() == pull.Head.SHA {
			return nil, stillGoing, nil
		}
		if !going && (from != nil || !returned(t, end) || int(end.GetPullRequest().GetNumber()) != r.pull) {
			continue
		}
		var found *changev1.OpenChangeRequest
		found, err = d.openedBy(ctx, t.Id, r.pull)
		switch {
		case err != nil:
			return nil, "", err
		case found == nil:
		case going:
			return nil, stillGoing, nil
		default:
			from, opened, first = t, found, asked
		}
	}
	switch {
	case from == nil:
		return nil, "this pull request is not Denden's own, or the change that opened it was not found", nil
	case opened.GetChecked().GetHead().GetRepository().GetCommit() != pull.Head.SHA:
		return nil, "the head of the pull request is no longer the version that was opened", nil
	case !published(from):
		return nil, "the words of the change that opened it were private", nil
	}
	patch := proto.CloneOf(opened.Patch)
	// The text of the request is what the new pull request shows.
	patch.Request.Text += "\n\nThis goes on from " + pull.URL + ", to repair what was found in it after it was opened."
	return &changev1.DevelopChangeRequest{
		Request: patch.Request, WithoutReview: first.WithoutReview,
		// The opened version counts as the one round that has ended.
		MaxRounds: 1 + repairRounds, FinishedRounds: 1, LastPatch: patch, LastChecked: opened.Checked,
		LastReviewed: &changev1.Reviewed{Findings: []*reviewv1.Finding{{Rank: reviewv1.Rank_RANK_SHOULD_FIX, Problem: r.text, Source: byOwner}}},
	}, "", nil
}

// openedBy returns what a pull request of this repository was opened with in the
// work of a root task, or nil if that work did not open it.
func (d Desk) openedBy(ctx context.Context, root string, pull int) (*changev1.OpenChangeRequest, error) {
	listed, err := d.Tasks.List(ctx, connect.NewRequest(&taskv1.ListRequest{Root: root}))
	if err != nil {
		return nil, err
	}
	for _, one := range listed.Msg.Tasks {
		asked, made := &changev1.OpenChangeRequest{}, &changev1.PullRequest{}
		if one.Contract == publish.OpenChange.Name && returned(one, made) && int(made.Number) == pull &&
			made.GetHead().GetRepository().GetName() == d.Hub.Repository && one.CompleteInput.UnmarshalTo(asked) == nil {
			return asked, nil
		}
	}
	return nil, nil
}
