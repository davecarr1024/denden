package tasktest

import (
	"slices"
	"strings"

	"google.golang.org/protobuf/proto"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/task"
)

// The states of tasks and attempts, for tests to name.
const (
	Blocked   = taskv1.State_STATE_BLOCKED
	Ready     = taskv1.State_STATE_READY
	Running   = taskv1.State_STATE_RUNNING
	HandedOff = taskv1.State_STATE_HANDED_OFF
	Succeeded = taskv1.State_STATE_SUCCEEDED
	Failed    = taskv1.State_STATE_FAILED
	Cancelled = taskv1.State_STATE_CANCELLED

	AttemptActive    = taskv1.AttemptState_ATTEMPT_STATE_ACTIVE
	AttemptSucceeded = taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED
	AttemptHandedOff = taskv1.AttemptState_ATTEMPT_STATE_HANDED_OFF
	AttemptFailed    = taskv1.AttemptState_ATTEMPT_STATE_FAILED
	AttemptExpired   = taskv1.AttemptState_ATTEMPT_STATE_EXPIRED
	AttemptPostponed = taskv1.AttemptState_ATTEMPT_STATE_POSTPONED
	AttemptCancelled = taskv1.AttemptState_ATTEMPT_STATE_CANCELLED
)

// Task returns a stored task, or nil.
func (s *Scheduler) Task(id string) *taskv1.Task { return find(s.tasks, id) }

// Tasks returns every stored task, sorted by ID.
func (s *Scheduler) Tasks() []*taskv1.Task { return s.tasks }

// History returns every transition so far.
func (s *Scheduler) History() []*taskv1.Transition { return s.history }

// Committed returns what the tree has spent or may have spent.
func (s *Scheduler) Committed() int64 { return task.NewTree(s.tasks...).Committed() }

// Claimable says why an offer may not start a task now, if it may not.
func (s *Scheduler) Claimable(id string, most int64) error {
	t := s.Task(id)
	return task.NewTree(s.tasks...).Claimable(t, &taskv1.Offer{
		Contract: t.Contract, ContractVersion: t.ContractVersion,
		Implementation: "test", ImplementationVersion: "1", MaxMicrodollars: most,
	}, s.now)
}

func (s *Scheduler) get(id string) *taskv1.Task {
	s.t.Helper()
	found := s.Task(id)
	if found == nil {
		s.t.Fatalf("there is no task %s", id)
	}
	return found
}

// ExpectState checks the state of one or more tasks.
func (s *Scheduler) ExpectState(want taskv1.State, ids ...string) {
	s.t.Helper()
	for _, id := range ids {
		if got := s.get(id).State; got != want {
			s.t.Fatalf("%s is %s, want %s", id, name(got), name(want))
		}
	}
}

// ExpectValue checks that a task succeeded with a value.
func (s *Scheduler) ExpectValue(id string, want proto.Message) {
	s.t.Helper()
	s.ExpectState(Succeeded, id)
	if got := s.get(id).Outcome.GetValue(); !proto.Equal(got, Pack(want)) {
		s.t.Fatalf("%s returned %v, want %v", id, got, want)
	}
}

// ExpectFailure checks that a task failed or was cancelled for a reason, which
// task caused it, and that its explanation mentions a text.
func (s *Scheduler) ExpectFailure(id string, reason taskv1.Reason, cause, mentions string) {
	s.t.Helper()
	want := Failed
	if reason == taskv1.Reason_REASON_CANCELLED {
		want = Cancelled
	}
	s.ExpectState(want, id)
	got := s.get(id).Outcome.GetFailure()
	if got.GetReason() != reason || got.GetCause() != cause || !strings.Contains(got.GetExplanation(), mentions) {
		s.t.Fatalf("%s failed with %v, want %s caused by %q and mentioning %q", id, got, reason, cause, mentions)
	}
}

// ExpectAttempts checks how every attempt at a task stands.
func (s *Scheduler) ExpectAttempts(id string, want ...taskv1.AttemptState) {
	s.t.Helper()
	var got []taskv1.AttemptState
	for _, a := range s.get(id).Attempts {
		got = append(got, a.State)
	}
	if !slices.Equal(got, want) {
		s.t.Fatalf("the attempts at %s are %v, want %v", id, got, want)
	}
}

// ExpectInput checks the input that an implementation of a task receives.
func (s *Scheduler) ExpectInput(id string, want proto.Message) {
	s.t.Helper()
	if got := s.get(id).CompleteInput; !proto.Equal(got, Pack(want)) {
		s.t.Fatalf("the input of %s is %v, want %v", id, got, want)
	}
}

// ExpectCommitted checks what the tree has spent or may have spent.
func (s *Scheduler) ExpectCommitted(want int64) {
	s.t.Helper()
	if got := s.Committed(); got != want {
		s.t.Fatalf("%d is committed, want %d", got, want)
	}
}

func find(tasks []*taskv1.Task, id string) *taskv1.Task {
	for _, t := range tasks {
		if t.Id == id {
			return t
		}
	}
	return nil
}
