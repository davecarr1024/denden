package cli_test

import (
	"bytes"
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/cli"
)

// recorded is a server that has these tasks and this history.
type recorded struct {
	taskv1connect.TaskServiceClient
	tasks   []*taskv1.Task
	history []*taskv1.Transition
}

func (r recorded) List(context.Context, *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	return connect.NewResponse(&taskv1.ListResponse{Tasks: r.tasks}), nil
}

func (r recorded) History(context.Context, *connect.Request[taskv1.HistoryRequest]) (*connect.Response[taskv1.HistoryResponse], error) {
	return connect.NewResponse(&taskv1.HistoryResponse{Transitions: r.history}), nil
}

func TestRepeatedPostponementsAreShownTogether(t *testing.T) {
	t.Parallel()
	const (
		ready   = taskv1.State_STATE_READY
		running = taskv1.State_STATE_RUNNING
		done    = taskv1.State_STATE_SUCCEEDED

		postponed = taskv1.AttemptState_ATTEMPT_STATE_POSTPONED
		failed    = taskv1.AttemptState_ATTEMPT_STATE_FAILED
		succeeded = taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED
	)
	attempt := func(number int32, state taskv1.AttemptState, version, build string) *taskv1.Attempt {
		return &taskv1.Attempt{Number: number, State: state, Implementation: "checker", ImplementationVersion: version, Build: build}
	}
	at := func(second int) *timestamppb.Timestamp {
		return timestamppb.New(time.Date(2026, 12, 27, 12, 0, second, 0, time.UTC))
	}
	var history []*taskv1.Transition
	add := func(task string, from, to taskv1.State, why string) {
		history = append(history, &taskv1.Transition{Task: task, From: from, To: to, At: at(len(history)), Why: why})
	}
	start := func(task, why string) { add(task, ready, running, why) }
	postpone := func(task, why string) { add(task, running, ready, "postponed: "+why) }

	start("c/check", "start 1")            // 0
	postpone("c/check", "a limit")         // 1
	start("c/wait", "start 1")             // 2
	start("c/check", "start 2")            // 3
	postpone("c/wait", "quota")            // 4
	postpone("c/check", "a limit")         // 5
	start("c/check", "start 3")            // 6
	postpone("c/check", "a limit")         // 7
	start("c/wait", "start 2")             // 8
	start("c/check", "start 4")            // 9
	postpone("c/check", "GitHub's check")  // 10
	start("c/once", "start 1")             // 11
	add("c/once", running, ready, "broke") // 12
	start("c/once", "start 2")             // 13
	postpone("c/once", "a limit")          // 14
	start("c/once", "start 3")             // 15
	add("c/once", running, done, "done")   // 16
	postpone("c/wait", "quota")            // 17
	start("c/check", "start 5")            // 18
	add("c/check", running, done, "done")  // 19
	start("c/wait", "start 3")             // 20
	postpone("c/wait", "quota")            // 21

	out := &bytes.Buffer{}
	person := cli.CLI{Out: out, Tasks: recorded{history: history, tasks: []*taskv1.Task{
		{Id: "c"},
		{Id: "c/check", Attempts: []*taskv1.Attempt{
			attempt(1, postponed, "v1", ""), attempt(2, postponed, "v1", ""),
			attempt(3, postponed, "v2", ""), attempt(4, postponed, "v2", ""), attempt(5, succeeded, "v2", ""),
		}},
		{Id: "c/once", Attempts: []*taskv1.Attempt{
			attempt(1, failed, "v1", ""), attempt(2, postponed, "v1", ""), attempt(3, succeeded, "v1", ""),
		}},
		{Id: "c/wait", Attempts: []*taskv1.Attempt{
			attempt(1, postponed, "v1", ""), attempt(2, postponed, "v1", ""), attempt(3, postponed, "v1", "abc"),
		}},
	}}}
	if err := person.Run(t.Context(), "task", []string{"c"}); err != nil {
		t.Fatal(err)
	}

	want := `TASK ATTEMPT IMPLEMENTATION COMMIT MODELS TOKENS
c/check 1-2 checker v1 - - -
c/check 3-5 checker v2 - - -
c/once 1 checker v1 - - -
c/once 2-3 checker v1 - - -
c/wait 1-2 checker v1 - - -
c/wait 3 checker v1 abc - -

History:
`
	line := func(second int, rest string) {
		want += " " + at(second).AsTime().Local().Format("2006-01-02 15:04:05") + " " + rest + "\n"
	}
	line(0, "c/check running start 1")
	line(2, "c/wait running start 1")
	line(10, "c/check ready postponed 4 times: GitHub's check")
	line(11, "c/once running start 1")
	line(12, "c/once ready broke")
	line(13, "c/once running start 2")
	line(14, "c/once ready postponed: a limit")
	line(15, "c/once running start 3")
	line(16, "c/once succeeded done")
	line(18, "c/check running start 5")
	line(19, "c/check succeeded done")
	line(21, "c/wait ready postponed 3 times: quota")

	_, got, _ := strings.Cut(out.String(), "\nAttempts:\n")
	if got = regexp.MustCompile(` +`).ReplaceAllString(got, " "); got != want {
		t.Errorf("task said\n%s\nwant\n%s", got, want)
	}
}
