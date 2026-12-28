package work_test

import (
	"context"
	"errors"
	"testing"

	testingv1 "github.com/davecarr1024/denden/gen/denden/testing/v1"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

func TestAPlanStopsAtItsFirstError(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		o.Worker("w", echo(), study(func(ctx context.Context, task *work.Task, _ *testingv1.StudyRequest) (noteResult, error) {
			p := work.NewPlan(ctx, task)
			first := work.Step(p, "first", worktest.Look, &testingv1.LookRequest{Topic: "first"})
			got, err := work.Outcome(p, first)
			if err != nil {
				return noteResult{}, err
			}

			broken := errors.New("broken")
			p.Err = broken
			second := work.Step(p, "second", worktest.Look, &testingv1.LookRequest{Topic: "second"})
			if _, err := work.Outcome(p, second); !errors.Is(err, broken) || second.ID != "" {
				t.Errorf("the second step is %q, and its outcome %v; want none, and the first error", second.ID, err)
			}
			return work.Return(got)
		})).Start()
		o.ExpectNote(askStudy(o, "s"), "first")
	})
}
