package ask

import (
	"context"
	"slices"
	"time"

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	upkeepv1 "github.com/davecarr1024/denden/gen/denden/upkeep/v1"
	"github.com/davecarr1024/denden/internal/upkeep"
	"github.com/davecarr1024/denden/internal/work"
)

const (
	// reviewStart is what the names of the reviews of what landed begin with.
	reviewStart = "upkeep-"
	// reviewCap is what one may count, in dollars.
	reviewCap = 3
	// reviewLeast is how many commits must have landed since the last one.
	reviewLeast = 20
	// reviewMost is the most commits since the last one that the next is about. The task
	// refuses more than 200.
	reviewMost = 100
	// reviewBack is how many first parents from main the first one begins.
	reviewBack = 40
)

// reviewAlignment has what landed judged by the questions of alignment, if the project
// lets Denden start work of its own accord, the last review is a day old, and enough has
// landed since its head. It waits for no other work. What the answer says breaks the idea
// is a finding for the choice of the next work.
//
// A review is named after its hour, so of two desks only one starts it.
func (d Desk) reviewAlignment(ctx context.Context) error {
	if d.Daily == 0 || !commit.MatchString(d.Commit) {
		return nil
	}
	last, now, err := d.lastReview(ctx)
	if err != nil || last != nil && now.Sub(last.SubmittedAt.AsTime()) < 24*time.Hour {
		return err
	}
	head, _, err := d.Hub.Branch(ctx, mainBranch)
	if err != nil {
		return err
	}
	// The next one begins where the last ended, also if it failed, so that a range that
	// cannot be judged is not tried for ever.
	asked := &upkeepv1.ReviewAlignmentRequest{}
	var base string
	if last != nil && last.Input.UnmarshalTo(asked) == nil {
		base = asked.Head
	} else if base, err = d.firstParent(ctx, head, reviewBack); err != nil {
		return err
	}
	commits, err := d.Hub.Range(ctx, base, head)
	if err != nil || len(commits) < reviewLeast {
		return err
	}
	// The first one is as long as its way back makes it.
	if left := len(commits) - reviewMost; last != nil && left > 0 {
		base = commits[left-1].SHA
		d.Log.InfoContext(ctx, "reviews only the latest commits that landed", "left_out", left)
	}
	_, err = work.Submit(ctx, work.Client{Tasks: d.Tasks, CapMicrodollars: reviewCap * 1e6, Origin: byDenden},
		reviewStart+now.UTC().Format("2006010215"), upkeep.ReviewAlignment,
		&upkeepv1.ReviewAlignmentRequest{Repository: d.Hub.Repository, Base: base, Head: head})
	return err
}

// lastReview returns the latest review of this repository, or nil if there was none, and
// the time by the clock that says when it was asked for.
func (d Desk) lastReview(ctx context.Context) (last *taskv1.Task, now time.Time, err error) {
	found, now, err := d.reviews(ctx)
	for _, t := range found {
		// The names are in the order of their hours.
		if t.Id > last.GetId() {
			last = t
		}
	}
	return last, now, err
}

// reviews lists the latest reviews of what landed in this repository, and the time by the
// clock that says when each was asked for.
func (d Desk) reviews(ctx context.Context) ([]*taskv1.Task, time.Time, error) {
	listed, err := d.Tasks.List(ctx, connect.NewRequest(&taskv1.ListRequest{Roots: true, LastChangedFirst: true, Limit: recent, IdPrefix: reviewStart}))
	if err != nil {
		return nil, time.Time{}, err
	}
	found := slices.DeleteFunc(listed.Msg.Tasks, func(t *taskv1.Task) bool {
		asked := &upkeepv1.ReviewAlignmentRequest{}
		return t.Contract != upkeep.ReviewAlignment.Name || t.Input.UnmarshalTo(asked) != nil || asked.Repository != d.Hub.Repository
	})
	return found, listed.Msg.ReadAt.AsTime(), nil
}

// firstParent returns the commit that is so many first parents before this one, or the
// first commit of all if there are fewer.
func (d Desk) firstParent(ctx context.Context, of string, back int) (string, error) {
	for range back {
		found, err := d.Hub.GetCommit(ctx, of)
		if err != nil {
			return "", err
		}
		if len(found.Parents) == 0 {
			break
		}
		of = found.Parents[0].SHA
	}
	return of, nil
}
