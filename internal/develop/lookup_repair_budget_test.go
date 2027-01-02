package develop_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/durationpb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/task"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

func TestARepairAfterALookupWaitsForACheaperWriter(t *testing.T) {
	t.Parallel()
	hub := githubtest.New(t, map[string]string{"docs/old.md": "old\n", "docs/page.js": "old script\n"})
	req := namedRequest(hub.Base)
	req.Repository.Name = githubtest.Name
	synctest.Test(t, func(t *testing.T) {
		o := worktest.Simulated(t, time.Hour)
		s := &lookupBudgetTree{tree: task.NewTree(), env: task.Env{
			Now: time.Now(), DatePrices: true, Lease: time.Hour, MonthlyBudget: 60,
			Human:    func(string) bool { return false },
			FindView: func(string, *anypb.Any) *task.View { return nil },
		}}
		o.Tasks.TaskServiceClient = s
		a := &asker{need: `["docs/page.js"]`}
		writer := develop.Writer{Answerer: a, LocalRepositories: hub.Repositories}
		steps := append(develop.Implementations(develop.Lessons{}), writer.Implementations()...)
		o.Worker("w", append(steps,
			work.Implement(publish.PublishChange, "fake", "1", func(_ context.Context, _ *work.Task, in *changev1.PublishChangeRequest) (work.Result[*changev1.Head], error) {
				base := in.Patch.Request.Repository
				return work.Return(&changev1.Head{Repository: &changev1.Repository{Name: base.Name, Commit: full("d1")}, Base: base.Commit})
			}),
			work.Implement(publish.CheckChange, "fake", "1", func(_ context.Context, _ *work.Task, in *changev1.CheckChangeRequest) (work.Result[*changev1.Checked], error) {
				return work.Return(&changev1.Checked{Head: in.Head, Result: failed, Log: "broken d1"})
			}))...).Start()
		h, err := work.Submit(t.Context(), work.Client{Tasks: o.Tasks, CapMicrodollars: 60}, "change", develop.DevelopChange,
			&changev1.DevelopChangeRequest{Request: req, MaxRounds: 2})
		if err != nil {
			t.Fatal(err)
		}

		repair := o.Until(h.ID+"/next/round/fix", "refused for its price", func(r *taskv1.Task) bool { return r.UnaffordableSince != nil })
		const source = `"docs/page.js":"old script\n"`
		if len(a.questions) != 2 || strings.Contains(a.questions[0], source) || !strings.Contains(a.questions[1], source) {
			t.Fatal("only the follow-up question should contain the requested source")
		}
		write := h.ID + "/write"
		for _, attempt := range []*taskv1.Attempt{
			o.ExpectAttempts(write, taskv1.AttemptState_ATTEMPT_STATE_HANDED_OFF)[0],
			o.ExpectAttempts(write+"/again", taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED)[0],
		} {
			if attempt.Usage.GetMicrodollars() != 25 {
				t.Fatalf("lookup or follow-up reported %v, want 25", attempt.Usage)
			}
		}
		fix := &changev1.FixChangeRequest{}
		if err := repair.CompleteInput.UnmarshalTo(fix); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(fix.GetPatch().GetDiff(), "+new script\n") || fix.GetChecked().GetResult() != failed ||
			fix.GetChecked().GetHead().GetBase() != hub.Base || fix.GetChecked().GetHead().GetRepository().GetCommit() != full("d1") {
			t.Fatalf("repair did not receive the lookup patch and its failed check: %v", fix)
		}

		s.checkRepairWait(t, repair.Id)
		ended := o.Ended(repair.Id)
		if ended.State != taskv1.State_STATE_FAILED || ended.Outcome.GetFailure().GetReason() != taskv1.Reason_REASON_BUDGET_EXHAUSTED || len(ended.Attempts) != 0 {
			t.Fatalf("repair should have exhausted its budget without starting: %v", ended)
		}
		root := o.Ended(h.ID)
		why := root.Outcome.GetFailure().GetExplanation()
		if root.State != taskv1.State_STATE_FAILED || !strings.Contains(why, "left of the cap") || strings.Contains(why, "round limit") {
			t.Errorf("request ended in %s for %q, want the cap failure", root.State, why)
		}
	})
}

// The simulated office doesn't date a refused price or run GiveUp. Serve the
// worker's calls from one tree so GiveUp can act on the very repair it submitted.
type lookupBudgetTree struct {
	taskv1connect.TaskServiceClient
	mu      sync.Mutex
	tree    *task.Tree
	env     task.Env
	refused task.Claim
}

