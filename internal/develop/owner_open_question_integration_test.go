//go:build integration

package develop_test

import (
	"testing"
	"time"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/testkit/passkeytest"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

func TestAnotherOpenApprovalLeavesCheckedChangeUnapproved(t *testing.T) {
	o := worktest.Real(t, 3*time.Second, map[string]string{config.HumanContracts: decision.Approve.Name})
	key := passkeytest.New(t)
	var landed *changev1.LandChangeRequest
	s := &team{
		good:     "d1",
		question: asksOwner(key),
		land: func(in *changev1.LandChangeRequest) (*changev1.Landing, error) {
			landed = in
			if in.Approved == "" {
				return nil, &work.Failure{Reason: taskv1.Reason_REASON_NOT_PERMITTED, Explanation: "owner approval required"}
			}
			return &changev1.Landing{Commit: in.PullRequest.Head.Repository.Commit}, nil
		},
	}
	o.Worker("w", s.implementations()...).Start()

	ask(t, o, &changev1.DevelopChangeRequest{Request: request()})
	firstID := "change/next/approve"
	o.Until(firstID, "the other request's question", func(task *taskv1.Task) bool {
		return task.State == taskv1.State_STATE_READY
	})
	second, err := work.Submit(t.Context(), work.Client{Tasks: o.Tasks, CapMicrodollars: 1_000_000}, "other",
		develop.DevelopChange, &changev1.DevelopChangeRequest{Request: request()})
	if err != nil {
		t.Fatal(err)
	}
	got, err := worktest.Await(o, second)
	if err != nil {
		t.Fatal(err)
	}
	if got.Checked.GetResult() != passed || got.GetPullRequest() == nil || got.Landing.GetCommit() != "" || len(got.Landing.GetReasons()) == 0 {
		t.Fatalf("the conflict did not leave a checked pull request without landing: %v", got)
	}
	if landed == nil || landed.Approved != "" {
		t.Fatalf("land used an approval from another request: %v", landed)
	}
	if pending := o.Task(firstID); pending.State != taskv1.State_STATE_READY {
		t.Fatalf("the first request's question was consumed: %v", pending)
	}
}
