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
		answer, _ := open(recorded{clocked: world}, "/world")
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
	// The request handed its work to what waited, and so ended with it.
	root := done("job", 2*time.Hour)
	root.State, root.HandedOffTo = taskv1.State_STATE_FAILED, after.Id
	root.Attempts[0].State = taskv1.AttemptState_ATTEMPT_STATE_HANDED_OFF
	world := &clocked{}
	world.set(noon, root, capped, after)

	for name, test := range map[string]struct {
		ago   time.Duration
		shown []string
		ages  int
	}{
		"just now": {30 * time.Second, []string{"job", "job/after", "job/part"}, 4},
		"long ago": {time.Hour, nil, 0},
	} {
		answer, _ := open(recorded{clocked: world, history: []*taskv1.Transition{
			{Task: "job/part", To: taskv1.State_STATE_READY, At: ago(2 * time.Hour)},
			{Task: "job/part", To: taskv1.State_STATE_FAILED, At: ago(test.ago)},
		}}, "/world")
		body := answer.Body.String()
		if got := onMap(body); !slices.Equal(got, test.shown) {
			t.Errorf("%s: the map shows %q, want %q", name, got, test.shown)
		}
		if got := strings.Count(body, `data-age="30"`); got != test.ages {
			t.Errorf("%s: %d things are 30 seconds old:\n%s", name, got, body)
		}
	}

	answer, logs := open(recorded{clocked: world, fails: true}, "/world")
	body := answer.Body.String()
	if answer.Code != http.StatusOK || !strings.Contains(body, "a history could not be read") {
		t.Errorf("without the history the world gave %d:\n%s", answer.Code, body)
	}
	if got := onMap(body); len(got) != 0 {
		t.Errorf("without the history the map shows %q", got)
	}
	if !strings.Contains(logs.String(), "a history could not be read") {
		t.Errorf("the log says %q", logs.String())
	}
}

func TestTheWorldDatesAFullListThatWasAllCancelledWhileItWaited(t *testing.T) {
	t.Parallel()
	var tasks []*taskv1.Task
	for i := range 10 {
		tasks = append(tasks, &taskv1.Task{Id: fmt.Sprint("job-", i), State: taskv1.State_STATE_CANCELLED})
	}
	world := &clocked{}
	world.set(noon, tasks...)
	for name, test := range map[string]struct {
		ago   time.Duration
		fails bool
		want  string
	}{
		"the last long ago":          {ago: time.Hour},
		"the last within the minute": {ago: time.Second, want: "do not reach back"},
		"no history":                 {fails: true, want: "a history could not be read"},
	} {
		answer, _ := open(recorded{clocked: world, fails: test.fails, history: []*taskv1.Transition{
			{Task: "job-9", To: taskv1.State_STATE_CANCELLED, At: timestamppb.New(noon.Add(-test.ago))},
		}}, "/world")
		body := answer.Body.String()
		if test.want == "" && strings.Contains(body, "may be incomplete") || !strings.Contains(body, test.want) {
			t.Errorf("%s: want %q:\n%s", name, test.want, body)
		}
	}
}