func (s *lookupBudgetTree) checkRepairWait(t *testing.T, id string) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.tree.Task(id)
	if s.tree.Left() != 10 || s.refused.Task != id || r.UnaffordableMicrodollars != 25 {
		t.Fatalf("%d left, refused %s at %d", s.tree.Left(), s.refused.Task, r.UnaffordableMicrodollars)
	}
	deadline := r.UnaffordableSince.AsTime().Add(15 * time.Minute)
	giveUp := task.GiveUp{Task: id}
	s.env.Now = deadline.Add(-time.Nanosecond)
	_, err := task.Apply(s.tree, giveUp, s.env)
	var refusal *task.Refusal
	if !errors.As(err, &refusal) || refusal.Kind != task.Conflict || r.State != taskv1.State_STATE_READY || task.Final(s.tree.Task(task.Root(id)).State) {
		t.Fatalf("before the deadline GiveUp returned %v; repair is %v", err, r)
	}
	cheap := proto.CloneOf(s.refused.Offer)
	cheap.MaxMicrodollars = 10
	if err := s.tree.Claimable(r, cheap, s.env.Now); err != nil {
		t.Fatalf("a cheaper writer could not take the repair: %v", err)
	}
	s.env.Now = deadline.Add(time.Nanosecond)
	if _, err := task.Apply(s.tree, s.refused, s.env); !errors.Is(err, task.ErrUnaffordable) {
		t.Fatalf("repeated offer returned %v, want a price refusal", err)
	}
	if _, err := task.Apply(s.tree, giveUp, s.env); err != nil {
		t.Fatalf("after the deadline: %v", err)
	}
}

func (s *lookupBudgetTree) record(id string, cmd task.Command) (*taskv1.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := task.Apply(s.tree, cmd, s.env); err != nil {
		return nil, err
	}
	if r := s.tree.Task(id); r != nil {
		return proto.CloneOf(r), nil
	}
	return nil, connect.NewError(connect.CodeNotFound, errors.New(id))
}

func (s *lookupBudgetTree) Submit(_ context.Context, q *connect.Request[taskv1.SubmitRequest]) (*connect.Response[taskv1.SubmitResponse], error) {
	cmd := task.Submit{Request: q.Msg}
	r, err := s.record(cmd.ID(), cmd)
	return connect.NewResponse(&taskv1.SubmitResponse{Task: r}), err
}

func (s *lookupBudgetTree) Get(_ context.Context, q *connect.Request[taskv1.GetRequest]) (*connect.Response[taskv1.GetResponse], error) {
	r, err := s.record(q.Msg.Id, task.Expire{})
	return connect.NewResponse(&taskv1.GetResponse{Task: r}), err
}

func (s *lookupBudgetTree) Claim(_ context.Context, q *connect.Request[taskv1.ClaimRequest]) (*connect.Response[taskv1.ClaimResponse], error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.tree.Tasks() {
		if r.State != taskv1.State_STATE_READY {
			continue
		}
		for _, offer := range q.Msg.Offers {
			if offer.Contract != r.Contract {
				continue
			}
			cmd := task.Claim{Task: r.Id, Worker: q.Msg.Worker, Offer: offer}
			if _, err := task.Apply(s.tree, cmd, s.env); errors.Is(err, task.ErrUnaffordable) {
				s.refused = cmd
				continue
			} else if err != nil {
				return nil, err
			}
			return connect.NewResponse(&taskv1.ClaimResponse{Task: proto.CloneOf(r), LeaseDuration: durationpb.New(s.env.Lease),
				Lease: &taskv1.Lease{Task: r.Id, Attempt: int32(len(r.Attempts))}}), nil
		}
	}
	return connect.NewResponse(&taskv1.ClaimResponse{}), nil
}

func (s *lookupBudgetTree) Finish(_ context.Context, q *connect.Request[taskv1.FinishRequest]) (*connect.Response[taskv1.FinishResponse], error) {
	r, err := s.record(q.Msg.Lease.Task, task.Finish{Request: q.Msg})
	return connect.NewResponse(&taskv1.FinishResponse{Task: r}), err
}

func (s *lookupBudgetTree) ReportUsage(_ context.Context, q *connect.Request[taskv1.ReportUsageRequest]) (*connect.Response[taskv1.ReportUsageResponse], error) {
	_, err := s.record(q.Msg.Lease.Task, task.ReportUsage{Lease: q.Msg.Lease, Usage: q.Msg.Usage})
	return connect.NewResponse(&taskv1.ReportUsageResponse{}), err
}
