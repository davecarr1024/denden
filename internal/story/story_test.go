package story_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/story"
	"github.com/davecarr1024/denden/internal/task"
)

const (
	blocked   = taskv1.State_STATE_BLOCKED
	ready     = taskv1.State_STATE_READY
	running   = taskv1.State_STATE_RUNNING
	handedOff = taskv1.State_STATE_HANDED_OFF
	succeeded = taskv1.State_STATE_SUCCEEDED
	failed    = taskv1.State_STATE_FAILED

	tryActive    = taskv1.AttemptState_ATTEMPT_STATE_ACTIVE
	trySucceeded = taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED
	tryHandedOff = taskv1.AttemptState_ATTEMPT_STATE_HANDED_OFF
	tryFailed    = taskv1.AttemptState_ATTEMPT_STATE_FAILED
	postponed    = taskv1.AttemptState_ATTEMPT_STATE_POSTPONED
)

func at(minute int) *timestamppb.Timestamp {
	return timestamppb.New(time.Date(2026, 12, 30, 12, minute, 0, 0, time.UTC))
}

func attempt(number int32, state taskv1.AttemptState, from, to int) *taskv1.Attempt {
	a := &taskv1.Attempt{Number: number, State: state, Worker: "w", Implementation: "pen", StartedAt: at(from)}
	if state != tryActive {
		a.EndedAt = at(to)
	}
	return a
}

// looked is an attempt that only found that its task has to wait.
func looked(number int32, minute int, why string) *taskv1.Attempt {
	a := attempt(number, postponed, minute, minute)
	a.Explanation = why
	return a
}

// moves are the transitions of one task, to each state at its minute.
func moves(id string, states []taskv1.State, minutes ...int) (all []*taskv1.Transition) {
	for i, state := range states {
		all = append(all, &taskv1.Transition{Task: id, To: state, At: at(minutes[i])})
	}
	return all
}

func minute(t *timestamppb.Timestamp) string {
	if t == nil {
		return "?"
	}
	return fmt.Sprint(t.AsTime().Minute())
}

// told writes each part in a line, and checks that it belongs to the right one.
func told(t *testing.T, parts []story.Part) []string {
	t.Helper()
	var lines []string
	for i, p := range parts {
		words := []string{string(p.Kind), p.Task}
		if p.Number > 0 {
			words = append(words, fmt.Sprintf("#%d", p.Number))
		}
		if p.Wait != "" {
			words = append(words, "for "+string(p.Wait))
		}
		if p.Looks > 0 {
			words = append(words, fmt.Sprintf("x%d", p.Looks))
		}
		if p.How != "" {
			words = append(words, p.How)
		}
		lines = append(lines, strings.Join(append(words, minute(p.Began)+"-"+minute(p.Ended)), " "))
		switch {
		case i == 0:
			if p.Kind != story.Request || p.Parent != -1 {
				t.Errorf("the first part is %+v, want the request", p)
			}
		case p.Kind == story.Try || p.Kind == story.Wait || p.Task == parts[0].Task:
			if p.Parent < 0 || parts[p.Parent].Task != p.Task {
				t.Errorf("%s belongs to %d", lines[i], p.Parent)
			}
		default:
			if p.Parent < 0 || parts[p.Parent].Task != task.Owner(p.Task) {
				t.Errorf("%s belongs to %d", lines[i], p.Parent)
			}
		}
	}
	return lines
}

