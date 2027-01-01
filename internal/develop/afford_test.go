package develop_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
	"github.com/davecarr1024/denden/internal/testkit/passkeytest"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

// listingTasks adds to the simulated scheduler a List of what was submitted to it.
type listingTasks struct {
	taskv1connect.TaskServiceClient
	mu  sync.Mutex
	ids []string
	// lose names a task whose next result is lost. From then on the list shows
	// more money, as after a late report of a cost.
	lose string
	lost bool
}

func (l *listingTasks) Finish(ctx context.Context, q *connect.Request[taskv1.FinishRequest]) (*connect.Response[taskv1.FinishResponse], error) {
	l.mu.Lock()
	lose := l.lose != "" && q.Msg.Lease.GetTask() == l.lose
	if lose {
		l.lose, l.lost = "", true
	}
	l.mu.Unlock()
	if lose {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("lost"))
	}
	return l.TaskServiceClient.Finish(ctx, q)
}

func (l *listingTasks) Submit(ctx context.Context, q *connect.Request[taskv1.SubmitRequest]) (*connect.Response[taskv1.SubmitResponse], error) {
	response, err := l.TaskServiceClient.Submit(ctx, q)
	if err == nil {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.ids = append(l.ids, response.Msg.Task.Id)
	}
	return response, err
}

func (l *listingTasks) List(ctx context.Context, q *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	all := &taskv1.ListResponse{}
	seen := map[string]bool{}
	for _, id := range l.ids {
		if root, _, _ := strings.Cut(id, "/"); root != q.Msg.Root || seen[id] {
			continue
		}
		seen[id] = true
		got, err := l.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: id}))
		if err != nil {
			return nil, err
		}
		if l.lost && id == q.Msg.Root {
			got.Msg.Task.CapMicrodollars += 10 * paidPrice
		}
		all.Tasks = append(all.Tasks, got.Msg.Task)
	}
	return connect.NewResponse(all), nil
}

// paidPrice is what an attempt to write or fix costs in these tests.
const paidPrice = 25

// paying is a team whose writer and fixer cost money, and say so.
func paying(s *team) []work.Implementation {
	return append(unwritten(s),
		paidWriter(0),
		work.Implement(develop.FixChange, "paid", "1", func(ctx context.Context, t *work.Task, in *changev1.FixChangeRequest) (work.Result[*changev1.Patch], error) {
			s.fixes.Add(1)
			next := patch("d2")
			next.Request = in.Patch.Request
			result, err := work.Return(next)
			return result, errors.Join(err, spend(ctx, t))
		}).Costing(paidPrice))
}

func spend(ctx context.Context, t *work.Task) error {
	return t.ReportUsage(ctx, &taskv1.Usage{Microdollars: paidPrice})
}

// paidWriter writes d1, after as many attempts as given broke without saying what
// they cost.
func paidWriter(broken int32) work.Implementation {
	var attempts atomic.Int32
	return work.Implement(develop.WriteChange, "paid", "1", func(ctx context.Context, t *work.Task, in *changev1.WriteChangeRequest) (work.Result[*changev1.Patch], error) {
		if attempts.Add(1) <= broken {
			return work.Result[*changev1.Patch]{}, errors.New("the writer broke")
		}
		first := patch("d1")
		first.Request = in.Request
		result, err := work.Return(first)
		return result, errors.Join(err, spend(ctx, t))
	}).Costing(paidPrice)
}

// unwritten is a team without its writer and fixer, which follow the three plans.
func unwritten(s *team) []work.Implementation {
	all := s.implementations()
	return append(all[:3:3], all[5:]...)
}

