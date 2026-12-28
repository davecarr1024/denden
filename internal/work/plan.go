package work

import (
	"context"

	"google.golang.org/protobuf/proto"

	"github.com/davecarr1024/denden/internal/contract"
)

// Plan submits the steps of a larger piece of work. After a step that could not
// be submitted, it submits nothing more and keeps the error.
type Plan struct {
	ctx  context.Context //nolint:containedctx // A plan lives only as long as the call that makes it.
	task *Task
	// Err says why a step could not be submitted. It may be set before the first
	// step, so that none is.
	Err error
}

// NewPlan returns a plan for the children of a running task.
func NewPlan(ctx context.Context, t *Task) *Plan { return &Plan{ctx: ctx, task: t} }

// Step submits the next step. Its handle can be bound to later ones, and handed
// off to together with Err.
func Step[In, Out proto.Message](p *Plan, key string, c contract.Contract[In, Out], input In, bindings ...Binding) Handle[Out] {
	var h Handle[Out]
	if p.Err == nil {
		h, p.Err = Submit(p.ctx, p.task, key, c, input, bindings...)
	}
	return h
}

// Outcome waits for a step to end and returns its value. The worker's slot is
// free meanwhile. Hand off instead if nothing is left to do with the value.
func Outcome[Out proto.Message](p *Plan, step Handle[Out]) (Out, error) {
	if p.Err != nil {
		var none Out
		return none, p.Err
	}
	return Await(p.ctx, p.task, step)
}
