//go:build integration

package develop_test

import (
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/publish"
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

func TestAnotherRequestTakesTheHeadDuringDeferral(t *testing.T) {
	o := worktest.Real(t, time.Minute, map[string]string{config.HumanContracts: decision.Approve.Name})
	const first = "change/next/approve"
	s := &team{good: "d1", question: asksOwner(passkeytest.New(t)), land: func(in *changev1.LandChangeRequest) (*changev1.Landing, error) {
		if in.Approved != first {
			t.Errorf("landing used %q, want the original deferral %q", in.Approved, first)
		}
		return &changev1.Landing{Reasons: []string{"the owner did not say yes"}}, nil
	}}
	w := o.Worker("planner", s.implementations()...).Start()
	asked := ask(t, o, &changev1.DevelopChangeRequest{Request: request()})
	o.Until("change/next", "handed off to the answer", func(task *taskv1.Task) bool {
		return task.State == taskv1.State_STATE_HANDED_OFF
	})
	// Hold Answered until the second request has the same key.
	w.Stop()
	w.Wait()
	q := &decisionv1.ApproveRequest{}
	if err := o.Answer(first, decision.Approve.Version, func(waiting *taskv1.Task) proto.Message {
		if err := waiting.CompleteInput.UnmarshalTo(q); err != nil {
			t.Fatal(err)
		}
		return &decisionv1.Approval{Response: &decisionv1.Response{Defer: true}}
	}); err != nil {
		t.Fatal(err)
	}
	q.Subject.Request = "other"
	passkeytest.AskForHead(t, o.Tasks, "other", q)
	o.Worker("resume", s.implementations()...).Start()
	got, err := worktest.Await(o, asked)
	if err != nil || got.GetPullRequest().GetHead().GetRepository().GetCommit() != full("d1") ||
		got.GetLanding().GetCommit() != "" || len(got.GetLanding().GetReasons()) == 0 || s.lands.Load() != 1 {
		t.Fatalf("the deferred request lost its checked pull request: %v, %v", got, err)
	}
	if pending := o.Task("other/approve"); pending.State != taskv1.State_STATE_READY {
		t.Fatalf("the other request's question was consumed: %v", pending)
	}
}

func TestAnAttemptThatStartsOverAsksOnceTheOtherQuestionIsClosed(t *testing.T) {
	o := worktest.Real(t, time.Minute, map[string]string{config.HumanContracts: decision.Approve.Name})
	key := passkeytest.New(t)
	s := &team{good: "d1", question: asksOwner(key), land: func(in *changev1.LandChangeRequest) (*changev1.Landing, error) {
		if in.Approved == "" {
			return &changev1.Landing{Reasons: []string{"the owner has to approve it"}}, nil
		}
		return &changev1.Landing{Commit: in.PullRequest.Head.Repository.Commit}, nil
	}}
	other := proto.CloneOf(s.question)
	other.Repository, other.Head, other.Subject = "o/r", full("d1"), publish.Subject("other", patch("d1"))
	passkeytest.AskForHead(t, o.Tasks, "other", other)
	// Without anybody who lands, the first attempt gets no further than the pull request.
	all := s.implementations()
	w := o.Worker("first", all[:len(all)-1]...).Start()
	asked := ask(t, o, &changev1.DevelopChangeRequest{Request: request()})
	o.Until("change/next/land", "ready to land without an approval", func(task *taskv1.Task) bool {
		return task.State == taskv1.State_STATE_READY
	})
	w.Stop()
	w.Wait()
	o.Cancel("other")
	o.Worker("second", all...).Start()
	const question = "change/next/approve"
	o.Until(question, "asked after all", func(task *taskv1.Task) bool { return task.State == taskv1.State_STATE_READY })
	if err := o.Answer(question, decision.Approve.Version, func(waiting *taskv1.Task) proto.Message {
		q := &decisionv1.ApproveRequest{}
		if err := waiting.CompleteInput.UnmarshalTo(q); err != nil {
			t.Fatal(err)
		}
		return key.Yes(question, q)
	}); err != nil {
		t.Fatal(err)
	}
	if got, err := worktest.Await(o, asked); err != nil || got.GetLanding().GetCommit() != full("d1") {
		t.Fatalf("the change did not land on the owner's yes: %v, %v", got, err)
	}
}
