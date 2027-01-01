// Package work is how programs ask for tasks and fulfil them. It turns the
// scheduler's untyped messages into typed inputs, values, and handles.
package work

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/durationpb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/contract"
)

const (
	firstPoll = 20 * time.Millisecond
	slowPoll  = time.Second
)

// Handle names a task whose value will have the type Out.
type Handle[Out proto.Message] struct{ ID string }

// Submitter can ask for work: a Client for root tasks, or a running Task for
// its children.
type Submitter interface {
	// path is the ID of the running task, or nothing for a Client.
	path() string
	submit(ctx context.Context, request *taskv1.SubmitRequest) (*taskv1.Task, error)
	// await waits for a task to end. A running Task does not occupy its
	// worker meanwhile.
	await(ctx context.Context, id string) (*taskv1.Task, error)
}

// Binding fills a field of a child's input with the value of a sibling, whose
// ID is from.
type Binding struct {
	field, from string
	unlike      bool
}

// Unlike leaves a child to another provider than the one that did a task of the same work.
func Unlike(id string) Binding { return Binding{from: id, unlike: true} }

// Bind fills a field with the value that a handle will have. Several bindings
// may add to the same repeated field.
func Bind[Out proto.Message](field string, from Handle[Out]) Binding {
	return Binding{field: field, from: from.ID}
}

// Submit asks for a task. Asking again with the same key and the same request
// returns the same task, so an attempt that starts over finds its children.
func Submit[In, Out proto.Message](ctx context.Context, by Submitter, key string,
	c contract.Contract[In, Out], input In, bindings ...Binding,
) (Handle[Out], error) {
	packed, err := anypb.New(input)
	if err != nil {
		return Handle[Out]{}, fmt.Errorf("submit %s: encode input: %w", key, err)
	}
	request := &taskv1.SubmitRequest{Key: key, Contract: c.Name, ContractVersion: c.Version, Input: packed}
	for _, b := range bindings {
		if b.unlike {
			request.Unlike = append(request.Unlike, b.from)
			continue
		}
		sibling, err := childKey(by.path(), b.from)
		if err != nil {
			return Handle[Out]{}, fmt.Errorf("submit %s: fill %s: %w", key, b.field, err)
		}
		request.Bindings = append(request.Bindings, &taskv1.Binding{Field: b.field, From: sibling})
	}
	task, err := by.submit(ctx, request)
	if err != nil {
		return Handle[Out]{}, fmt.Errorf("submit %s: %w", key, err)
	}
	return Handle[Out]{ID: task.Id}, nil
}

// childKey returns the key of a child of owner. A handle can come from anywhere,
// and its key alone might name another task here.
func childKey(owner, id string) (string, error) {
	key, below := strings.CutPrefix(id, owner+"/")
	if owner == "" {
		key, below = id, true
	}
	if !below || strings.Contains(key, "/") {
		return "", fmt.Errorf("%q is not a child of %q", id, owner)
	}
	return key, nil
}

// Submitted returns the child of a running task with this key, if an earlier
// attempt submitted it. One of another contract is refused, and the error is a
// *Failure, because no other program changes that. One of a version that c does
// not take is refused too, because what it holds may not mean what c says. That
// error puts the task off and does not end it, so that during an upgrade a program
// that reads that version can still take it.
func Submitted[In, Out proto.Message](ctx context.Context, t *Task, key string,
	c contract.Contract[In, Out],
) (Handle[Out], bool, error) {
	if t.lease.Attempt < 2 { // There was no earlier one.
		return Handle[Out]{}, false, nil
	}
	id := t.ID + "/" + key
	response, err := t.worker.Tasks.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: id}))
	if connect.CodeOf(err) == connect.CodeNotFound {
		return Handle[Out]{}, false, nil
	}
	if err != nil {
		return Handle[Out]{}, false, fmt.Errorf("look up %s: %w", key, err)
	}
	if found := response.Msg.Task.GetContract(); found != c.Name {
		return Handle[Out]{}, false, &Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: fmt.Sprintf(
			"the earlier task %s under the key %s has the contract %s, and this program asks for %s",
			id, key, found, c.Name)}
	}
	if found := response.Msg.Task.GetContractVersion(); !c.Takes(found) {
		return Handle[Out]{}, false, &Postponement{Delay: time.Hour, WaitingFor: fmt.Sprintf(
			"a program that can read the earlier task, because the versions of %s differ: %s has version %d, and this program reads it as version %d",
			c.Name, id, found, c.Version)}
	}
	return Handle[Out]{ID: id}, true, nil
}

// Await waits for a task to end and returns its value. If the task failed or
// was cancelled, the error is a *Failure.
func Await[Out proto.Message](ctx context.Context, by Submitter, h Handle[Out]) (Out, error) {
	var none Out
	task, err := by.await(ctx, h.ID)
	if err != nil {
		return none, fmt.Errorf("await %s: %w", h.ID, err)
	}
	if failure := task.Outcome.GetFailure(); failure != nil {
		return none, &Failure{Reason: failure.Reason, Explanation: failure.Explanation, Task: task.Id}
	}
	message, err := task.Outcome.GetValue().UnmarshalNew()
	if err != nil {
		return none, fmt.Errorf("await %s: decode value: %w", h.ID, err)
	}
	value, ok := message.(Out)
	if !ok {
		return none, fmt.Errorf("await %s: the value is %T, not %T", h.ID, message, none)
	}
	return value, nil
}

// Failure is an error that ends a task. An implementation returns one if no
// other attempt could succeed. After any other error, the task is tried again.
type Failure struct {
	Reason      taskv1.Reason
	Explanation string
	// Task is the child that failed, if this came from Await.
	Task string
}

