package work

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	contractv1 "github.com/davecarr1024/denden/gen/denden/contract/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/build"
	"github.com/davecarr1024/denden/internal/contract"
)

const (
	defaultSlots = 4
	defaultPoll  = 500 * time.Millisecond
	defaultGrace = 8 * time.Second
	// reportLimit is how long a stopping worker tries to give its tasks back.
	reportLimit = time.Second
	// recheckLimit is how long a worker looks for a server that can check its
	// result. After that, its slot is worth more.
	recheckLimit = time.Minute
)

var (
	errLeaseLost = errors.New("the scheduler no longer accepts this attempt")
	errStopping  = errors.New("the worker is stopping")
)

// Implementation is one way to fulfil a contract.
type Implementation struct {
	offer      *taskv1.Offer
	registered bool
	run        func(context.Context, *Task, *anypb.Any) (*taskv1.FinishRequest, error)
}

// Implement declares how a worker fulfils a contract. The context ends when the
// attempt is no longer wanted, and run should then return soon.
func Implement[In, Out proto.Message](c contract.Contract[In, Out], name, version string,
	run func(context.Context, *Task, In) (Result[Out], error),
) Implementation {
	return Implementation{
		offer: &taskv1.Offer{
			Contract: c.Name, ContractVersion: c.Version, Implementation: name, ImplementationVersion: version,
			Build: build.Commit(),
		},
		run: func(ctx context.Context, task *Task, input *anypb.Any) (*taskv1.FinishRequest, error) {
			var in In
			in = in.ProtoReflect().New().Interface().(In)
			if err := input.UnmarshalTo(in); err != nil {
				return nil, fmt.Errorf("decode input: %w", err)
			}
			result, err := run(ctx, task, in)
			if err != nil {
				return nil, err
			}
			return result.finish(task.ID)
		},
	}
}

// Costing returns the implementation with the most that one attempt can cost.
// The scheduler sets that much aside before the attempt starts.
func (i Implementation) Costing(maxMicrodollars int64) Implementation {
	offer := proto.CloneOf(i.offer)
	offer.MaxMicrodollars = maxMicrodollars
	i.offer = offer
	return i
}

// OnQuota returns the implementation as one that draws on the named plan and
// bills no money, or, for "", as one that is billed.
func (i Implementation) OnQuota(plan string) Implementation {
	offer := proto.CloneOf(i.offer)
	offer.Quota = plan
	i.offer = offer
	return i
}

// Revised returns the implementation with the revision added to its version, if
// it has the given name, so that a record tells apart what a change in how that
// one works came before and after.
func (i Implementation) Revised(name, revision string) Implementation {
	if i.offer.Implementation != name {
		return i
	}
	offer := proto.CloneOf(i.offer)
	offer.ImplementationVersion += revision
	i.offer = offer
	return i
}

// Registered asks the scheduler to choose among implementations of a
// contract. An older server ignores the registration during upgrades.
func (i Implementation) Registered() Implementation {
	i.registered = true
	return i
}

// Worker fulfils tasks until it is told to stop.
type Worker struct {
	Name  string
	Tasks taskv1connect.TaskServiceClient
	Log   *slog.Logger
	// Slots is how many attempts may work at once. One that awaits a child
	// does not count, whatever else it does meanwhile.
	Slots int
	// Poll is how long to wait when there is nothing to do.
	Poll time.Duration
	// Pause is the least that a task waits for who is away.
	Pause time.Duration
	// Grace is how long running attempts may continue after a stop.
	Grace time.Duration

	offers        []*taskv1.Offer
	registrations []*taskv1.Offer
	runs          map[string]Implementation
	slots         chan struct{}
}

// NewWorker returns a worker with the usual settings. It panics if it is given
// two implementations of one contract, because it could not tell which of them
// an attempt was promised, and paid for.
func NewWorker(name string, tasks taskv1connect.TaskServiceClient, log *slog.Logger, implementations ...Implementation) *Worker {
	w := &Worker{
		Name: name, Tasks: tasks, Log: log, Slots: defaultSlots, Poll: defaultPoll, Pause: firstPause, Grace: defaultGrace,
		runs: map[string]Implementation{},
	}
	for _, i := range implementations {
		if _, twice := w.runs[i.offer.Contract]; twice {
			panic("two implementations of " + i.offer.Contract)
		}
		w.runs[i.offer.Contract] = i
		if i.registered {
			w.registrations = append(w.registrations, i.offer)
		} else {
			w.offers = append(w.offers, i.offer)
		}
	}
	return w
}