func expect(t *testing.T, tasks []*taskv1.Task, history []*taskv1.Transition, want ...string) []story.Part {
	t.Helper()
	parts := story.Tell(tasks, history)
	if got := told(t, parts); !slices.Equal(got, want) {
		t.Errorf("told\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if again := told(t, story.Tell(tasks, history)); !slices.Equal(again, told(t, parts)) {
		t.Errorf("the same input gave another story: %q", again)
	}
	return parts
}

func TestARequestThatLandedAfterARepair(t *testing.T) {
	t.Parallel()
	written := attempt(1, trySucceeded, 2, 4)
	written.Models, written.Usage = []string{"sol"}, &taskv1.Usage{Microdollars: 5, InputTokens: 7}
	written.Explanation = "secret"
	parts := expect(t, []*taskv1.Task{
		{Id: "job", State: succeeded, SubmittedAt: at(0), HandedOffTo: "job/fix", Origin: &taskv1.Origin{Kind: "github"}, Attempts: []*taskv1.Attempt{attempt(1, tryHandedOff, 0, 1)}},
		{Id: "job/write", State: succeeded, SubmittedAt: at(1), Attempts: []*taskv1.Attempt{written}},
		{Id: "job/check", State: succeeded, SubmittedAt: at(1), Bindings: []*taskv1.Binding{{From: "write"}}, Attempts: []*taskv1.Attempt{
			looked(1, 5, "the check"), looked(2, 6, "the check"), attempt(3, trySucceeded, 7, 8),
		}},
		{Id: "job/fix", State: succeeded, SubmittedAt: at(8), Attempts: []*taskv1.Attempt{attempt(1, tryFailed, 9, 12), attempt(2, trySucceeded, 13, 15)}},
	}, slices.Concat(
		moves("job", []taskv1.State{blocked, ready, running, handedOff, succeeded}, 0, 0, 0, 1, 15),
		moves("job/write", []taskv1.State{blocked, ready, running, succeeded}, 1, 1, 2, 4),
		moves("job/check", []taskv1.State{blocked, ready, running, succeeded}, 1, 4, 5, 8),
		moves("job/fix", []taskv1.State{blocked, ready, running, succeeded}, 8, 8, 9, 15),
	),
		"request job succeeded 0-15",
		"try job #1 handed off 0-1",
		"wait job for other tasks 1-15",
		"wait job/write for a worker 1-2",
		"wait job/check for other tasks 1-4",
		"task job/write succeeded 2-4",
		"try job/write #1 succeeded 2-4",
		"wait job/check for a worker 4-5",
		"task job/check succeeded 5-8",
		"wait job/check for a time or something outside x2 5-7",
		"try job/check #3 succeeded 7-8",
		"wait job/fix for a worker 8-9",
		"task job/fix succeeded 9-15",
		"try job/fix #1 failed 9-12",
		"wait job/fix for a worker 12-13",
		"try job/fix #2 succeeded 13-15",
	)
	if parts[0].Origin.GetKind() != "github" || parts[0].By != "w" {
		t.Errorf("the request is %+v", parts[0])
	}
	if p := parts[6]; p.Usage.GetInputTokens() != 7 || !slices.Equal(p.Models, []string{"sol"}) || p.Implementation != "pen" {
		t.Errorf("the try is %+v", p)
	}
	if got := fmt.Sprintf("%v", parts); strings.Contains(got, "secret") {
		t.Errorf("a text was copied: %s", got)
	}
}

func TestATryThatMovedFromOnePlanToAnother(t *testing.T) {
	t.Parallel()
	refused, done := attempt(1, postponed, 1, 2), attempt(2, trySucceeded, 10, 12)
	refused.Quota, refused.QuotaLimited, refused.PlanRetryAt = "claude-plan", true, at(50)
	done.Quota = "codex-plan"
	parts := expect(t, []*taskv1.Task{{Id: "job", State: succeeded, SubmittedAt: at(0), Attempts: []*taskv1.Attempt{refused, done}}},
		moves("job", []taskv1.State{blocked, ready, running, ready, running, succeeded}, 0, 0, 1, 2, 10, 12),
		"request job succeeded 1-12",
		"wait job for a worker 0-1",
		"try job #1 postponed 1-2",
		"wait job for a plan or money 2-10",
		"try job #2 succeeded 10-12",
	)
	if parts[2].Plan != "claude-plan" || parts[4].Plan != "codex-plan" || parts[0].Origin != nil {
		t.Errorf("the plans are %q and %q, and the origin %v", parts[2].Plan, parts[4].Plan, parts[0].Origin)
	}
}

func TestACheckThatIsLookedAtManyTimes(t *testing.T) {
	t.Parallel()
	expect(t, []*taskv1.Task{{Id: "job", State: ready, Attempts: []*taskv1.Attempt{
		looked(1, 1, "the check"), looked(2, 2, "the check"), looked(3, 3, "the check"), looked(4, 4, "another thing"),
	}}}, moves("job", []taskv1.State{ready}, 0),
		"request job 1-?",
		"wait job for a worker 0-1",
		"wait job for a time or something outside x3 1-4",
		"wait job for a time or something outside x1 4-?",
	)
}

func TestAQuestionThatWasAnsweredAndOneThatWaits(t *testing.T) {
	t.Parallel()
	answer := attempt(1, trySucceeded, 5, 5)
	answer.Worker = "dave"
	parts := expect(t, []*taskv1.Task{
		{Id: "job", State: running, SubmittedAt: at(0), Attempts: []*taskv1.Attempt{attempt(1, tryActive, 0, 0)}},
		{Id: "job/ask", Human: true, State: succeeded, SubmittedAt: at(1), Attempts: []*taskv1.Attempt{answer}},
		{Id: "job/more", Human: true, State: ready, SubmittedAt: at(6)},
	}, slices.Concat(
		moves("job", []taskv1.State{ready, running}, 0, 0),
		moves("job/ask", []taskv1.State{ready, succeeded}, 1, 5),
		moves("job/more", []taskv1.State{ready}, 6),
	),
		"request job 0-?",
		"try job #1 0-?",
		"question job/ask succeeded 5-5",
		"wait job/ask for a person 1-5",
		"question job/more ?-?",
		"wait job/more for a person 6-?",
	)
	if parts[2].By != "dave" {
		t.Errorf("answered by %q", parts[2].By)
	}
}

func TestARequestThatIsAQuestion(t *testing.T) {
	t.Parallel()
	expect(t, []*taskv1.Task{{Id: "ask", Human: true, State: ready, SubmittedAt: at(0)}}, moves("ask", []taskv1.State{ready}, 0),
		"request ask ?-?",
		"question ask ?-?",
		"wait ask for a person 0-?",
	)
}

func TestARequestThatFailed(t *testing.T) {
	t.Parallel()
	parts := expect(t, []*taskv1.Task{{Id: "job", State: failed, SubmittedAt: at(0), Outcome: &taskv1.Outcome{Kind: &taskv1.Outcome_Failure{
		Failure: &taskv1.Failure{Reason: taskv1.Reason_REASON_BUDGET_EXHAUSTED},
	}}}}, moves("job", []taskv1.State{blocked, ready, failed}, 0, 0, 20),
		"request job failed ?-20",
		"wait job for a plan or money 0-20",
	)
	if parts[0].Reason != taskv1.Reason_REASON_BUDGET_EXHAUSTED {
		t.Errorf("it failed for %v", parts[0].Reason)
	}
}

func TestARequestThatStillRuns(t *testing.T) {
	t.Parallel()
	parts := expect(t, []*taskv1.Task{
		{Id: "job", State: ready, SubmittedAt: at(0), Attempts: []*taskv1.Attempt{looked(1, 2, "its part")}},
		{Id: "job/part", State: ready, SubmittedAt: at(1), MonthlyHeldMicrodollars: 1},
		{Id: "job/later", State: blocked, SubmittedAt: at(2), Bindings: []*taskv1.Binding{{From: "part"}}},
		{Id: "job/over", State: handedOff, SubmittedAt: at(2), HandedOffTo: "job/over/next", Attempts: []*taskv1.Attempt{attempt(1, tryHandedOff, 3, 4)}},
		{Id: "job/kept", State: succeeded, SubmittedAt: at(3), ReusedView: 7},
	}, slices.Concat(
		moves("job", []taskv1.State{ready}, 0),
		moves("job/part", []taskv1.State{ready}, 1),
		moves("job/over", []taskv1.State{ready, running, handedOff}, 2, 3, 4),
		moves("job/kept", []taskv1.State{succeeded}, 3),
	),
		"request job 2-?",
		"wait job for a worker 0-2",
		"task job/part ?-?",
		"wait job/part for a plan or money 1-?",
		"wait job for other tasks x1 2-?",
		"task job/later ?-?",
		"wait job/later for other tasks 2-?",
		"wait job/over for a worker 2-3",
		"task job/over 3-?",
		"try job/over #1 handed off 3-4",
		"task job/kept succeeded ?-3",
		"wait job/over for other tasks 4-?",
	)
	if by := parts[10].By; by != "a reused view" {
		t.Errorf("the reused one is by %q", by)
	}
}

func TestTimesThatAreNotRecordedAreAbsent(t *testing.T) {
	t.Parallel()
	bare := &taskv1.Attempt{Number: 1, State: trySucceeded}
	parts := expect(t, []*taskv1.Task{
		{Id: "job", State: succeeded, Attempts: []*taskv1.Attempt{bare}},
		{Id: "job/timed", State: ready, SubmittedAt: at(1)},
	}, nil,
		"request job succeeded ?-?",
		"task job/timed ?-?",
		"try job #1 succeeded ?-?",
	)
	if p := parts[0]; p.Submitted != nil || p.Ready != nil {
		t.Errorf("times were made up: %+v", p)
	}
	expect(t, []*taskv1.Task{
		{Id: "job", State: ready},
		{Id: "job/timed", State: ready, SubmittedAt: at(1)},
		{Id: "job/bare", State: failed},
	}, nil,
		"request job ?-?",
		"task job/timed ?-?",
		"task job/bare failed ?-?",
	)
	expect(t, nil, nil)
}
