package pages

import (
	"context"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/judge"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/review"
	"github.com/davecarr1024/denden/internal/task"
)

// doingWords says what a change does while a task under a contract, or one below
// it, is at work.
var doingWords = map[string]string{
	develop.DevelopChange.Name:          "planning",
	develop.WriteChange.Name:            "writing",
	develop.FixChange.Name:              "fixing",
	develop.NextStep.Name:               "deciding what comes next",
	develop.Answered.Name:               "taking your answer",
	publish.PublishChange.Name:          "publishing",
	publish.CheckChange.Name:            "waiting for the check",
	publish.UpdateChange.Name:           "being brought up to main",
	publish.OpenChange.Name:             "opening the pull request",
	publish.LandChange.Name:             "landing",
	publish.AskOwner.Name:               "asking you",
	decision.Approve.Name:               "waiting for your answer",
	review.Prepare.Name:                 "being reviewed",
	review.ReviewChange.Name:            "being reviewed",
	review.SecondOpinion.Name:           "being reviewed",
	review.AvailableOpinion.Name:        "being reviewed",
	review.AvailableProjectDefects.Name: "being reviewed",
	publish.AssessChange.Name:           "being reviewed",
	judge.JudgeChange.Name:              "being reviewed",
	judge.ExplainChange.Name:            "being explained for you",
}

// activity is what a request for a change is doing now.
type activity struct {
	Doing string
	Since *timestamppb.Timestamp
	// Held says why nobody works on it. It is nil while somebody does.
	Held *sign
}

// doing reads what an unfinished request for a change does now, from the tasks
// below it that wait for nothing else of the request. Until there is a task below
// it, that is the request itself.
func (p pages) doing(ctx context.Context, root string) ([]activity, error) {
	listed, err := p.list(ctx, &taskv1.ListRequest{Root: root})
	if err != nil {
		return nil, err
	}
	tree := task.NewTree(listed.Tasks...)
	busy := map[string]bool{} // Those with an unfinished child.
	for _, t := range listed.Tasks {
		if !task.Final(t.State) {
			busy[task.Owner(t.Id)] = true
		}
	}
	var now []activity
	// Tasks of one owner that do the same, such as two reviews, are one activity.
	same := func(t *taskv1.Task) string { return task.Owner(t.Id) + " " + doingWords[t.Contract] }
	found := map[string]int{}
	for _, t := range listed.Tasks {
		waits := t.State == taskv1.State_STATE_BLOCKED || t.State == taskv1.State_STATE_HANDED_OFF
		above := task.Owner(t.Id) == "" && len(listed.Tasks) > 1
		if above || task.Final(t.State) || busy[t.Id] || (waits && !t.Stalled) {
			continue
		}
		// A task without words, or with those of its owner, such as what
		// prepares the material of a review, is a part of its owner's step. A
		// next step that a next step asked for is not: it belongs to a later head.
		step := t
		for task.Owner(step.Id) != "" {
			owner := tree.Task(task.Owner(step.Id))
			words := doingWords[step.Contract]
			if words != "" && (words != doingWords[owner.Contract] || step.Contract == develop.NextStep.Name) {
				break
			}
			step = owner
		}
		s := signOf(tree, t, listed.ReadAt.AsTime())
		i, ok := found[same(step)]
		if !ok {
			i, found[same(step)] = len(now), len(now)
			now = append(now, activity{Doing: doingWords[step.Contract], Held: &s})
		}
		if s.Look == "lit" {
			now[i].Held = nil
		}
	}
	if len(now) == 0 {
		return nil, nil
	}
	history, err := p.Tasks.History(ctx, connect.NewRequest(&taskv1.HistoryRequest{Root: root}))
	if err != nil {
		return nil, err
	}
	// A step began when the first of its tasks no longer had to wait for another.
	// Retries and pauses do not start it again. A step with other words that began
	// under the same task does: what has the earlier words after it is a new step.
	// One that failed or was cancelled while it still waited never began.
	begun := map[string]bool{}    // Tasks.
	latest := map[string]string{} // The words of the step that began last, by owner.
	for _, change := range history.Msg.Transitions {
		t := tree.Task(change.Task)
		never := change.To == taskv1.State_STATE_BLOCKED ||
			change.To == taskv1.State_STATE_FAILED || change.To == taskv1.State_STATE_CANCELLED
		if t == nil || begun[t.Id] || never || doingWords[t.Contract] == "" {
			continue
		}
		begun[t.Id] = true
		if owner := task.Owner(t.Id); latest[owner] != doingWords[t.Contract] {
			latest[owner] = doingWords[t.Contract]
			if i, ok := found[same(t)]; ok {
				now[i].Since = change.At
			}
		}
	}
	return now, nil
}
