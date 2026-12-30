package task_test

import (
	"testing"
	"time"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/task"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

func TestATaskCanBeLeftToAnotherProviderThanThatOfAnEarlierOne(t *testing.T) {
	t.Parallel()
	s := tt.New(t)
	s.Submit("job", tt.Study("rail").Cap(1000))
	owner := s.Claim("job")
	owner.Submit("write", tt.Study("write"))
	judge := func(topic string, unlike ...string) task.Submit {
		r := tt.Study(topic).Request("judge", owner.Lease)
		r.Unlike = unlike
		return task.Submit{Request: r}
	}
	by := func(id, implementation string) task.Claim {
		t := s.Task(id)
		return task.Claim{Task: id, Worker: "w", Offer: &taskv1.Offer{
			Contract: t.Contract, ContractVersion: t.ContractVersion, Implementation: implementation, ImplementationVersion: "1",
		}}
	}
	const none = "of which no attempt here made a value"
	s.Refused(task.Invalid, none).Do(judge("judge", "job/write"))
	s.Refused(task.Invalid, none).Do(judge("judge", "elsewhere"))
	// Whoever failed at it, or left it to a child, wrote nothing.
	owner.Submit("begin", tt.Study("begin"))
	begun := s.Claim("job/begin")
	begun.Submit("again", tt.Study("again"))
	begun.HandOff("again")
	s.Claim("job/begin/again").Return(tt.Note("written"))
	s.Refused(task.Invalid, none).Do(judge("judge", "job/begin"))
	s.Do(by("job/write", "refused/one"))
	s.Do(task.Finish{Request: &taskv1.FinishRequest{
		Lease: &taskv1.Lease{Task: "job/write", Attempt: 1}, Result: &taskv1.FinishRequest_RetryBecause{RetryBecause: "no answer"},
	}})
	s.Advance(30 * time.Second)
	s.Claim("job/write").Return(tt.Note("written"))
	writer := s.Task("job/write").Attempts[1].Implementation

	s.Do(judge("judge", "job/write"))
	s.Do(judge("judge", "job/write"))
	s.Refused(task.Conflict, "asks for something else").Do(judge("judge"))
	s.Refused(task.Conflict, "needs another provider than job/write").Do(by("job/judge", writer))
	s.Refused(task.Conflict, "needs another provider than job/write").Do(by("job/judge", writer+"/another-model"))
	s.Do(by("job/judge", "refused/one"))
}
