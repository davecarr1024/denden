package pages_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
)

func TestTheWorldLooksPastARequestThatNeverGetsAFinish(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		others time.Duration
		want   bool
	}{
		"the one before it reaches back":       {time.Hour, false},
		"the one before it is within a minute": {time.Second, true},
	} {
		var tasks []*taskv1.Task
		for i := range 9 {
			tasks = append(tasks, done(fmt.Sprint("job-", i), test.others))
		}
		// It was cancelled while it waited.
		tasks = append(tasks, &taskv1.Task{Id: "job-9", State: taskv1.State_STATE_CANCELLED})
		world := &clocked{}
		world.set(noon, tasks...)
		answer, _ := open(world, "/world")
		if got := strings.Contains(answer.Body.String(), "may be incomplete"); got != test.want {
			t.Errorf("%s: says that it may be incomplete: %v, want %v", name, got, test.want)
		}
	}
}

// recorded is a scheduler that also has a history, or cannot read it.
type recorded struct {
	*clocked
	history []*taskv1.Transition
	fails   bool
}

func (r recorded) History(context.Context, *connect.Request[taskv1.HistoryRequest]) (*connect.Response[taskv1.HistoryResponse], error) {
	if r.fails {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("no history"))
	}
	return connect.NewResponse(&taskv1.HistoryResponse{Transitions: r.history}), nil
}

func TestTheWorldShowsATaskThatFailedForItsCap(t *testing.T) {
	t.Parallel()
	ago := func(d time.Duration) *timestamppb.Timestamp { return timestamppb.New(noon.Add(-d)) }
	failure := func(reason taskv1.Reason, cause string) *taskv1.Outcome {
		return &taskv1.Outcome{Kind: &taskv1.Outcome_Failure{Failure: &taskv1.Failure{Reason: reason, Cause: cause}}}
	}
	// It was last tried long before it was given up.
	capped := done("job/part", time.Hour)
	capped.State, capped.Attempts[0].State = taskv1.State_STATE_FAILED, taskv1.AttemptState_ATTEMPT_STATE_POSTPONED
	capped.Outcome = failure(taskv1.Reason_REASON_BUDGET_EXHAUSTED, "")
	// What waited for it failed with it.
	after := &taskv1.Task{
		Id: "job/after", State: taskv1.State_STATE_FAILED, SubmittedAt: ago(time.Hour),
		Outcome:  failure(taskv1.Reason_REASON_DEPENDENCY_FAILED, "job/part"),
		Bindings: []*taskv1.Binding{{Field: "sources", From: "part"}},
	}
	world := &clocked{}
	world.set(noon, running("job"), capped, after)

	for name, test := range map[string]struct {
		ago   time.Duration
		shown []string
	}{
		"just now": {30 * time.Second, []string{"job", "job/after", "job/part"}},
		"long ago": {time.Hour, []string{"job"}},
	} {
		answer, _ := open(recorded{clocked: world, history: []*taskv1.Transition{
			{Task: "job/part", To: taskv1.State_STATE_READY, At: ago(2 * time.Hour)},
			{Task: "job/part", To: taskv1.State_STATE_FAILED, At: ago(test.ago)},
		}}, "/world")
		body := answer.Body.String()
		if got := onMap(body); !slices.Equal(got, test.shown) {
			t.Errorf("%s: the map shows %q, want %q", name, got, test.shown)
		}
		if got := strings.Count(body, `data-age="30"`); got != len(test.shown)-1 {
			t.Errorf("%s: %d shapes are 30 seconds old:\n%s", name, got, body)
		}
	}

	answer, _ := open(recorded{clocked: world, fails: true}, "/world")
	if answer.Code != http.StatusServiceUnavailable {
		t.Errorf("without the history the world gave %d", answer.Code)
	}
}