func askCapped(t *testing.T, o *worktest.Office, limit int64, in *changev1.DevelopChangeRequest) work.Handle[*changev1.Developed] {
	t.Helper()
	h, err := work.Submit(t.Context(), work.Client{Tasks: o.Tasks, CapMicrodollars: limit}, "change", develop.DevelopChange, in)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func listed(o *worktest.Office) *listingTasks {
	l := &listingTasks{TaskServiceClient: o.Tasks.TaskServiceClient}
	o.Tasks.TaskServiceClient = l
	return l
}

func notSubmitted(t *testing.T, o *worktest.Office, id string) {
	t.Helper()
	_, err := o.Tasks.TaskServiceClient.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: id}))
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("%s was submitted: %v", id, err)
	}
}

// lookingWriter asks for the page before it writes it.
type lookingWriter struct{}

func (lookingWriter) Name() string           { return "scripted" }
func (lookingWriter) MaxMicrodollars() int64 { return paidPrice }
func (lookingWriter) Ask(_ context.Context, question, _ string) (model.Answer, error) {
	answer := `{"title":"No edit","explanation":"I need the page.","edits":null,"need":["docs/page.js"]}`
	if strings.Contains(question, `"docs/page.js":"old\n"`) {
		answer = `{"title":"Say more","explanation":"Because.","edits":[{"path":"docs/page.js","contents":"d1\n"}],"need":null}`
	}
	return model.Answer{Output: json.RawMessage(answer), Usage: &taskv1.Usage{Microdollars: paidPrice}}, nil
}

func TestNoRepairIsStartedAfterALookUpThatLeftTooLittle(t *testing.T) {
	t.Parallel()
	hub := githubtest.New(t, map[string]string{"docs/old.md": "old\n", "docs/page.js": "old\n"})
	req := namedRequest(hub.Base)
	req.Repository.Name = githubtest.Name
	o := worktest.Simulated(t, 30*time.Second)
	listed(o)
	w := develop.Writer{Answerer: lookingWriter{}, LocalRepositories: hub.Repositories}
	o.Worker("w", append(unwritten(&team{}), w.Implementations()...)...).Start()

	// Two writes fit, and then ten are left.
	_, err := worktest.Await(o, askCapped(t, o, 2*paidPrice+10, &changev1.DevelopChangeRequest{Request: req}))

	var failure *work.Failure
	if !errors.As(err, &failure) || failure.Reason != taskv1.Reason_REASON_BUDGET_EXHAUSTED || !strings.Contains(failure.Explanation, "left of the cap") {
		t.Errorf("it ended with %v, want the cap as the reason", err)
	}
	if again := o.Task("change/write/again"); again.State != taskv1.State_STATE_SUCCEEDED {
		t.Errorf("the second write is %v", again)
	}
	notSubmitted(t, o, "change/next/round")
}

// blockingFirst finds something that blocks in the first head only.
func blockingFirst(diff string) ([]*reviewv1.Finding, error) {
	if diff != "d1" {
		return nil, nil
	}
	return []*reviewv1.Finding{finding(reviewv1.Rank_RANK_BLOCKING, "wrong")}, nil
}

func TestAFindingStartsARepairOnlyIfTheCapCoversIt(t *testing.T) {
	for name, test := range map[string]struct {
		limit  int64
		rounds int32
	}{
		"too little is left": {limit: 2*paidPrice - 1, rounds: 1},
		"just enough is":     {limit: 2 * paidPrice, rounds: 2},
	} {
		t.Run(name, func(t *testing.T) {
			simulate(t, func(t *testing.T, o *worktest.Office) {
				listed(o)
				s := &team{good: "d1 d2", review: blockingFirst}
				o.Worker("w", paying(s)...).Start()
				got, err := worktest.Await(o, askCapped(t, o, test.limit, &changev1.DevelopChangeRequest{Request: request()}))
				if err != nil {
					t.Fatal(err)
				}
				if got.Rounds != test.rounds || got.GetPullRequest() == nil || s.fixes.Load() != test.rounds-1 || got.RepairFailed != "" {
					t.Errorf("it ended with %v after %d fixes, want an open head after %d rounds", got, s.fixes.Load(), test.rounds)
				}
				if test.rounds == 1 {
					notSubmitted(t, o, "change/next/round")
				}
			})
		})
	}
}

