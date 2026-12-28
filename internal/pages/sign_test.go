package pages

import (
	"slices"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/task"
)

const (
	blocked, ready, running  = taskv1.State_STATE_BLOCKED, taskv1.State_STATE_READY, taskv1.State_STATE_RUNNING
	handedOff                = taskv1.State_STATE_HANDED_OFF
	succeeded, failed        = taskv1.State_STATE_SUCCEEDED, taskv1.State_STATE_FAILED
	cancelled                = taskv1.State_STATE_CANCELLED
	active, broke            = taskv1.AttemptState_ATTEMPT_STATE_ACTIVE, taskv1.AttemptState_ATTEMPT_STATE_FAILED
	expired, attemptPostpone = taskv1.AttemptState_ATTEMPT_STATE_EXPIRED, taskv1.AttemptState_ATTEMPT_STATE_POSTPONED
)

var noon = time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)

func at(d time.Duration) *timestamppb.Timestamp { return timestamppb.New(noon.Add(d)) }

// attempt is one by ann with a pen, whose lease ends some time after noon.
func attempt(state taskv1.AttemptState, lease time.Duration) *taskv1.Attempt {
	return &taskv1.Attempt{Worker: "ann", Implementation: "pen", State: state, Deadline: at(lease)}
}

func failure(why string) *taskv1.Outcome {
	return &taskv1.Outcome{Kind: &taskv1.Outcome_Failure{Failure: &taskv1.Failure{Explanation: why}}}
}

func from(keys ...string) []*taskv1.Binding {
	var bindings []*taskv1.Binding
	for _, key := range keys {
		bindings = append(bindings, &taskv1.Binding{Field: "f", From: key})
	}
	return bindings
}