// Run claims and fulfils tasks until ctx ends. It then claims nothing new, lets
// running attempts continue for Grace, and gives the others back.
func (w *Worker) Run(ctx context.Context) {
	w.slots = make(chan struct{}, w.Slots)
	attempts, end := outlive(ctx, w.Grace)
	defer end()
	var running sync.WaitGroup
	defer running.Wait()
	// awaited is what the log last said that claims wait for, and wait how long
	// the next failed one is left.
	awaited, wait := "", w.Poll
	for {
		select {
		case <-ctx.Done():
			return
		case w.slots <- struct{}{}:
		}
		if ctx.Err() != nil { // Both cases were ready.
			<-w.slots
			return
		}
		asked := time.Now()
		// A stop does not interrupt a claim, because the scheduler may already
		// have started the attempt.
		claimed, err := w.Tasks.Claim(attempts, connect.NewRequest(&taskv1.ClaimRequest{Worker: w.Name, Offers: w.offers, Registrations: w.registrations}))
		if err != nil {
			<-w.slots
			now := "Denden's server to answer"
			if !transient(err) {
				now = "Denden's server to accept a claim"
			}
			// The text of the error can name an address, so only its code is logged.
			if now != awaited && ctx.Err() == nil {
				w.Log.WarnContext(ctx, "claim failed", "waiting_for", now, "code", connect.CodeOf(err).String())
				awaited = now
			}
			_ = sleep(ctx, wait) // The loop looks at ctx next.
			wait = min(2*wait, longestPause)
			continue
		}
		if awaited != "" {
			w.Log.InfoContext(ctx, "claims work again")
			awaited, wait = "", w.Poll
		}
		if claimed.Msg.Task == nil {
			<-w.slots
			_ = sleep(ctx, w.Poll)
			continue
		}
		running.Go(func() { w.attempt(attempts, claimed.Msg, asked) })
	}
}

// outlive returns a context that ends a while after ctx does, because the
// worker is stopping. The caller must call end when it is done.
func outlive(ctx context.Context, d time.Duration) (longer context.Context, end func()) {
	longer, cancel := context.WithCancelCause(context.WithoutCancel(ctx))
	forget := context.AfterFunc(ctx, func() {
		_ = sleep(longer, d) // It ends early if the caller is done.
		cancel(errStopping)
	})
	return longer, func() {
		forget()
		cancel(nil)
	}
}

// attempt runs one implementation while holding a slot, and reports its result.
// The lease began at some time after asked.
func (w *Worker) attempt(ctx context.Context, claimed *taskv1.ClaimResponse, asked time.Time) {
	// The name of a request begins the names of all its tasks.
	root, _, _ := strings.Cut(claimed.Task.Id, "/")
	log := w.Log.With("request", root, "task", claimed.Task.Id, "attempt", claimed.Lease.Attempt)
	if lease := claimed.LeaseDuration.AsDuration(); !time.Now().Before(asked.Add(lease)) {
		// Either the scheduler was slow to grant the lease, or the answer was
		// slow to arrive and another worker has the task by now.
		confirming, end := context.WithTimeout(ctx, lease)
		err := retry(confirming, func() error {
			asked = time.Now()
			_, err := w.Tasks.Renew(confirming, connect.NewRequest(&taskv1.RenewRequest{Lease: claimed.Lease}))
			return err
		})
		end()
		if err != nil {
			<-w.slots
			log.WarnContext(ctx, "attempt abandoned", "error", err)
			return
		}
	}
	leased, cancel := context.WithCancelCause(ctx)
	task := &Task{ID: claimed.Task.Id, worker: w, lease: claimed.Lease, leased: leased, holdsSlot: true}
	var renewing sync.WaitGroup
	renewing.Go(func() { w.renew(leased, cancel, claimed, asked) })
	defer func() {
		cancel(nil)
		renewing.Wait()
		task.releaseSlot()
	}()

	request, err := w.run(leased, task, claimed.Task)
	cause := context.Cause(leased)
	if errors.Is(cause, errLeaseLost) {
		log.WarnContext(ctx, "attempt abandoned", "error", cause)
		return
	}
	if err != nil && errors.Is(cause, errStopping) {
		err = &Postponement{Delay: w.Poll, WaitingFor: "another worker, because " + w.Name + " stopped"}
	}
	succeeded := err == nil
	if err != nil {
		err = w.outlast(err, task, claimed.Task.Attempts)
		log.InfoContext(ctx, "attempt did not succeed", "error", err)
		request = finishError(err)
	}
	request.Models = task.answeredBy()
	// From here on only the scheduler decides whether the result is in time. A
	// renewal that is refused may just mean that the result was accepted.
	reporting, end := outlive(ctx, reportLimit)
	defer end()
	if err := w.finish(reporting, claimed.Lease, request); err != nil {
		log.WarnContext(ctx, "result not accepted", "error", err)
		return
	}
	log.InfoContext(ctx, "attempt ended", "contract", claimed.Task.Contract, "succeeded", succeeded, "duration", time.Since(asked))
}

