package worktest

import (
	"context"
	"errors"
	"sync"

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
)

// Fault stands between a worker and the scheduler. It may make the call, or
// not, and returns the error that the worker sees.
type Fault func(ctx context.Context, call func() error) error

// Faulty is a client whose calls can go wrong.
type Faulty struct {
	taskv1connect.TaskServiceClient

	mu     sync.Mutex
	faults map[string][]Fault
	calls  map[string]int
	alter  func(response any)
}

// Alter changes every response, as if the scheduler had sent something else.
func (f *Faulty) Alter(change func(response any)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.alter = change
}

// Next makes the next calls of a method go wrong, one for each fault. Later
// calls work again.
func (f *Faulty) Next(method string, faults ...Fault) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.faults == nil {
		f.faults = map[string][]Fault{}
	}
	f.faults[method] = append(f.faults[method], faults...)
}

// Repair forgets the faults that are still waiting for a method.
func (f *Faulty) Repair(method string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.faults, method)
}

// Calls returns how often a method has been called.
func (f *Faulty) Calls(method string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[method]
}

// Unavailable is a call that never reaches the scheduler.
func Unavailable(context.Context, func() error) error {
	return connect.NewError(connect.CodeUnavailable, errors.New("no server"))
}

// AnswerLost is a call that takes effect although the worker never hears so.
func AnswerLost(_ context.Context, call func() error) error {
	if err := call(); err != nil {
		return err
	}
	return connect.NewError(connect.CodeUnavailable, errors.New("connection lost"))
}

// Unanswered is a call to a server that accepts it and says nothing.
func Unanswered(ctx context.Context, _ func() error) error {
	<-ctx.Done()
	return connect.NewError(connect.CodeDeadlineExceeded, ctx.Err())
}

// TimedOut is a call whose HTTP client stopped waiting for the answer.
func TimedOut(context.Context, func() error) error {
	return connect.NewError(connect.CodeDeadlineExceeded, context.DeadlineExceeded)
}

// Refused is a call that the scheduler refuses with this code.
func Refused(code connect.Code) Fault {
	return func(context.Context, func() error) error { return connect.NewError(code, errors.New("no")) }
}

// Times repeats a fault.
func Times(n int, fault Fault) []Fault {
	faults := make([]Fault, n)
	for i := range faults {
		faults[i] = fault
	}
	return faults
}

func do[Q, S any](ctx context.Context, f *Faulty, method string, q *connect.Request[Q],
	call func(context.Context, *connect.Request[Q]) (*connect.Response[S], error),
) (*connect.Response[S], error) {
	f.mu.Lock()
	if f.calls == nil {
		f.calls = map[string]int{}
	}
	f.calls[method]++
	var fault Fault
	if waiting := f.faults[method]; len(waiting) > 0 {
		fault, f.faults[method] = waiting[0], waiting[1:]
	}
	alter := f.alter
	f.mu.Unlock()

	var response *connect.Response[S]
	ask := func() (err error) {
		response, err = call(ctx, q)
		return err
	}
	if fault == nil {
		fault = func(_ context.Context, call func() error) error { return call() }
	}
	if err := fault(ctx, ask); err != nil {
		return nil, err
	}
	if alter != nil {
		alter(response.Msg)
	}
	return response, nil
}

// Submit implements TaskServiceClient.
func (f *Faulty) Submit(ctx context.Context, q *connect.Request[taskv1.SubmitRequest]) (*connect.Response[taskv1.SubmitResponse], error) {
	return do(ctx, f, "Submit", q, f.TaskServiceClient.Submit)
}

// Get implements TaskServiceClient.
func (f *Faulty) Get(ctx context.Context, q *connect.Request[taskv1.GetRequest]) (*connect.Response[taskv1.GetResponse], error) {
	return do(ctx, f, "Get", q, f.TaskServiceClient.Get)
}

// Claim implements TaskServiceClient.
func (f *Faulty) Claim(ctx context.Context, q *connect.Request[taskv1.ClaimRequest]) (*connect.Response[taskv1.ClaimResponse], error) {
	return do(ctx, f, "Claim", q, f.TaskServiceClient.Claim)
}

// Renew implements TaskServiceClient.
func (f *Faulty) Renew(ctx context.Context, q *connect.Request[taskv1.RenewRequest]) (*connect.Response[taskv1.RenewResponse], error) {
	return do(ctx, f, "Renew", q, f.TaskServiceClient.Renew)
}

// Finish implements TaskServiceClient.
func (f *Faulty) Finish(ctx context.Context, q *connect.Request[taskv1.FinishRequest]) (*connect.Response[taskv1.FinishResponse], error) {
	return do(ctx, f, "Finish", q, f.TaskServiceClient.Finish)
}

// ReportUsage implements TaskServiceClient.
func (f *Faulty) ReportUsage(ctx context.Context, q *connect.Request[taskv1.ReportUsageRequest]) (*connect.Response[taskv1.ReportUsageResponse], error) {
	return do(ctx, f, "ReportUsage", q, f.TaskServiceClient.ReportUsage)
}

// List implements TaskServiceClient.
func (f *Faulty) List(ctx context.Context, q *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	return do(ctx, f, "List", q, f.TaskServiceClient.List)
}
