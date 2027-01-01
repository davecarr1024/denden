package publish

import (
	"context"
	"errors"

	"google.golang.org/protobuf/proto"

	"github.com/davecarr1024/denden/internal/github"
	"github.com/davecarr1024/denden/internal/work"
)

// outlasting says of an error whether GitHub is away, so that the task waits. Errors of
// GitHub's API say so themselves, but not every failure of git is known by its words. So
// after any other error GitHub is asked whether it answers.
func outlasting[In, Out proto.Message](p Publisher, run func(context.Context, *work.Task, In) (work.Result[Out], error),
) func(context.Context, *work.Task, In) (work.Result[Out], error) {
	return func(ctx context.Context, t *work.Task, in In) (work.Result[Out], error) {
		result, err := run(ctx, t, in)
		var failed *work.Failure
		var postponed *work.Postponement
		if err == nil || errors.As(err, &failed) || errors.As(err, &postponed) {
			return result, err
		}
		if github.Away(err) {
			return result, err
		}
		if _, _, look := p.Hub.Branch(ctx, mainBranch); github.Away(look) {
			err = &work.Outage{Of: github.Name, Err: err}
		}
		return result, err
	}
}
