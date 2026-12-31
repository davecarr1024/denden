package publish

import (
	"context"
	"errors"
	"slices"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/github"
	"github.com/davecarr1024/denden/internal/work"
	"github.com/davecarr1024/denden/internal/workspace"
)

const (
	// answering is what a task waits for while GitHub is away. The record of its
	// attempts keeps it, so that how long that has lasted can be read there.
	answering = "GitHub to answer"
	// longestPause is the most that one such wait lasts.
	longestPause = 5 * time.Minute
	// longestOutage is how long a task waits before its errors count again.
	longestOutage = 24 * time.Hour
)

// outlasting has an implementation wait while GitHub cannot answer.
func outlasting[In, Out proto.Message](p Publisher, run func(context.Context, *work.Task, In) (work.Result[Out], error),
) func(context.Context, *work.Task, In) (work.Result[Out], error) {
	return func(ctx context.Context, t *work.Task, in In) (work.Result[Out], error) {
		result, err := run(ctx, t, in)
		if err != nil {
			err = p.outage(ctx, t, err)
		}
		return result, err
	}
}

// outage returns a postponement in the place of an error that an outage of GitHub
// explains, and any other error as it is. It decides only when to try again, and
// the next attempt looks at everything from the start.
func (p Publisher) outage(ctx context.Context, t *work.Task, err error) error {
	var failed *work.Failure
	var postponed *work.Postponement
	if errors.As(err, &failed) || errors.As(err, &postponed) {
		return err
	}
	if !github.Away(err) && !errors.Is(err, workspace.ErrUnreachable) {
		// Not every failure of git is known by its words, so GitHub is asked whether
		// it answers.
		if _, _, look := p.Hub.Branch(ctx, mainBranch); !github.Away(look) {
			return err
		}
	}
	// An attempt that is over says nothing about GitHub. Without the record of the
	// task, nothing would end the wait.
	if ctx.Err() != nil || p.Tasks == nil {
		return err
	}
	got, getErr := p.Tasks.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: t.ID}))
	if getErr != nil {
		return err
	}
	now := p.Now()
	since, pause := now, p.Wait
	for _, attempt := range slices.Backward(got.Msg.Task.GetAttempts()) {
		// This attempt is still active. A broken one does not start the time again:
		// once that is up, each further error breaks an attempt, until the task ends.
		if attempt.State == taskv1.AttemptState_ATTEMPT_STATE_ACTIVE || attempt.State == taskv1.AttemptState_ATTEMPT_STATE_FAILED {
			continue
		}
		if attempt.State != taskv1.AttemptState_ATTEMPT_STATE_POSTPONED || attempt.Explanation != answering {
			break
		}
		since, pause = attempt.EndedAt.AsTime(), min(2*pause, longestPause)
	}
	if now.Sub(since) >= longestOutage {
		return err
	}
	return &work.Postponement{Delay: min(pause, longestPause), WaitingFor: answering}
}
