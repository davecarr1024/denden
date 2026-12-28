// Package tasktest runs the task rules in memory, with a clock that the test
// moves. A test submits work, plays the workers, and says what it expects.
// Every command is also checked against the promises that must always hold, and
// a failing test prints what happened to its tasks.
package tasktest

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/durationpb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/task"
	"github.com/davecarr1024/denden/internal/value"
)

// Lease is how long an attempt has before it must renew.
const Lease = time.Minute

// T is the part of testing.TB this package needs.
type T interface {
	Helper()
	Fatalf(format string, args ...any)
	Logf(format string, args ...any)
	Failed() bool
	Cleanup(func())
}

// Scheduler applies commands to one tree of tasks.
type Scheduler struct {
	*world
	refusal *task.Refusal // what the next command must be refused with, if anything
}

// MonthlyBudget sets what all trees together may spend in a month. It is as
// much as can be unless a test says otherwise.
func (s *Scheduler) MonthlyBudget(microdollars int64) { s.monthly = microdollars }

// SpentElsewhere sets what other trees count against every month's budget.
func (s *Scheduler) SpentElsewhere(microdollars int64) { s.elsewhere = microdollars }

type world struct {
	t        T
	now      time.Time
	started  time.Time
	tasks    []*taskv1.Task
	views    map[string]*task.View
	lastView int64
	// The month's budget, and what other trees have taken of it.
	monthly, elsewhere int64
	workers            int
	history            []*taskv1.Transition
	timeline           []func() string // Written out only if the test fails.
}

// New returns a scheduler for an empty tree.
func New(t T) *Scheduler {
	start := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	w := &world{t: t, now: start, started: start, views: map[string]*task.View{}, monthly: math.MaxInt64}
	t.Cleanup(func() {
		if t.Failed() {
			lines := make([]string, len(w.timeline))
			for i, line := range w.timeline {
				lines[i] = line()
			}
			t.Logf("what happened:\n%s", strings.Join(lines, "\n"))
		}
	})
	return &Scheduler{world: w}
}

// Refused returns a scheduler whose commands must be refused for this reason.
func (s *Scheduler) Refused(kind task.Kind, why string) *Scheduler {
	return &Scheduler{world: s.world, refusal: &task.Refusal{Kind: kind, Message: why}}
}

// Now returns the time on the simulated clock.
func (s *Scheduler) Now() time.Time { return s.now }

// Advance moves the clock and lets the scheduler notice expired leases.
func (s *Scheduler) Advance(d time.Duration) {
	s.t.Helper()
	s.Skip(d)
	s.Do(task.Expire{})
}

// Skip moves the clock without the scheduler noticing, so that the next
// command is the first to see the new time.
func (s *Scheduler) Skip(d time.Duration) {
	s.now = s.now.Add(d)
	s.note("clock moves %s", d)
}

// Submit adds a root task and returns its ID.
func (s *Scheduler) Submit(key string, work Work) string {
	s.t.Helper()
	return s.submit(work.Request(key, nil))
}

func (s *Scheduler) submit(r *taskv1.SubmitRequest) string {
	s.t.Helper()
	command := task.Submit{Request: r}
	s.Do(command)
	return command.ID()
}

// Claim starts a free attempt at a task, by a new worker.
func (s *Scheduler) Claim(id string) *Attempt {
	s.t.Helper()
	return s.ClaimCosting(id, 0)
}

// ClaimCosting starts an attempt that may cost up to the given amount.
func (s *Scheduler) ClaimCosting(id string, most int64) *Attempt {
	s.t.Helper()
	return s.ClaimOnQuota(id, most, "")
}

// ClaimOnQuota starts an attempt that draws on a plan and bills no money.
func (s *Scheduler) ClaimOnQuota(id string, most int64, plan string) *Attempt {
	s.t.Helper()
	s.workers++
	stored := s.Task(id)
	s.Do(task.Claim{Task: id, Worker: fmt.Sprintf("worker-%d", s.workers), Offer: &taskv1.Offer{
		Contract: stored.GetContract(), ContractVersion: stored.GetContractVersion(),
		Implementation: "test", ImplementationVersion: "1", MaxMicrodollars: most, Quota: plan,
	}})
	return &Attempt{s: &Scheduler{world: s.world}, Lease: &taskv1.Lease{
		Task: id, Attempt: int32(len(s.Task(id).GetAttempts())),
	}}
}

// Answer fulfils a task as a person.
func (s *Scheduler) Answer(id, by string, answer proto.Message) {
	s.t.Helper()
	s.Do(task.Answer{Task: id, By: by, ContractVersion: 1, Value: Pack(answer)})
}

// Cancel stops a task.
func (s *Scheduler) Cancel(id, reason string) {
	s.t.Helper()
	s.Do(task.Cancel{Task: id, Reason: reason})
}