func TestARepairThatWasSkippedIsNotStartedByTheNextAttempt(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		// The first attempt is lost after it has opened the head, and then the cap
		// would cover the round.
		listed(o).lose = "change/next"
		s := &team{good: "d1", review: blockingFirst}
		o.Worker("w", paying(s)...).Start()
		got, err := worktest.Await(o, askCapped(t, o, paidPrice, &changev1.DevelopChangeRequest{Request: request()}))
		if err != nil {
			t.Fatal(err)
		}
		if got.Rounds != 1 || got.GetPullRequest() == nil || s.fixes.Load() != 0 {
			t.Errorf("it ended with %v after %d fixes, want the first head open", got, s.fixes.Load())
		}
		if attempts := o.Task("change/next").Attempts; len(attempts) < 2 {
			t.Errorf("the step was handled in %v, want a second attempt", attempts)
		}
		notSubmitted(t, o, "change/next/round")
	})
}

func TestAnAttemptThatEndedWithoutAPriceKeepsWhatWasSetAside(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		listed(o)
		s := &team{good: "d1 d2", review: blockingFirst}
		all := paying(s)
		all[len(all)-2] = paidWriter(1)
		o.Worker("w", all...).Start()
		got, err := worktest.Await(o, askCapped(t, o, 3*paidPrice-1, &changev1.DevelopChangeRequest{Request: request()}))
		if err != nil {
			t.Fatal(err)
		}
		if got.Rounds != 1 || got.GetPullRequest() == nil {
			t.Errorf("it ended with %v, want an open head after one round", got)
		}
		notSubmitted(t, o, "change/next/round")
	})
}

func TestAConflictAfterARepairThatSpentTheRestIsNotKept(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		listed(o)
		s := &team{good: "d1", review: func(string) ([]*reviewv1.Finding, error) {
			return []*reviewv1.Finding{finding(reviewv1.Rank_RANK_SHOULD_FIX, "unclear")}, nil
		}}
		// Main stands still until the repair was tried, and then does not fit.
		s.newer = func(old *changev1.Patch) (*changev1.Patch, error) {
			if s.fixes.Load() == 0 {
				return old, nil
			}
			return nil, &work.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "the same lines"}
		}
		all := paying(s)
		all[len(all)-1] = work.Implement(develop.FixChange, "paid", "1", func(ctx context.Context, t *work.Task, _ *changev1.FixChangeRequest) (work.Result[*changev1.Patch], error) {
			s.fixes.Add(1)
			refused := &work.Failure{Reason: taskv1.Reason_REASON_NOT_PERMITTED, Explanation: "refused"}
			return work.Result[*changev1.Patch]{}, errors.Join(spend(ctx, t), refused)
		}).Costing(paidPrice)
		o.Worker("w", all...).Start()
		got, err := worktest.Await(o, askCapped(t, o, 2*paidPrice, &changev1.DevelopChangeRequest{Request: request()}))
		if err != nil {
			t.Fatal(err)
		}
		if got.GetPullRequest() == nil || s.fixes.Load() != 1 {
			t.Errorf("it ended with %v after %d fixes, want the first head open", got, s.fixes.Load())
		}
		notSubmitted(t, o, "change/next/update-reviewed-conflict")
	})
}

