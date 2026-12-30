package task_test

import (
	"testing"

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
	by := func(implementation string) task.Claim {
		t := s.Task("job/judge")
		return task.Claim{Task: t.Id, Worker: "w", Offer: &taskv1.Offer{
			Contract: t.Contract, ContractVersion: t.ContractVersion, Implementation: implementation, ImplementationVersion: "1",
		}}
	}
	s.Refused(task.Invalid, "which has not ended here").Do(judge("judge", "job/write"))
	s.Refused(task.Invalid, "which has not ended here").Do(judge("judge", "elsewhere"))
	s.Claim("job/write").Return(tt.Note("written"))
	writer := s.Task("job/write").Attempts[0].Implementation

	s.Do(judge("judge", "job/write"))
	s.Do(judge("judge", "job/write"))
	s.Refused(task.Conflict, "asks for something else").Do(judge("judge"))
	s.Refused(task.Conflict, "needs another provider than job/write").Do(by(writer))
	s.Refused(task.Conflict, "needs another provider than job/write").Do(by(writer + "/another-model"))
	s.Do(by("another/" + writer))
}
