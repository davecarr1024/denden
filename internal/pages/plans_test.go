package pages

import (
	"testing"
	"time"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/show"
	"github.com/davecarr1024/denden/internal/task"
)

func TestTheTaskShowsPlanWaits(t *testing.T) {
	t.Parallel()
	job := &taskv1.Task{Id: "job", State: ready, NotBefore: at(5 * time.Minute), WaitingFor: "quota", Attempts: []*taskv1.Attempt{
		{Quota: "one", EndedAt: at(0), PlanRetryAt: at(30 * time.Minute)},
		{Quota: "two", EndedAt: at(0), PlanRetryAt: at(5 * time.Minute), Explanation: "plan full"},
	}}
	tree := task.NewTree(job)
	for minutes, want := range map[int]string{4: "plan wait", 5: untaken, 30: untaken} {
		got := signOf(tree, job, noon.Add(time.Duration(minutes)*time.Minute))
		if got.Words != want || want != untaken && (got.Why != show.State(job) || got.At != nil) {
			t.Errorf("after %d minutes got %+v, want %s", minutes, got, want)
		}
	}
}
