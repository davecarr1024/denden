package pages_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	driftv1 "github.com/davecarr1024/denden/gen/denden/drift/v1"
	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
)

func TestTheWorldNotesTheKnowledgeOfATaskThatItDoesNotShow(t *testing.T) {
	t.Parallel()
	input, err := anypb.New(&driftv1.WriteReportRequest{Evidence: &driftv1.Remembered{
		Refs: []*knowledgev1.Ref{{Item: "facts/tide", Version: 1}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	// The request ended too long ago to be shown.
	old := done("job", time.Hour)
	old.CompleteInput = input
	world := &clocked{}
	world.set(noon, old)

	answer, _ := open(world, "/world")

	body := answer.Body.String()
	if got := onMap(body); len(got) != 0 {
		t.Errorf("the map shows %q", got)
	}
	if !strings.Contains(body, `data-undrawn="known:job:facts/tide@1"`) {
		t.Errorf("the knowledge is not noted:\n%s", body)
	}
}

func TestTheWorldWarnsWhenNoEndedRequestSaysWhenItEnded(t *testing.T) {
	t.Parallel()
	// All were cancelled while they waited, and the history does not say when.
	var tasks []*taskv1.Task
	for i := range 10 {
		tasks = append(tasks, &taskv1.Task{Id: fmt.Sprint("job-", i), State: taskv1.State_STATE_CANCELLED})
	}
	world := &clocked{}
	world.set(noon, tasks...)

	answer, _ := open(recorded{clocked: world}, "/world")

	if body := answer.Body.String(); !strings.Contains(body, "do not reach back") {
		t.Errorf("does not say that it may be incomplete:\n%s", body)
	}
}

func TestTheWorldDrawsWhatIsPlannedBeforeWhatIsDone(t *testing.T) {
	t.Parallel()
	tasks := []*taskv1.Task{running("job")}
	for i := range 40 {
		tasks = append(tasks, done(fmt.Sprint("job/part-", i), time.Second))
	}
	// It was submitted last.
	tasks = append(tasks, &taskv1.Task{Id: "job/next", State: taskv1.State_STATE_READY})
	world := &clocked{}
	world.set(noon, tasks...)

	answer, _ := open(world, "/world")

	if shown := onMap(answer.Body.String()); len(shown) != 40 || !slices.Contains(shown, "job/next") {
		t.Errorf("the map shows %q", shown)
	}
}

func TestTheWorldDatesAHandoffToWhatLostADependencyFromTheHistory(t *testing.T) {
	t.Parallel()
	gone := &taskv1.Task{Id: "job/part", State: taskv1.State_STATE_CANCELLED}
	after := &taskv1.Task{
		Id: "job/after", State: taskv1.State_STATE_FAILED, SubmittedAt: timestamppb.New(noon.Add(-time.Hour)),
		Bindings: []*taskv1.Binding{{Field: "sources", From: "part"}},
	}
	root := done("job", 2*time.Hour)
	root.State, root.HandedOffTo = taskv1.State_STATE_FAILED, after.Id
	root.Attempts[0].State = taskv1.AttemptState_ATTEMPT_STATE_HANDED_OFF
	world := &clocked{}
	world.set(noon, root, gone, after)

	answer, _ := open(recorded{clocked: world, history: []*taskv1.Transition{
		{Task: "job/part", To: taskv1.State_STATE_CANCELLED, At: timestamppb.New(noon.Add(-30 * time.Second))},
	}}, "/world")

	body := answer.Body.String()
	if got, want := onMap(body), []string{"job", "job/after", "job/part"}; !slices.Equal(got, want) {
		t.Errorf("the map shows %q, want %q", got, want)
	}
	if got := strings.Count(body, `data-age="30"`); got != 4 {
		t.Errorf("%d things are 30 seconds old:\n%s", got, body)
	}
}

func TestTheWorldNeedsNoHistoryForARequestThatDatesItsOwnEnd(t *testing.T) {
	t.Parallel()
	part := done("job/part", time.Hour)
	part.State = taskv1.State_STATE_FAILED
	part.Outcome = &taskv1.Outcome{Kind: &taskv1.Outcome_Failure{Failure: &taskv1.Failure{
		Reason: taskv1.Reason_REASON_BUDGET_EXHAUSTED,
	}}}
	world := &clocked{}
	world.set(noon, done("job", 30*time.Second), part)

	answer, _ := open(recorded{clocked: world, fails: true}, "/world")

	body := answer.Body.String()
	if got, want := onMap(body), []string{"job", "job/part"}; !slices.Equal(got, want) {
		t.Errorf("the map shows %q, want %q", got, want)
	}
	if strings.Contains(body, "may be incomplete") {
		t.Errorf("says that it may be incomplete:\n%s", body)
	}
}

func TestTheWorldEndsARequestWithWhatItLastWaitedFor(t *testing.T) {
	t.Parallel()
	part := done("job/part", 30*time.Second)
	part.State, part.Attempts[0].State = taskv1.State_STATE_FAILED, taskv1.AttemptState_ATTEMPT_STATE_FAILED
	// It never ran, and takes two values of the same task.
	after := &taskv1.Task{
		Id: "job/after", State: taskv1.State_STATE_FAILED, SubmittedAt: timestamppb.New(noon.Add(-time.Hour)),
		Bindings: []*taskv1.Binding{{Field: "sources", From: "part"}, {Field: "evidence", From: "part"}},
	}
	root := done("job", 2*time.Hour)
	root.State, root.HandedOffTo = taskv1.State_STATE_FAILED, after.Id
	root.Attempts[0].State = taskv1.AttemptState_ATTEMPT_STATE_HANDED_OFF
	world := &clocked{}
	world.set(noon, root, part, after)

	answer, _ := open(world, "/world")

	body := answer.Body.String()
	if got, want := onMap(body), []string{"job", "job/after", "job/part"}; !slices.Equal(got, want) {
		t.Errorf("the map shows %q, want %q", got, want)
	}
	// The request and each of its tasks have the one age.
	if got := strings.Count(body, `data-age="30"`); got != 4 {
		t.Errorf("%d things are 30 seconds old:\n%s", got, body)
	}
}