// run calls the implementation. A panic breaks only this attempt.
func (w *Worker) run(ctx context.Context, task *Task, claimed *taskv1.Task) (request *taskv1.FinishRequest, err error) {
	defer func() {
		if cause := recover(); cause != nil {
			err = fmt.Errorf("the implementation panicked: %v", cause)
		}
	}()
	return w.runs[claimed.Contract].run(InAttempt(ctx, task.lease, claimed.Contract, claimed.ContractVersion), task, claimed.CompleteInput)
}

type attemptKey struct{}

type running struct {
	lease    *taskv1.Lease
	contract string
	version  int32
}

// InAttempt returns a context that belongs to an attempt at a version of a contract. A
// worker gives each implementation such a context, and so does a test that stands in for one.
func InAttempt(ctx context.Context, lease *taskv1.Lease, contract string, version int32) context.Context {
	return context.WithValue(ctx, attemptKey{}, running{lease, contract, version})
}

// Permits reports whether the contract of the attempt that a context belongs to permits an
// effect, and whether there is such an attempt.
func Permits(ctx context.Context, effect contractv1.Effect) (permitted, inside bool) {
	now, inside := ctx.Value(attemptKey{}).(running)
	return inside && contract.Permits(now.contract, now.version, effect), inside
}

// Attempt returns a copy of the lease of the attempt that a context belongs to, or nil
// outside of one. Whoever keeps what an implementation wants to change asks by it whether the
// attempt may.
func Attempt(ctx context.Context) *taskv1.Lease {
	now, _ := ctx.Value(attemptKey{}).(running)
	return proto.CloneOf(now.lease)
}

// finish reports a result, again and again while the scheduler cannot be
// reached. A result that is wrong, too large, or impossible to encode breaks the
// attempt. While servers are being replaced, one may lack the version of the
// contract that it needs to check the result, but another may have it.
func (w *Worker) finish(ctx context.Context, lease *taskv1.Lease, request *taskv1.FinishRequest) error {
	request.Lease = lease
	var unchecked time.Time // When a server first could not check the result.
	err := retry(ctx, func() error {
		_, err := w.Tasks.Finish(ctx, connect.NewRequest(request))
		if connect.CodeOf(err) != connect.CodeAborted {
			return err
		}
		if unchecked.IsZero() {
			unchecked = time.Now()
		}
		if time.Since(unchecked) < recheckLimit {
			return connect.NewError(connect.CodeUnavailable, err)
		}
		return err
	})
	switch connect.CodeOf(err) {
	case connect.CodeInvalidArgument, connect.CodeResourceExhausted, connect.CodeInternal:
	default:
		return err
	}
	refused := finishError(fmt.Errorf("the scheduler refused the result: %w", err))
	refused.Lease, refused.Models = lease, request.Models
	return retry(ctx, func() error {
		_, err := w.Tasks.Finish(ctx, connect.NewRequest(refused))
		return err
	})
}

