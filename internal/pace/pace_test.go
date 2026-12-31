package pace_test

import (
	"reflect"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/judge"
	"github.com/davecarr1024/denden/internal/pace"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/review"
	"github.com/davecarr1024/denden/internal/story"
)

var now = time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)

func at(minutes int) *timestamppb.Timestamp {
	return timestamppb.New(now.Add(time.Duration(minutes) * time.Minute))
}

// waiting is a request of one task with an open wait.
func waiting(id, contract string, kind story.WaitKind, minutes int) pace.Request {
	return pace.Request{
		ID:    id,
		Tasks: []*taskv1.Task{{Id: id, Contract: contract, State: taskv1.State_STATE_READY}},
		Story: []story.Part{{Kind: story.Wait, Task: id, Wait: kind, Began: at(-minutes)}},
	}
}

func running(id string, lease int) pace.Request {
	r := waiting(id, "", story.ForWorker, 30)
	r.Tasks = append(r.Tasks, &taskv1.Task{Id: id + "/step", State: taskv1.State_STATE_RUNNING, Attempts: []*taskv1.Attempt{{Deadline: at(lease)}}})
	return r
}

func TestEachWaitHasItsCause(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		contract string
		kind     story.WaitKind
		want     pace.Cause
	}{
		"a person":          {"", story.ForPerson, pace.You},
		"a plan":            {develop.WriteChange.Name, story.ForBudget, pace.Budget},
		"writing":           {develop.WriteChange.Name, story.ForWorker, pace.Writer},
		"repairing":         {develop.FixChange.Name, story.ForWorker, pace.Writer},
		"a second opinion":  {review.SecondOpinion.Name, story.ForWorker, pace.Reviewer},
		"an opinion":        {review.AvailableOpinion.Name, story.ForWorker, pace.Reviewer},
		"defects":           {review.FindDefects.Name, story.ForWorker, pace.Reviewer},
		"simplifications":   {review.FindSimplifications.Name, story.ForWorker, pace.Reviewer},
		"project defects":   {review.FindProjectDefects.Name, story.ForWorker, pace.Reviewer},
		"available defects": {review.AvailableProjectDefects.Name, story.ForWorker, pace.Reviewer},
		"judging":           {judge.JudgeChange.Name, story.ForWorker, pace.Reviewer},
		"explaining":        {judge.ExplainChange.Name, story.ForWorker, pace.Reviewer},
		"another worker":    {publish.PublishChange.Name, story.ForWorker, pace.Worker},
		"the check":         {publish.CheckChange.Name, story.ForOutside, pace.Check},
		"assessing":         {publish.AssessChange.Name, story.ForOutside, pace.Landing},
		"landing":           {publish.LandChange.Name, story.ForOutside, pace.Landing},
		"something outside": {publish.OpenChange.Name, story.ForOutside, pace.Outside},
	} {
		got := pace.Of([]pace.Request{waiting("job", test.contract, test.kind, 5)}, now)
		want := pace.Pace{Waits: []pace.Wait{{Cause: test.want, Requests: []pace.Held{{ID: "job", Since: at(-5).AsTime()}}}}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %+v, want %+v", name, got, want)
		}
	}
}

func TestWhatHoldsNothingBack(t *testing.T) {
	t.Parallel()
	ended := waiting("ended", "", story.ForPerson, 5)
	ended.Story[0].Ended = at(-1)
	final := waiting("final", "", story.ForPerson, 5)
	final.Tasks[0].State = taskv1.State_STATE_CANCELLED
	got := pace.Of([]pace.Request{
		ended, final,
		waiting("tasks", "", story.ForTasks, 5),
		waiting("short", develop.WriteChange.Name, story.ForWorker, 0),
		running("busy", 1),
		running("silent", -1),
	}, now)
	// A worker whose lease has ended is not at work, and the request waits.
	if got.Working != 1 || len(got.Waits) != 1 || got.Waits[0].Requests[0].ID != "silent" {
		t.Errorf("got %+v, want one at work and only the silent one to wait", got)
	}
}

func TestTheCauseThatHoldsTheMostComesFirst(t *testing.T) {
	t.Parallel()
	// Its wait for a person began first, so that is the one that counts.
	both := waiting("both", "", story.ForBudget, 10)
	both.Story = append(both.Story,
		story.Part{Kind: story.Wait, Task: "both", Wait: story.ForPerson, Began: at(-20)},
		story.Part{Kind: story.Wait, Task: "both", Wait: story.ForOutside, Began: at(-15)})
	got := pace.Of([]pace.Request{
		waiting("write", develop.WriteChange.Name, story.ForWorker, 30),
		waiting("check", publish.CheckChange.Name, story.ForOutside, 40),
		both,
		waiting("ask", "", story.ForPerson, 50),
	}, now)
	var order []string
	for _, wait := range got.Waits {
		for _, held := range wait.Requests {
			order = append(order, string(wait.Cause)+": "+held.ID)
		}
	}
	want := []string{"you: ask", "you: both", "the check: check", "a writer: write"}
	if !reflect.DeepEqual(order, want) {
		t.Errorf("got %q, want %q", order, want)
	}
}

func TestAPlanWaitSaysWhenItGoesOnIfTheTaskKnows(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		task *taskv1.Task
		want time.Time
	}{
		"a plan": {&taskv1.Task{NotBefore: at(20), Attempts: []*taskv1.Attempt{{Quota: "p", PlanRetryAt: at(20), EndedAt: at(-5)}}}, at(20).AsTime()},
		"a time": {&taskv1.Task{NotBefore: at(7)}, at(7).AsTime()},
		"past":   {&taskv1.Task{NotBefore: at(-1)}, time.Time{}},
		"none":   {&taskv1.Task{}, time.Time{}},
	} {
		r := waiting("job", "", story.ForBudget, 5)
		test.task.Id, test.task.State = "job", taskv1.State_STATE_READY
		r.Tasks = []*taskv1.Task{test.task}
		if got := pace.Of([]pace.Request{r}, now).Waits[0].Requests[0].GoesOn; !got.Equal(test.want) {
			t.Errorf("%s: goes on at %v, want %v", name, got, test.want)
		}
	}
}