func (f *Failure) Error() string {
	if f.Task != "" {
		return fmt.Sprintf("%s failed: %s", f.Task, f.Explanation)
	}
	return f.Explanation
}

// Postponement is an error that makes a task wait although nothing is wrong
// with it. It does not count as a failed attempt.
type Postponement struct {
	Delay      time.Duration
	WaitingFor string
	// QuotaLimited requires a confirmed provider signal, never free text.
	QuotaLimited bool
	// Unavailable means this implementation lacks the material or capacity.
	Unavailable bool
	// Incompatible means the same material cannot fulfill the request.
	Incompatible bool
}

func (p *Postponement) Error() string {
	return fmt.Sprintf("waiting %s for %s", p.Delay, p.WaitingFor)
}

// Result is how an attempt fulfils its task: with a value or a handoff.
type Result[Out proto.Message] struct {
	value  Out
	handOf string // The ID of a child.
}

// Return fulfils a task with a value.
func Return[Out proto.Message](value Out) (Result[Out], error) {
	return Result[Out]{value: value}, nil
}

// HandOff makes the outcome of a child the outcome of this task. The attempt
// ends now, so nothing has to stay alive while the child waits or works. It
// takes the results of Submit, so that the two can be written as one.
func HandOff[Out proto.Message](child Handle[Out], err error) (Result[Out], error) {
	return Result[Out]{handOf: child.ID}, err
}

// finish describes the result of one task to the scheduler.
func (r Result[Out]) finish(id string) (*taskv1.FinishRequest, error) {
	if r.handOf != "" {
		key, err := childKey(id, r.handOf)
		if err != nil {
			return nil, fmt.Errorf("hand off: %w", err)
		}
		return &taskv1.FinishRequest{Result: &taskv1.FinishRequest_HandOffTo{HandOffTo: key}}, nil
	}
	if !r.value.ProtoReflect().IsValid() {
		return nil, errors.New("the implementation returned neither a value nor an error")
	}
	packed, err := anypb.New(r.value)
	if err != nil {
		return nil, fmt.Errorf("encode value: %w", err)
	}
	return &taskv1.FinishRequest{Result: &taskv1.FinishRequest_Value{Value: packed}}, nil
}

// finishError describes to the scheduler how an attempt failed. An error can
// hold any bytes, such as the output of a program, but a request only text.
func finishError(err error) *taskv1.FinishRequest {
	var postponement *Postponement
	if errors.As(err, &postponement) {
		return &taskv1.FinishRequest{Result: &taskv1.FinishRequest_Postpone{Postpone: &taskv1.Postponement{
			Delay: durationpb.New(postponement.Delay), WaitingFor: text(postponement.WaitingFor),
			QuotaLimited: postponement.QuotaLimited, Unavailable: postponement.Unavailable, Incompatible: postponement.Incompatible,
		}}}
	}
	var failure *Failure
	if !errors.As(err, &failure) {
		return &taskv1.FinishRequest{Result: &taskv1.FinishRequest_RetryBecause{RetryBecause: text(err.Error())}}
	}
	// A child's reason is passed on as it is, so that awaiting a child looks the
	// same to a caller as handing off to it. Two reasons are about the child
	// alone: this task was not cancelled, and has attempts left.
	reason := failure.Reason
	if failure.Task != "" && (reason == taskv1.Reason_REASON_CANCELLED || reason == taskv1.Reason_REASON_ATTEMPTS_EXHAUSTED) {
		reason = taskv1.Reason_REASON_DEPENDENCY_FAILED
	}
	return &taskv1.FinishRequest{Result: &taskv1.FinishRequest_Failure{Failure: &taskv1.Failure{
		Reason: reason, Explanation: text(failure.Explanation), Cause: failure.Task,
	}}}
}

func text(s string) string { return strings.ToValidUTF8(s, "\uFFFD") }

// Client asks for root tasks.
type Client struct {
	Tasks taskv1connect.TaskServiceClient
	// Cap is the most that each root task and its descendants may spend.
	CapMicrodollars int64
	// Origin is where the requests come from. It may be nil.
	Origin *taskv1.Origin
}

func (c Client) path() string { return "" }

func (c Client) submit(ctx context.Context, request *taskv1.SubmitRequest) (*taskv1.Task, error) {
	request.CapMicrodollars, request.Origin = c.CapMicrodollars, c.Origin
	response, err := c.Tasks.Submit(ctx, connect.NewRequest(request))
	if err != nil {
		return nil, err
	}
	return response.Msg.Task, nil
}

func (c Client) await(ctx context.Context, id string) (*taskv1.Task, error) {
	return poll(ctx, c.Tasks, id)
}

// poll asks about a task until it has ended. A server that cannot be reached
// is asked again, because awaited work can outlive a server.
func poll(ctx context.Context, tasks taskv1connect.TaskServiceClient, id string) (*taskv1.Task, error) {
	for wait := firstPoll; ; wait = min(2*wait, slowPoll) {
		response, err := tasks.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: id}))
		if err == nil && response.Msg.Task.GetOutcome() != nil {
			return response.Msg.Task, nil
		}
		if err != nil && !transient(err) {
			return nil, err
		}
		if err := sleep(ctx, wait); err != nil {
			return nil, err
		}
	}
}

// transient reports whether the same request may succeed later. A client that
// stops waiting for an answer reports an exceeded deadline. An internal error
// is not transient, because it means that the request cannot be encoded.
func transient(err error) bool {
	switch connect.CodeOf(err) {
	case connect.CodeUnavailable, connect.CodeUnknown, connect.CodeDeadlineExceeded:
		return true
	default:
		return false
	}
}

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return context.Cause(ctx)
	case <-time.After(d):
		return nil
	}
}
