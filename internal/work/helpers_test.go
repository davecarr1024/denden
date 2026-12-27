package work_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	testingv1 "github.com/davecarr1024/denden/gen/denden/testing/v1"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

const (
	running   = taskv1.AttemptState_ATTEMPT_STATE_ACTIVE
	succeeded = taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED
	handedOff = taskv1.AttemptState_ATTEMPT_STATE_HANDED_OFF
	failed    = taskv1.AttemptState_ATTEMPT_STATE_FAILED
	expired   = taskv1.AttemptState_ATTEMPT_STATE_EXPIRED
	postponed = taskv1.AttemptState_ATTEMPT_STATE_POSTPONED
	cancelled = taskv1.AttemptState_ATTEMPT_STATE_CANCELLED
)

type (
	note       = *testingv1.Note
	noteResult = work.Result[note]
	noteHandle = work.Handle[note]
	studyFunc  = func(context.Context, *work.Task, *testingv1.StudyRequest) (noteResult, error)
	lookFunc   = func(context.Context, *work.Task, *testingv1.LookRequest) (noteResult, error)
)

const lease = 3 * time.Second

// simulate runs a test with a scheduler in memory and a clock that jumps ahead
// whenever everything is waiting. The test fails if a goroutine is left behind.
func simulate(t *testing.T, test func(*testing.T, *worktest.Office)) {
	t.Helper()
	t.Parallel()
	synctest.Test(t, func(t *testing.T) { test(t, worktest.Simulated(t, lease)) })
}

func study(run studyFunc) work.Implementation {
	return work.Implement(worktest.Study, "study", "1", run)
}

func look(run lookFunc) work.Implementation { return work.Implement(worktest.Look, "look", "1", run) }

// echo fulfils Look by returning its topic.
func echo() work.Implementation {
	return look(func(_ context.Context, _ *work.Task, in *testingv1.LookRequest) (noteResult, error) {
		return work.Return(worktest.Note(in.Topic))
	})
}

func askStudy(o *worktest.Office, key string) noteHandle {
	return worktest.Ask(o, key, worktest.Study, &testingv1.StudyRequest{Topic: key})
}

func askLook(o *worktest.Office, key string) noteHandle {
	return worktest.Ask(o, key, worktest.Look, &testingv1.LookRequest{Topic: key})
}

func submitLook(ctx context.Context, by work.Submitter, key string) (noteHandle, error) {
	return work.Submit(ctx, by, key, worktest.Look, &testingv1.LookRequest{Topic: key})
}

// lookAndAwait submits a child and waits for its value.
func lookAndAwait(ctx context.Context, by work.Submitter, key string) (note, error) {
	child, err := submitLook(ctx, by, key)
	if err != nil {
		return nil, err
	}
	return work.Await(ctx, by, child)
}

func receive[V any](t *testing.T, what string, from <-chan V) V {
	t.Helper()
	return eventually.Receive(t, worktest.Limit, what, from)
}

// expectFailure checks what the caller of a task learns about its failure.
func expectFailure(t *testing.T, err error, want work.Failure) {
	t.Helper()
	var got *work.Failure
	if !errors.As(err, &got) || *got != want {
		t.Errorf("error is %#v, want %#v", err, want)
	}
}

func pack(t *testing.T, message proto.Message) *anypb.Any {
	t.Helper()
	packed, err := anypb.New(message)
	if err != nil {
		t.Fatal(err)
	}
	return packed
}