// StoreView makes a value available for reuse and returns the view's ID. Like
// the real store, it finds views only under this program's contract versions,
// and keeps the first of two values for the same question.
func (s *Scheduler) StoreView(work Work, v proto.Message) int64 {
	s.t.Helper()
	wanted, err := contract.Find(work.contract)
	if err != nil || !wanted.Reusable {
		s.t.Fatalf("%s does not allow reuse", work.contract)
	}
	key := viewKey(work.contract, Pack(work.input))
	if stored := s.views[key]; stored != nil && !stored.Retired {
		return stored.ID
	}
	s.lastView++
	s.views[key] = &task.View{ID: s.lastView, Value: Pack(v)}
	return s.lastView
}

// RetireView stops a stored view from being reused.
func (s *Scheduler) RetireView(work Work) {
	s.t.Helper()
	view := s.views[viewKey(work.contract, Pack(work.input))]
	if view == nil {
		s.t.Fatalf("there is no such view of %s", work.contract)
		return
	}
	view.Retired = true
}

func viewKey(contract string, input *anypb.Any) string { return contract + "\n" + string(input.Value) }

// Rewrite changes a stored task behind the rules' back, as if another version
// of this program had stored it.
func (s *Scheduler) Rewrite(id string, change func(*taskv1.Task)) {
	change(s.Task(id))
	s.note("%s is rewritten", id)
}

// Restore replaces every stored task.
func (s *Scheduler) Restore(tasks ...*taskv1.Task) { s.tasks = tasks }

// Do applies any command. It fails the test if the command is refused, or if a
// refusal was wanted and did not come.
func (s *Scheduler) Do(command task.Command) {
	s.t.Helper()
	err := s.Try(command)
	if s.refusal == nil {
		if err != nil {
			s.t.Fatalf("%s was refused: %v", description{command}, err)
		}
		return
	}
	if err == nil {
		s.t.Fatalf("%s was accepted, but should be refused with %q", description{command}, s.refusal.Message)
		return
	}
	var got *task.Refusal
	if !errors.As(err, &got) || got.Kind != s.refusal.Kind || !strings.Contains(got.Message, s.refusal.Message) {
		s.t.Fatalf("%s was refused with %#v, want %#v", description{command}, err, s.refusal)
	}
}

// Try applies any command and returns its refusal. It fails the test if a
// promise is broken.
func (s *Scheduler) Try(command task.Command) error {
	s.t.Helper()
	// Every run gets its own copy, as if loaded from storage.
	run := func(c task.Command) (*task.Tree, []*taskv1.Transition, error) {
		tree := task.NewTree(clone(s.tasks)...)
		transitions, err := task.Apply(tree, c, s.env())
		return tree, transitions, err
	}
	after, transitions, err := run(command)
	s.note("> %s", description{command})
	for _, t := range transitions {
		s.note("  %s: %s -> %s: %s", t.Task, name(t.From), name(t.To), t.Why)
	}
	if err != nil {
		s.note("  refused: %v", err)
	}

	broken := violations(s.tasks, after.Tasks(), transitions, s.now)
	again, repeated, errAgain := run(command)
	if fmt.Sprint(err) != fmt.Sprint(errAgain) || difference(after.Tasks(), again.Tasks()) != "" || !sameTransitions(transitions, repeated) {
		broken = append(broken, "the same command on a copy had a different result")
	}
	if err != nil {
		expired, expiries, _ := run(task.Expire{})
		if d := difference(withRefusedPrice(command, err, expired), after.Tasks()); d != "" || !sameTransitions(expiries, transitions) {
			broken = append(broken, "a refused command changed "+d)
		}
	}
	s.tasks, s.history = after.Tasks(), append(s.history, transitions...)
	if len(broken) > 0 {
		s.t.Fatalf("%s broke a promise:\n%s", description{command}, strings.Join(broken, "\n"))
	}
	return err
}

func (s *Scheduler) env() task.Env {
	return task.Env{
		Now: s.now, Lease: Lease, MonthlyBudget: s.monthly,
		SpentElsewhere: func(time.Time) int64 { return s.elsewhere },
		Human:          func(contract string) bool { return contract == review },
		FindView: func(contract string, input *anypb.Any) *task.View {
			return s.views[viewKey(contract, input)]
		},
	}
}

func (s *Scheduler) note(format string, args ...any) {
	at := s.now.Sub(s.started)
	s.timeline = append(s.timeline, func() string { return fmt.Sprintf("%8s ", at) + fmt.Sprintf(format, args...) })
}

// Attempt is one worker's run at one task.
type Attempt struct {
	Lease *taskv1.Lease
	s     *Scheduler
}

// Refused returns an attempt whose commands must be refused for this reason.
func (a *Attempt) Refused(kind task.Kind, why string) *Attempt {
	return &Attempt{Lease: a.Lease, s: a.s.Refused(kind, why)}
}