// A refused read breaks the attempt. While the server is away the task waits
// instead, and does not keep the attempt running.
func TestAStepThatCannotListWhatWasSpentIsAttemptedAgain(t *testing.T) {
	for name, test := range map[string]struct {
		fault worktest.Fault
		ended taskv1.AttemptState
	}{
		"refused":     {worktest.Refused(connect.CodeInvalidArgument), taskv1.AttemptState_ATTEMPT_STATE_FAILED},
		"server away": {worktest.Unavailable, taskv1.AttemptState_ATTEMPT_STATE_POSTPONED},
	} {
		t.Run(name, func(t *testing.T) {
			simulate(t, func(t *testing.T, o *worktest.Office) {
				listed(o)
				o.Tasks.Next("List", test.fault)
				s := &team{good: "d1", review: blockingFirst}
				o.Worker("w", paying(s)...).Start()
				got, err := worktest.Await(o, askCapped(t, o, paidPrice, &changev1.DevelopChangeRequest{Request: request()}))
				if err != nil {
					t.Fatal(err)
				}
				ended := func(a *taskv1.Attempt) bool { return a.State == test.ended }
				if got.Rounds != 1 || got.GetPullRequest() == nil || !slices.ContainsFunc(o.Task("change/next").Attempts, ended) {
					t.Errorf("it ended with %v, want an open head and an attempt that ended as %v", got, test.ended)
				}
			})
		})
	}
}

func TestARepairThatTheOwnerAsksForIsNotStartedWithoutTheMoney(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		// The first attempt is lost after it has submitted what follows. The next one
		// must not start the round after all.
		listed(o).lose = "change/next/answered"
		s := &team{good: "d1", question: asksOwner(passkeytest.New(t))}
		o.Worker("w", paying(s)...).Start()
		asked := askCapped(t, o, paidPrice, &changev1.DevelopChangeRequest{Request: request()})
		if err := o.Answer("change/next/approve", decision.Approve.Version, func(*taskv1.Task) proto.Message {
			return &decisionv1.Approval{Response: &decisionv1.Response{Text: "Shorter."}}
		}); err != nil {
			t.Fatal(err)
		}
		got, err := worktest.Await(o, asked)
		if err != nil {
			t.Fatal(err)
		}
		if got.GetPullRequest() == nil || s.fixes.Load() != 0 || !strings.Contains(got.RepairFailed, "left of the cap") {
			t.Errorf("it ended with %v after %d fixes, want an open head that says why", got, s.fixes.Load())
		}
		if attempts := o.Task("change/next/answered").Attempts; len(attempts) < 2 {
			t.Errorf("the answer was handled in %v, want a second attempt", attempts)
		}
		notSubmitted(t, o, "change/next/answered/round")
	})
}

// A step that the version before attempted may have submitted its round, and one
// that this version attempted has decided once it has.
func TestAStepThatMayHaveSubmittedItsRoundSubmitsIt(t *testing.T) {
	for name, version := range map[string]string{"by the version before": "v17", "by this version": "v18"} {
		t.Run(name, func(t *testing.T) {
			simulate(t, func(t *testing.T, o *worktest.Office) {
				listed(o)
				s := &team{}
				all := paying(s)
				attempted := make(chan struct{}, 1)
				// The second of the plans is NextStep.
				others := slices.Concat(all[:1], all[2:])
				before := o.Worker("before", append(others, work.Implement(develop.NextStep, "plan", version,
					func(ctx context.Context, t *work.Task, in *changev1.NextStepRequest) (work.Result[*changev1.Developed], error) {
						var none work.Result[*changev1.Developed]
						if version == "v18" {
							p := work.NewPlan(ctx, t)
							work.Step(p, "round", develop.DevelopChange, &changev1.DevelopChangeRequest{
								Request: in.Develop.Request, MaxRounds: in.Develop.MaxRounds, FinishedRounds: 1,
								LastPatch: in.Patch, LastChecked: in.Checked,
							})
							if p.Err != nil {
								return none, p.Err
							}
						}
						attempted <- struct{}{}
						return none, &work.Postponement{Delay: time.Second, WaitingFor: "the upgrade"}
					}))...).Start()
				// Only one write can be paid.
				askCapped(t, o, paidPrice, &changev1.DevelopChangeRequest{Request: request()})
				<-attempted
				before.Stop()
				before.Wait()

				o.Worker("after", paying(s)...).Start()
				o.Until("change/next", "handed off to its round", func(task *taskv1.Task) bool {
					return task.HandedOffTo == "change/next/round"
				})
			})
		})
	}
}
