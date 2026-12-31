package pages_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
)

// History gives a long scheduler no transitions. The page of changes reads them
// of every ended request.
func (long) History(context.Context, *connect.Request[taskv1.HistoryRequest]) (*connect.Response[taskv1.HistoryResponse], error) {
	return connect.NewResponse(&taskv1.HistoryResponse{}), nil
}

func TestTheChangesSayHowLongEndedOnesTookAndWhatTheyUsed(t *testing.T) {
	t.Parallel()
	succeeded, failed := taskv1.State_STATE_SUCCEEDED, taskv1.State_STATE_FAILED
	attempt := func(quota string, reserved, used int64) *taskv1.Attempt {
		a := &taskv1.Attempt{Quota: quota, ReservedMicrodollars: reserved, State: taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED}
		if used > 0 {
			a.Usage = &taskv1.Usage{Microdollars: used}
		}
		return a
	}
	ended := func(id string, state taskv1.State, attempts ...*taskv1.Attempt) *taskv1.Task {
		root := asking(t, id, id, state)
		root.SubmittedAt = timestamppb.New(noon.Add(-2 * time.Hour))
		root.Attempts = attempts
		return root
	}
	moved := func(id string, to taskv1.State, before time.Duration) *taskv1.Transition {
		return &taskv1.Transition{Task: id, To: to, At: timestamppb.New(noon.Add(-before))}
	}
	scheduler := underWay{
		tasks: []*taskv1.Task{
			ended("done", succeeded, attempt("claude-plan", 500000, 300000)),
			{Id: "done/write", State: succeeded, Attempts: []*taskv1.Attempt{
				attempt("claude-plan", 500000, 0), attempt("codex-plan", 200000, 0), attempt("", 400000, 100000),
			}},
			ended("free", failed, attempt("", 0, 0)),
			ended("untaken", taskv1.State_STATE_CANCELLED),
		},
		history: []*taskv1.Transition{
			moved("done", taskv1.State_STATE_HANDED_OFF, time.Hour),
			moved("done/write", succeeded, 45*time.Minute),
			moved("done", succeeded, 30*time.Minute),
			moved("free", failed, time.Hour),
			moved("untaken", taskv1.State_STATE_CANCELLED, 105*time.Minute),
		},
	}
	answer, _ := open(scheduler, "/changes")
	if answer.Code != http.StatusOK {
		t.Fatalf("status = %d:\n%s", answer.Code, answer.Body)
	}
	rows := map[string]string{}
	for _, row := range strings.Split(answer.Body.String(), `<tr data-task="`)[1:] {
		id, rest, _ := strings.Cut(row, `"`)
		rows[id], _, _ = strings.Cut(rest, "</tr>")
	}
	for id, want := range map[string]string{
		"done":    `<td data-label="Took">1h30m0s</td><td data-label="Cost">$0.1000; $0.8000 of the cap used on claude-plan; $0.2000 of the cap used on codex-plan</td>`,
		"free":    `<td data-label="Took">1h0m0s</td><td data-label="Cost">$0.0000</td>`,
		"untaken": `<td data-label="Took">15m0s</td><td data-label="Cost">$0.0000</td>`,
	} {
		if !strings.HasSuffix(rows[id], want) {
			t.Errorf("%s does not end with %s:\n%s", id, want, rows[id])
		}
	}

	for name, broken := range map[string]underWay{
		"tree":    {tasks: scheduler.tasks, failTree: true},
		"history": {tasks: scheduler.tasks, failsHistory: true},
	} {
		answer, _ := open(broken, "/changes")
		if answer.Code != http.StatusOK || !strings.Contains(answer.Body.String(), "Denden cannot read its details now.") {
			t.Errorf("without the %s, status = %d, want the page with the rows marked:\n%s", name, answer.Code, answer.Body)
		}
	}
}
