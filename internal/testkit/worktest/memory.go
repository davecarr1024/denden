package worktest

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/durationpb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/task"
)

// memory is a scheduler with the real rules, but no database or network. It
// reuses no views.
type memory struct {
	taskv1connect.TaskServiceClient // Any other method fails.

	lease time.Duration
	// human are the contracts that a person fulfils.
	human []string

	mu    sync.Mutex
	trees map[string]*task.Tree
}

var codes = map[task.Kind]connect.Code{
	task.Invalid:   connect.CodeInvalidArgument,
	task.NotFound:  connect.CodeNotFound,
	task.Conflict:  connect.CodeFailedPrecondition,
	task.Elsewhere: connect.CodeAborted,
}

// apply runs a command and returns a copy of one task, as a server would.
func (m *memory) apply(ctx context.Context, id string, command task.Command) (*taskv1.Task, error) {
	if err := ctx.Err(); err != nil {
		return nil, connect.NewError(connect.CodeCanceled, err)
	}
	root := task.Root(id)
	if m.trees[root] == nil {
		m.trees[root] = task.NewTree()
	}
	_, err := task.Apply(m.trees[root], command, m.env())
	var refusal *task.Refusal
	if errors.As(err, &refusal) {
		return nil, connect.NewError(codes[refusal.Kind], refusal)
	}
	if found := m.trees[root].Task(id); found != nil {
		return proto.CloneOf(found), nil
	}
	return nil, connect.NewError(connect.CodeNotFound, errors.New(id))
}

// env is what a command needs to know besides its tree.
func (m *memory) env() task.Env {
	return task.Env{
		Now: time.Now(), Lease: m.lease, MonthlyBudget: math.MaxInt64,
		Human:    func(name string) bool { return slices.Contains(m.human, name) },
		FindView: func(string, *anypb.Any) *task.View { return nil },
	}
}

// received returns a request as it arrives. Like the real client, it fails if
// the request cannot be encoded.
func received[Q proto.Message](q Q) (Q, error) {
	if _, err := proto.Marshal(q); err != nil {
		return q, connect.NewError(connect.CodeInternal, err)
	}
	return proto.CloneOf(q), nil
}

func (m *memory) Submit(ctx context.Context, q *connect.Request[taskv1.SubmitRequest]) (*connect.Response[taskv1.SubmitResponse], error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	request, err := received(q.Msg)
	if err != nil {
		return nil, err
	}
	command := task.Submit{Request: request}
	stored, err := m.apply(ctx, command.ID(), command)
	return connect.NewResponse(&taskv1.SubmitResponse{Task: stored}), err
}

func (m *memory) Get(ctx context.Context, q *connect.Request[taskv1.GetRequest]) (*connect.Response[taskv1.GetResponse], error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	stored, err := m.apply(ctx, q.Msg.Id, task.Expire{})
	return connect.NewResponse(&taskv1.GetResponse{Task: stored}), err
}

func (m *memory) Cancel(ctx context.Context, q *connect.Request[taskv1.CancelRequest]) (*connect.Response[taskv1.CancelResponse], error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	stored, err := m.apply(ctx, q.Msg.Id, task.Cancel{Task: q.Msg.Id, Reason: q.Msg.Reason})
	return connect.NewResponse(&taskv1.CancelResponse{Task: stored}), err
}

func (m *memory) Answer(ctx context.Context, q *connect.Request[taskv1.AnswerRequest]) (*connect.Response[taskv1.AnswerResponse], error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	stored, err := m.apply(ctx, q.Msg.Id, task.Answer{Task: q.Msg.Id, By: q.Msg.By, ContractVersion: q.Msg.ContractVersion, Value: q.Msg.Value})
	return connect.NewResponse(&taskv1.AnswerResponse{Task: stored}), err
}

func (m *memory) Claim(ctx context.Context, q *connect.Request[taskv1.ClaimRequest]) (*connect.Response[taskv1.ClaimResponse], error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	// A claim that was given up must change nothing.
	if err := ctx.Err(); err != nil {
		return nil, connect.NewError(connect.CodeCanceled, err)
	}
	var waiting []*taskv1.Task
	for _, tree := range m.trees {
		// Leases that have run out, so that their tasks are waiting again.
		if _, err := task.Apply(tree, task.Expire{}, m.env()); err != nil {
			return nil, err
		}
		// Only these can be claimed. Trying every other task too took most of the
		// time of the tests that simulate.
		for _, found := range tree.Tasks() {
			if found.State == taskv1.State_STATE_READY {
				waiting = append(waiting, found)
			}
		}
	}
	slices.SortFunc(waiting, func(a, b *taskv1.Task) int {
		if order := a.SubmittedAt.AsTime().Compare(b.SubmittedAt.AsTime()); order != 0 {
			return order
		}
		return strings.Compare(a.Id, b.Id)
	})
	for _, candidate := range waiting {
		for _, offer := range q.Msg.Offers {
			if offer.Contract != candidate.Contract {
				continue
			}
			claimed, err := m.apply(ctx, candidate.Id, task.Claim{Task: candidate.Id, Worker: q.Msg.Worker, Offer: offer})
			if err == nil {
				return connect.NewResponse(&taskv1.ClaimResponse{
					Task: claimed, LeaseDuration: durationpb.New(m.lease),
					Lease: &taskv1.Lease{Task: claimed.Id, Attempt: int32(len(claimed.Attempts))},
				}), nil
			}
		}
	}
	return connect.NewResponse(&taskv1.ClaimResponse{}), nil
}

func (m *memory) Renew(ctx context.Context, q *connect.Request[taskv1.RenewRequest]) (*connect.Response[taskv1.RenewResponse], error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, err := m.apply(ctx, q.Msg.Lease.Task, task.Renew{Lease: q.Msg.Lease})
	return connect.NewResponse(&taskv1.RenewResponse{LeaseDuration: durationpb.New(m.lease)}), err
}

func (m *memory) Finish(ctx context.Context, q *connect.Request[taskv1.FinishRequest]) (*connect.Response[taskv1.FinishResponse], error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	request, err := received(q.Msg)
	if err != nil {
		return nil, err
	}
	stored, err := m.apply(ctx, q.Msg.Lease.Task, task.Finish{Request: request})
	return connect.NewResponse(&taskv1.FinishResponse{Task: stored}), err
}

func (m *memory) ReportUsage(ctx context.Context, q *connect.Request[taskv1.ReportUsageRequest]) (*connect.Response[taskv1.ReportUsageResponse], error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, err := m.apply(ctx, q.Msg.Lease.Task, task.ReportUsage{Lease: q.Msg.Lease, Usage: q.Msg.Usage})
	return connect.NewResponse(&taskv1.ReportUsageResponse{}), err
}
