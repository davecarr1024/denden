package work_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	testingv1 "github.com/davecarr1024/denden/gen/denden/testing/v1"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

// startsOver submits a Look child and stops. Its next attempt asks for the child
// under the same key as one of the given contract, and hands off to it.
func startsOver(asks func(context.Context, *work.Task) (noteHandle, bool, error)) work.Implementation {
	return study(func(ctx context.Context, task *work.Task, _ *testingv1.StudyRequest) (noteResult, error) {
		child, found, err := asks(ctx, task)
		if err != nil {
			return noteResult{}, err
		}
		if found {
			return work.HandOff(child, nil)
		}
		_, err = submitLook(ctx, task, "child")
		return noteResult{}, errors.Join(errors.New("the worker stopped"), err)
	})
}

func TestAnEarlierChildOfTheSameContractIsTaken(t *testing.T) {
	simulate(t, func(_ *testing.T, o *worktest.Office) {
		o.Worker("worker", echo(), startsOver(func(ctx context.Context, task *work.Task) (noteHandle, bool, error) {
			return work.Submitted(ctx, task, "child", worktest.Look)
		})).Start()

		h := askStudy(o, "job")

		o.ExpectNote(h, "child")
		o.ExpectAttempts(h.ID, failed, handedOff)
	})
}

func TestAnEarlierChildOfAnotherContractEndsTheTask(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		if worktest.Draft.Version != worktest.Look.Version {
			t.Fatal("the two contracts must have the same version")
		}
		o.Worker("worker", echo(), startsOver(func(ctx context.Context, task *work.Task) (noteHandle, bool, error) {
			return work.Submitted(ctx, task, "child", worktest.Draft)
		})).Start()

		h := askStudy(o, "job")
		_, err := worktest.Await(o, h)

		var failure *work.Failure
		if !errors.As(err, &failure) || failure.Reason != taskv1.Reason_REASON_NOT_POSSIBLE {
			t.Fatalf("error is %#v", err)
		}
		for _, part := range []string{"under the key child", worktest.Look.Name, worktest.Draft.Name} {
			if !strings.Contains(failure.Explanation, part) {
				t.Errorf("it failed because %q, want %q in it", failure.Explanation, part)
			}
		}
		o.ExpectAttempts(h.ID, failed, failed)
	})
}