// renew keeps the lease alive. It ends the attempt once the lease is lost, or
// when it must have expired because no renewal got through.
func (w *Worker) renew(ctx context.Context, cancel context.CancelCauseFunc, claimed *taskv1.ClaimResponse, asked time.Time) {
	lease := claimed.LeaseDuration.AsDuration()
	expires, next := asked.Add(lease), asked.Add(lease/3)
	for sleep(ctx, time.Until(next)) == nil {
		asked := time.Now()
		if !asked.Before(expires) {
			cancel(errLeaseLost)
			return
		}
		// A server that does not answer must leave time to ask another.
		next = asked.Add(min(lease/3, expires.Sub(asked)))
		callCtx, stop := context.WithDeadline(ctx, next)
		renewed, err := w.Tasks.Renew(callCtx, connect.NewRequest(&taskv1.RenewRequest{Lease: claimed.Lease}))
		stop()
		switch connect.CodeOf(err) {
		case connect.CodeFailedPrecondition, connect.CodeNotFound:
			cancel(errLeaseLost)
			return
		}
		if err != nil {
			continue
		}
		// Servers can differ in how long their leases last. A shorter one does
		// not take back the time that a longer one gave.
		lease = renewed.Msg.LeaseDuration.AsDuration()
		next = asked.Add(lease / 3)
		if later := asked.Add(lease); later.After(expires) {
			expires = later
		}
	}
}

func retry(ctx context.Context, call func() error) error {
	for wait := firstPoll; ; wait = min(2*wait, slowPoll) {
		err := call()
		if err == nil || !transient(err) || sleep(ctx, wait) != nil {
			return err
		}
	}
}

// Task is a running attempt, as its implementation sees it.
type Task struct {
	ID string

	worker *Worker
	lease  *taskv1.Lease
	leased context.Context // Ends with the attempt.

	mu        sync.Mutex
	waiting   int
	holdsSlot bool
	models    []string
	usage     *taskv1.Usage // What the scheduler knows that this attempt cost.
}

// AnsweredBy records the names of models that have answered, as their provider
// reports them. They are kept with the attempt however it ends.
func (t *Task) AnsweredBy(models ...string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, name := range models {
		t.models = append(t.models, text(name))
	}
}

func (t *Task) answeredBy() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.models
}

// Worker returns the name of the worker that runs this attempt.
func (t *Task) Worker() string { return t.worker.Name }

func (t *Task) path() string { return t.ID }

func (t *Task) submit(ctx context.Context, request *taskv1.SubmitRequest) (*taskv1.Task, error) {
	request.Owner = t.lease
	var task *taskv1.Task
	err := retry(ctx, func() error {
		response, err := t.worker.Tasks.Submit(ctx, connect.NewRequest(request))
		if err == nil {
			task = response.Msg.Task
		}
		return err
	})
	return task, err
}

// Get returns a task as it is now, such as to see who answered one that was awaited.
func (t *Task) Get(ctx context.Context, id string) (*taskv1.Task, error) {
	var task *taskv1.Task
	err := retry(ctx, func() error {
		response, err := t.worker.Tasks.Get(ctx, connect.NewRequest(&taskv1.GetRequest{Id: id}))
		if err == nil {
			task = response.Msg.Task
		}
		return err
	})
	return task, err
}

func (t *Task) await(ctx context.Context, id string) (*taskv1.Task, error) {
	if _, err := childKey(t.ID, id); err != nil {
		return nil, err
	}
	t.leaveSlot()
	defer t.takeSlot()
	return poll(ctx, t.worker.Tasks, id)
}

// leaveSlot lets another attempt work while this one waits. An implementation
// may await several children at once, but it has only one slot to leave.
func (t *Task) leaveSlot() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.waiting++
	t.freeSlot()
}

// takeSlot waits for a slot once nothing is awaited any more. An attempt that
// is over needs none, and must not wait for others to finish.
func (t *Task) takeSlot() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.waiting--; t.waiting > 0 || t.leased.Err() != nil {
		return
	}
	select {
	case t.worker.slots <- struct{}{}:
		t.holdsSlot = true
	case <-t.leased.Done():
	}
}

// releaseSlot frees the slot of an attempt that is over. Goroutines that it
// left behind may still be waiting.
func (t *Task) releaseSlot() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.freeSlot()
}

func (t *Task) freeSlot() {
	if t.holdsSlot {
		<-t.worker.slots
		t.holdsSlot = false
	}
}

// ReportUsage records what this attempt has cost. The money is spent even if the
// attempt is over, so it goes on for a moment after ctx ends.
func (t *Task) ReportUsage(ctx context.Context, usage *taskv1.Usage) error {
	ctx, end := outlive(ctx, reportLimit)
	defer end()
	err := retry(ctx, func() error {
		_, err := t.worker.Tasks.ReportUsage(ctx, connect.NewRequest(&taskv1.ReportUsageRequest{Lease: t.lease, Usage: usage}))
		return err
	})
	if err == nil {
		t.mu.Lock()
		defer t.mu.Unlock()
		t.usage = usage
	}
	return err
}
