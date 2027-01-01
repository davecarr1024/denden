package ask

import (
	"context"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	upkeepv1 "github.com/davecarr1024/denden/gen/denden/upkeep/v1"
	"github.com/davecarr1024/denden/internal/task"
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
	// piecesStart is what the names of the checks of the pieces of the plan begin with.
	piecesStart = "pieces-"
	// piecesCap is what one may count, in dollars.
	piecesCap = 6
)

// reviewAlignment has what landed judged by the questions of alignment, if the project
// lets Denden start work of its own accord, the last review is a day old, and enough has
// landed since its head. It waits for no other work, and nothing does anything with the
// answer yet.
//
// A review is named after its hour, so of two desks only one starts it.
func (d Desk) reviewAlignment(ctx context.Context) error {
	if d.Daily == 0 || !commit.MatchString(d.Commit) {
		return nil
	}
	last, now, err := d.latest(ctx, reviewStart, upkeep.ReviewAlignment.Name, &upkeepv1.ReviewAlignmentRequest{})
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

// checkPieces has each piece of the plan judged from what shows it at main, if the project
// lets Denden start work of its own accord and the last check is a day old. One that
// succeeded or still goes on for the same main is not repeated. It waits for no other work,
// and nothing does anything with the answer yet.
//
// A check is named after its hour, so of two desks only one starts it.
func (d Desk) checkPieces(ctx context.Context) error {
	if d.Daily == 0 || !commit.MatchString(d.Commit) {
		return nil
	}
	asked := &upkeepv1.CheckPiecesRequest{}
	last, now, err := d.latest(ctx, piecesStart, upkeep.CheckPieces.Name, asked)
	if err != nil || last != nil && now.Sub(last.SubmittedAt.AsTime()) < 24*time.Hour {
		return err
	}
	head, _, err := d.Hub.Branch(ctx, mainBranch)
	if err != nil {
		return err
	}
	// One that waits, such as for a plan, would else gather copies of itself.
	answers := last != nil && (last.State == taskv1.State_STATE_SUCCEEDED || !task.Final(last.State))
	if answers && last.Input.UnmarshalTo(asked) == nil && asked.Commit == head {
		return nil
	}
	_, err = work.Submit(ctx, work.Client{Tasks: d.Tasks, CapMicrodollars: piecesCap * 1e6, Origin: byDenden},
		piecesStart+now.UTC().Format("2006010215"), upkeep.CheckPieces,
		&upkeepv1.CheckPiecesRequest{Repository: d.Hub.Repository, Commit: head})
	return err
}

// latest returns the latest task of this contract for this repository whose name begins so,
// or nil if there was none, and the time by the clock that says when it was asked for. Each
// input is read into asked.
func (d Desk) latest(ctx context.Context, start, contract string, asked interface {
	proto.Message
	GetRepository() string
}) (last *taskv1.Task, now time.Time, err error) {
	listed, err := d.Tasks.List(ctx, connect.NewRequest(&taskv1.ListRequest{Roots: true, LastChangedFirst: true, Limit: recent, IdPrefix: start}))
	if err != nil {
		return nil, time.Time{}, err
	}
	for _, t := range listed.Msg.Tasks {
		// The names are in the order of their hours. Somebody else can give a check any name,
		// so of the checks the one that was asked for last counts.
		newer := t.Id > last.GetId()
		if contract == upkeep.CheckPieces.Name {
			newer = t.SubmittedAt.AsTime().After(last.GetSubmittedAt().AsTime())
		}
		if newer && t.Contract == contract && t.Input.UnmarshalTo(asked) == nil && asked.GetRepository() == d.Hub.Repository {
			last = t
		}
	}
	return last, listed.Msg.ReadAt.AsTime(), nil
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
