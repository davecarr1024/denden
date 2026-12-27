package task_test

import (
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	testingv1 "github.com/davecarr1024/denden/gen/denden/testing/v1"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

const (
	writing = "denden.testing.v1.WritingService."
	roll    = "denden.testing.v1.ArithmeticService.Roll"

	invalidInput     = taskv1.Reason_REASON_INVALID_INPUT
	notPossible      = taskv1.Reason_REASON_NOT_POSSIBLE
	attemptsUsedUp   = taskv1.Reason_REASON_ATTEMPTS_EXHAUSTED
	dependencyFailed = taskv1.Reason_REASON_DEPENDENCY_FAILED
	cancelled        = taskv1.Reason_REASON_CANCELLED
)

// startJob submits a root task that may do anything, and claims it.
func startJob(s *tt.Scheduler) *tt.Attempt {
	s.Submit("job", tt.Study("rail").Cap(100))
	return s.Claim("job")
}

// complete claims a task and returns a note from it.
func complete(s *tt.Scheduler, id, text string) {
	s.Claim(id).Return(tt.Note(text))
}

// fail claims a task and reports that it is not possible, for want of a map.
func fail(s *tt.Scheduler, id string) {
	s.Claim(id).Fail(notPossible, "no map")
}

// plain returns the input of tt.Draft("plain") with some sources filled in.
func plain(sources ...string) *testingv1.DraftRequest {
	r := &testingv1.DraftRequest{Style: "plain"}
	for _, text := range sources {
		r.Sources = append(r.Sources, tt.Note(text))
	}
	return r
}

// otherVersion makes a stored task look as if it was submitted under a version
// of its contract that this program does not have.
func otherVersion(t *taskv1.Task) { t.ContractVersion = 7 }
