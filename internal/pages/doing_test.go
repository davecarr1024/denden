package pages_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/publish"
	reviewing "github.com/davecarr1024/denden/internal/review"
)

// underWay is a scheduler with requests and their history. It may fail to read
// one request, or its history.
type underWay struct {
	taskv1connect.TaskServiceClient
	tasks                  []*taskv1.Task
	history                []*taskv1.Transition
	failTree, failsHistory bool
}

func (u underWay) List(_ context.Context, r *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	if r.Msg.Root != "" && u.failTree {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("no tree"))
	}
	response := &taskv1.ListResponse{ReadAt: timestamppb.New(noon)}
	for _, t := range u.tasks {
		root, _, below := strings.Cut(t.Id, "/")
		if root == r.Msg.Root || (r.Msg.Root == "" && !below) {
			response.Tasks = append(response.Tasks, t)
		}
	}
	return connect.NewResponse(response), nil
}

func (u underWay) History(context.Context, *connect.Request[taskv1.HistoryRequest]) (*connect.Response[taskv1.HistoryResponse], error) {
	if u.failsHistory {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("no history"))
	}
	return connect.NewResponse(&taskv1.HistoryResponse{Transitions: u.history}), nil
}

func TestTheChangesSayWhatRunningOnesDo(t *testing.T) {
	t.Parallel()
	ready, running := taskv1.State_STATE_READY, taskv1.State_STATE_RUNNING
	blocked, handed := taskv1.State_STATE_BLOCKED, taskv1.State_STATE_HANDED_OFF
	step := func(id, contract string, state taskv1.State) *taskv1.Task {
		s := &taskv1.Task{Id: id, Contract: contract, State: state}
		if state == running {
			s.Attempts = []*taskv1.Attempt{{Worker: "ann", Deadline: timestamppb.New(noon.Add(time.Minute))}}
		}
		return s
	}
	moved := func(id string, to taskv1.State, minutes time.Duration) *taskv1.Transition {
		return &taskv1.Transition{Task: id, To: to, At: timestamppb.New(noon.Add(minutes * time.Minute))}
	}
	postponed := step("checks/check", publish.CheckChange.Name, ready)
	postponed.NotBefore, postponed.WaitingFor = timestamppb.New(noon.Add(time.Minute)), "GitHub"

	scheduler := underWay{
		tasks: []*taskv1.Task{
			asking(t, "writes", "Write", handed),
			step("writes/write", develop.WriteChange.Name, running),
			step("writes/publish", publish.PublishChange.Name, blocked),
			asking(t, "checks", "Check", handed),
			postponed,
			asking(t, "reviews", "Review", handed),
			step("reviews/next", develop.NextStep.Name, running),
			step("reviews/next/prepare", reviewing.Prepare.Name, taskv1.State_STATE_SUCCEEDED),
			step("reviews/next/review", reviewing.ReviewChange.Name, handed),
			step("reviews/next/second-opinion", reviewing.SecondOpinion.Name, ready),
			step("reviews/next/review/defects", reviewing.FindDefects.Name, running),
			step("reviews/next/open", publish.OpenChange.Name, taskv1.State_STATE_CANCELLED),
			asking(t, "rounds", "Rounds", handed),
			step("rounds/next", develop.NextStep.Name, handed),
			step("rounds/next/check", publish.CheckChange.Name, taskv1.State_STATE_SUCCEEDED),
			step("rounds/next/next", develop.NextStep.Name, running),
			asking(t, "new", "New", ready),
			asking(t, "prepares", "Prepare", handed),
			step("prepares/next", develop.NextStep.Name, running),
			step("prepares/next/prepare", reviewing.Prepare.Name, running),
			step("prepares/next/review", reviewing.ReviewChange.Name, handed),
			step("prepares/next/second-opinion", reviewing.SecondOpinion.Name, blocked),
			step("prepares/next/review/prepare", reviewing.Prepare.Name, running),
			step("prepares/next/review/defects", reviewing.FindDefects.Name, blocked),
			asking(t, "again", "Again", handed),
			step("again/next", develop.NextStep.Name, running),
			step("again/next/update", publish.UpdateChange.Name, taskv1.State_STATE_SUCCEEDED),
			step("again/next/prepare", reviewing.Prepare.Name, taskv1.State_STATE_SUCCEEDED),
			step("again/next/update-reviewed", publish.UpdateChange.Name, running),
		},
		history: []*taskv1.Transition{
			moved("writes/publish", blocked, -30),
			moved("writes/write", ready, -20),
			moved("writes/write", running, -19),
			moved("checks/check", ready, -15),
			moved("reviews/next/prepare", ready, -10),
			moved("reviews/next/open", blocked, -10),
			moved("reviews/next/open", taskv1.State_STATE_CANCELLED, -7), // It never began.
			moved("rounds/next", ready, -40),
			moved("rounds/next/next", blocked, -21),
			moved("rounds/next/check", ready, -20),
			moved("rounds/next/next", ready, -6),
			moved("reviews/next/second-opinion", ready, -5),
			moved("new", ready, -2),
			moved("prepares/next/prepare", ready, -8),
			moved("prepares/next/review", ready, -8),
			moved("prepares/next/second-opinion", blocked, -8),
			moved("prepares/next/review/prepare", ready, -7),
			moved("again/next/update", ready, -30),
			moved("again/next/prepare", ready, -25),
			moved("again/next/update-reviewed", ready, -4),
			moved("again/next/update-reviewed", running, -3),
			moved("again/next/update-reviewed", ready, -1),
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
	since := func(clock string) string { return ` since <time datetime="2026-12-27T` + clock + `Z">` }
	for id, wants := range map[string][]string{
		"writes":   {"now writing" + since("11:40:00")},
		"checks":   {"now waiting for the check" + since("11:45:00"), `<span class="sign dim">postponed</span>`, "because of GitHub"},
		"reviews":  {"now being reviewed" + since("11:50:00")},
		"new":      {"now planning" + since("11:58:00")},
		"prepares": {"now being reviewed" + since("11:52:00")},
		"again":    {"now being brought up to main" + since("11:56:00")},
		"rounds":   {"now deciding what comes next" + since("11:54:00")},
	} {
		for _, want := range wants {
			if !strings.Contains(rows[id], want) {
				t.Errorf("%s does not show %s:\n%s", id, want, rows[id])
			}
		}
		if n := strings.Count(rows[id], "<br>now "); n != 1 {
			t.Errorf("%s does %d things, want 1:\n%s", id, n, rows[id])
		}
	}
	for _, id := range []string{"writes", "reviews"} { // Somebody is at work.
		if strings.Contains(rows[id], "no worker has taken it") {
			t.Errorf("%s is shown as held up:\n%s", id, rows[id])
		}
	}

	// Only what could not be read is left out.
	for name, test := range map[string]struct {
		broken underWay
		doing  bool
	}{
		"tree":    {underWay{tasks: scheduler.tasks, failTree: true}, false},
		"history": {underWay{tasks: scheduler.tasks, failsHistory: true}, true},
	} {
		answer, _ := open(test.broken, "/changes")
		body := answer.Body.String()
		if answer.Code != http.StatusOK || !strings.Contains(body, `data-task="writes"`) {
			t.Errorf("without the %s, status = %d, want the table:\n%s", name, answer.Code, body)
		}
		if strings.Contains(body, "<br>now writing") != test.doing || strings.Contains(body, " since <time") {
			t.Errorf("without the %s, want what is done shown: %t, and not since when:\n%s", name, test.doing, body)
		}
	}
}