func TestEverySignSaysWhatIsRecorded(t *testing.T) {
	t.Parallel()
	siblings := []*taskv1.Task{{Id: "a", State: handedOff, CapMicrodollars: 250_000}, {Id: "a/done", State: succeeded}, {Id: "a/slow", State: running}, {Id: "a/later", State: blocked}}
	for _, test := range []struct {
		name  string
		task  *taskv1.Task
		look  string
		words string
		why   string
		marks []string
		until *timestamppb.Timestamp
	}{
		{
			"running", &taskv1.Task{State: running, Attempts: []*taskv1.Attempt{attempt(active, time.Second)}},
			"lit", "running", "by pen on ann", nil, nil,
		},
		{
			"the lease ends at this moment", &taskv1.Task{State: running, Attempts: []*taskv1.Attempt{attempt(active, 0)}},
			"dim", "worker went silent", "the lease of ann has ended, which is not recorded yet", nil, nil,
		},
		{
			"tried again", &taskv1.Task{State: running, Attempts: []*taskv1.Attempt{attempt(broke, 0), attempt(expired, 0), attempt(active, time.Second)}},
			"lit", "running", "by pen on ann", []string{"2 broken attempts"}, nil,
		},
		{
			"postponed", &taskv1.Task{
				State: ready, NotBefore: at(90 * time.Minute), WaitingFor: "quota",
				Attempts: []*taskv1.Attempt{attempt(attemptPostpone, 0)},
			}, "dim", "postponed", "because of quota", nil, at(90 * time.Minute),
		},
		{
			"no longer postponed", &taskv1.Task{State: ready, NotBefore: at(0), WaitingFor: "quota"},
			"dim", "ready", "no worker has taken it; the reason is not known", nil, nil,
		},
		{
			"held by the month", &taskv1.Task{State: ready, MonthlyHeldMicrodollars: 5},
			"dim", "held up", "held by the monthly budget", nil, nil,
		},
		{
			"for a person", &taskv1.Task{State: ready, Human: true, Contract: "a.b.Choose"},
			"asks", "waits for you", "to answer Choose", nil, nil,
		},
		{
			"blocked", &taskv1.Task{State: blocked, Bindings: from("slow", "done", "slow", "later", "missing")},
			"dim", "held up", "because it needs the value of slow, later", nil, nil,
		},
		{
			"left by another server", &taskv1.Task{State: blocked, Bindings: from("done")},
			"dim", "held up", "everything it needs has ended, and no server has gone on with it; the reason is not known", nil, nil,
		},
		{
			"blocked, but only here", &taskv1.Task{State: blocked, Stalled: true, Contract: "a.b.Look", ContractVersion: 7, Bindings: from("done")},
			"dim", "held up", "because only a server with version 7 of Look can go on with it", nil, nil,
		},
		{
			"handed off, but only here", &taskv1.Task{State: handedOff, Stalled: true, Contract: "a.b.Look", ContractVersion: 7, HandedOffTo: "a/x/y"},
			"dim", "held up", "because only a server with version 7 of Look can go on with it, although a/x/y took over and is done", nil, nil,
		},
		{
			"too expensive", &taskv1.Task{State: ready, UnaffordableMicrodollars: 250_001},
			"dim", "held up", "because an attempt may cost $0.250001, and $0.2500 is left of the cap", nil, nil,
		},
		{
			"affordable again", &taskv1.Task{State: ready, UnaffordableMicrodollars: 250_000},
			"dim", "ready", "no worker has taken it; the reason is not known", nil, nil,
		},
		{"handed off", &taskv1.Task{State: handedOff, HandedOffTo: "a/x/y"}, "passed", "handed off", "to a/x/y", nil, nil},
		{
			"succeeded after one broken attempt", &taskv1.Task{State: succeeded, Attempts: []*taskv1.Attempt{attempt(broke, 0), attempt(active, 0)}},
			"succeeded", "succeeded", "by pen", []string{"1 broken attempt"}, nil,
		},
		{"reused", &taskv1.Task{State: succeeded, ReusedView: 7}, "succeeded", "succeeded", "by view 7", []string{"reused view 7"}, nil},
		{
			"another took over", &taskv1.Task{State: succeeded, HandedOffTo: "a/x/y", Attempts: []*taskv1.Attempt{attempt(active, 0)}},
			"succeeded", "succeeded", "because a/x/y took over and is done", nil, nil,
		},
		{
			"failed at once", &taskv1.Task{State: failed, Outcome: failure("not possible"), Attempts: []*taskv1.Attempt{attempt(broke, 0)}},
			"failed", "failed", "not possible", nil, nil,
		},
		{
			"failed after three tries", &taskv1.Task{
				State: failed, Outcome: failure("gave up"), Attempts: []*taskv1.Attempt{attempt(broke, 0), attempt(expired, 0), attempt(broke, 0)},
			}, "failed", "failed", "gave up", []string{"2 broken attempts"}, nil,
		},
		{
			"failed after another took over", &taskv1.Task{
				State: failed, Outcome: failure("no rail"), Attempts: []*taskv1.Attempt{attempt(expired, 0), attempt(taskv1.AttemptState_ATTEMPT_STATE_HANDED_OFF, 0)},
			}, "failed", "failed", "no rail", []string{"1 broken attempt"}, nil,
		},
		{
			"cancelled before another try", &taskv1.Task{State: cancelled, Outcome: failure("enough"), Attempts: []*taskv1.Attempt{attempt(broke, 0)}},
			"cancelled", "cancelled", "enough", nil, nil,
		},
		{"failed", &taskv1.Task{State: failed, Outcome: failure("no rail")}, "failed", "failed", "no rail", nil, nil},
		{"cancelled", &taskv1.Task{State: cancelled, Outcome: failure("enough")}, "cancelled", "cancelled", "enough", nil, nil},
		{"from a newer server", &taskv1.Task{State: 99}, "dim", "99", "this program does not know the state", nil, nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			test.task.Id = "a/x"
			got := signOf(task.NewTree(append(siblings, test.task)...), test.task, noon)
			if got.Look != test.look || got.Words != test.words || got.Why != test.why || !slices.Equal(got.Marks, test.marks) || !proto.Equal(got.At, test.until) {
				t.Errorf("sign = %+v, want %s, %q, %q, %q, until %v", got, test.look, test.words, test.why, test.marks, test.until)
			}
		})
	}
}

func TestARunningParentNamesOnlyItsUnfinishedChildren(t *testing.T) {
	t.Parallel()
	parent := &taskv1.Task{Id: "a", State: running, Attempts: []*taskv1.Attempt{attempt(active, time.Second)}}
	tree := task.NewTree(parent, &taskv1.Task{Id: "a/one", State: succeeded}, &taskv1.Task{Id: "a/two", State: handedOff},
		&taskv1.Task{Id: "a/two/deep", State: ready}, &taskv1.Task{Id: "a/three", State: ready}, &taskv1.Task{Id: "a/new", State: 99})
	got := signOf(tree, parent, noon)
	if want := "by pen on ann; unfinished below it: new, three, two"; got.Look != "lit" || got.Why != want {
		t.Errorf("sign = %+v, want it lit with %q", got, want)
	}
}