// Submit adds a child task and returns its ID.
func (a *Attempt) Submit(key string, work Work) string {
	a.s.t.Helper()
	return a.s.submit(work.Request(key, a.Lease))
}

// Return finishes with a value.
func (a *Attempt) Return(v proto.Message) {
	a.s.t.Helper()
	a.Finish(&taskv1.FinishRequest{Result: &taskv1.FinishRequest_Value{Value: Pack(v)}})
}

// HandOff finishes by passing the obligation to a child.
func (a *Attempt) HandOff(key string) {
	a.s.t.Helper()
	a.Finish(&taskv1.FinishRequest{Result: &taskv1.FinishRequest_HandOffTo{HandOffTo: key}})
}

// Fail finishes with a permanent failure.
func (a *Attempt) Fail(reason taskv1.Reason, why string) {
	a.s.t.Helper()
	a.Finish(&taskv1.FinishRequest{Result: &taskv1.FinishRequest_Failure{
		Failure: &taskv1.Failure{Reason: reason, Explanation: why},
	}})
}

// Retry gives up this attempt so that another can try.
func (a *Attempt) Retry(why string) {
	a.s.t.Helper()
	a.Finish(&taskv1.FinishRequest{Result: &taskv1.FinishRequest_RetryBecause{RetryBecause: why}})
}

// Postpone gives up this attempt without counting it.
func (a *Attempt) Postpone(delay time.Duration, waitingFor string) {
	a.s.t.Helper()
	a.Finish(&taskv1.FinishRequest{Result: &taskv1.FinishRequest_Postpone{
		Postpone: &taskv1.Postponement{Delay: durationpb.New(delay), WaitingFor: waitingFor},
	}})
}

// Finish finishes with any result.
func (a *Attempt) Finish(r *taskv1.FinishRequest) {
	a.s.t.Helper()
	r.Lease = a.Lease
	a.s.Do(task.Finish{Request: r})
}

// Renew extends the lease.
func (a *Attempt) Renew() {
	a.s.t.Helper()
	a.s.Do(task.Renew{Lease: a.Lease})
}

// Spent reports what the attempt really cost.
func (a *Attempt) Spent(microdollars int64) {
	a.s.t.Helper()
	a.s.Do(task.ReportUsage{Lease: a.Lease, Usage: &taskv1.Usage{Microdollars: microdollars}})
}

// Pack encodes a message as Denden stores it.
func Pack(m proto.Message) *anypb.Any {
	packed, err := anypb.New(m)
	if err == nil {
		packed, err = value.Canonical(packed)
	}
	if err != nil {
		panic(err)
	}
	return packed
}

func clone(tasks []*taskv1.Task) []*taskv1.Task {
	copies := make([]*taskv1.Task, len(tasks))
	for i, t := range tasks {
		copies[i] = proto.CloneOf(t)
	}
	return copies
}

// difference names the first task that is not the same in both lists.
func difference(a, b []*taskv1.Task) string {
	for i := range max(len(a), len(b)) {
		switch {
		case i >= len(a):
			return b[i].Id
		case i >= len(b) || !proto.Equal(a[i], b[i]):
			return a[i].Id
		}
	}
	return ""
}

func sameTransitions(a, b []*taskv1.Transition) bool {
	return slices.EqualFunc(a, b, func(x, y *taskv1.Transition) bool { return proto.Equal(x, y) })
}

// name prints a state briefly.
type name taskv1.State

func (n name) String() string {
	return strings.ToLower(strings.TrimPrefix(taskv1.State(n).String(), "STATE_"))
}

var shorten = strings.NewReplacer("task.", "", "type.googleapis.com/", "", "denden.testing.v1.", "")

// description prints a command briefly.
type description struct{ command task.Command }

func (d description) String() string {
	return shorten.Replace(fmt.Sprintf("%T%+v", d.command, d.command))
}

// withRefusedPrice returns the tasks that a refused command must leave. A claim
// that is refused for its price, and only that, leaves the lowest such price,
// for the cap or for the month.
func withRefusedPrice(command task.Command, refusal error, before *task.Tree) []*taskv1.Task {
	tasks := before.Tasks()
	claim, ok := command.(task.Claim)
	month := errors.Is(refusal, task.ErrOverMonthlyBudget)
	if !ok || !month && !errors.Is(refusal, task.ErrUnaffordable) {
		return tasks
	}
	for i, t := range tasks {
		if t.Id != claim.Task {
			continue
		}
		t = proto.CloneOf(t)
		field := &t.UnaffordableMicrodollars
		if month {
			field = &t.MonthlyHeldMicrodollars
		}
		if price := claim.Offer.MaxMicrodollars; *field == 0 || price < *field {
			*field, tasks[i] = price, t
		}
	}
	return tasks
}
