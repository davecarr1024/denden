// Package task holds the rules of tasks: what may happen to a task, when, and
// what follows from it. The rules are pure. They read no clock, database, or
// network, so every situation can be tested, including races and crashes.
package task

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
)

// MaxDepth is how many levels a tree of tasks may have.
const MaxDepth = 16

// Limits that keep a mistaken program from growing a tree forever.
const (
	maxAttempts  = 3
	maxTasks     = 1000
	maxKeyLength = 60
)

var keyPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

// Tree is a root task and all its descendants. A command changes only one
// tree. Storage enforces limits shared across trees.
type Tree struct {
	tasks    map[string]*taskv1.Task
	openKeys map[string]string
}

// OpenKey gives storage the key to insert for a newly submitted question.
// A loaded task already has its key in storage, where it never changes.
func (t *Tree) OpenKey(id string) string { return t.openKeys[id] }

// NewTree returns a tree of the given tasks, which it then owns.
func NewTree(tasks ...*taskv1.Task) *Tree {
	t := &Tree{tasks: map[string]*taskv1.Task{}}
	for _, task := range tasks {
		t.tasks[task.Id] = task
	}
	return t
}

// Tasks returns the tasks sorted by ID, which puts owners before children.
func (t *Tree) Tasks() []*taskv1.Task {
	tasks := make([]*taskv1.Task, 0, len(t.tasks))
	for _, task := range t.tasks {
		tasks = append(tasks, task)
	}
	slices.SortFunc(tasks, func(a, b *taskv1.Task) int { return strings.Compare(a.Id, b.Id) })
	return tasks
}

// Task returns one task, or nil.
func (t *Tree) Task(id string) *taskv1.Task { return t.tasks[id] }

// Root returns the ID of the root task above a task.
func Root(id string) string {
	root, _, _ := strings.Cut(id, "/")
	return root
}

// Owner returns the ID of the task that submitted a task, or "" for a root.
func Owner(id string) string {
	if i := strings.LastIndexByte(id, '/'); i >= 0 {
		return id[:i]
	}
	return ""
}

// sibling returns the ID of the task with the given key and the same owner.
func sibling(id, key string) string {
	return id[:strings.LastIndexByte(id, '/')+1] + key
}

// Final reports whether a state can never change again.
func Final(state taskv1.State) bool {
	switch state {
	case taskv1.State_STATE_SUCCEEDED, taskv1.State_STATE_FAILED, taskv1.State_STATE_CANCELLED:
		return true
	default:
		return false
	}
}

// Stalled reports whether a task can go on, but only under another version of
// its contract. A program without that version neither completes the input nor
// accepts a value, so it leaves the task to one that has it.
func (t *Tree) Stalled(task *taskv1.Task) bool {
	if _, err := contractOf(task); err == nil {
		return false
	}
	switch task.State {
	case taskv1.State_STATE_BLOCKED:
		return !slices.ContainsFunc(task.Bindings, func(b *taskv1.Binding) bool {
			return t.Task(sibling(task.Id, b.From)).State != taskv1.State_STATE_SUCCEEDED
		})
	case taskv1.State_STATE_HANDED_OFF:
		return t.Task(task.HandedOffTo).State == taskv1.State_STATE_SUCCEEDED
	default:
		return false
	}
}

// Left returns what is left of the cap. Only the root has one.
func (t *Tree) Left() int64 {
	left := -t.Committed()
	for id, task := range t.tasks {
		if Owner(id) == "" {
			left += task.CapMicrodollars
		}
	}
	return left
}

// nothingComesBack reports whether a tree has a cap, and every attempt that
// reserved some of it has ended and said what it cost.
func (t *Tree) nothingComesBack() bool {
	var limit int64
	for id, task := range t.tasks {
		if Owner(id) == "" {
			limit += task.CapMicrodollars
		}
		for _, attempt := range task.Attempts {
			if attempt.ReservedMicrodollars > 0 && (attempt.State == taskv1.AttemptState_ATTEMPT_STATE_ACTIVE || attempt.Usage == nil) {
				return false
			}
		}
	}
	return limit > 0
}

// waitingSince returns a time from which a ready task has surely been free to
// claim with no money moving in its tree. It is taken from what tasks record:
// when the task and what it waited for were submitted and their attempts ended,
// when a pause or a wait for a plan ran out, and when money last came back or
// was reported. It may be in the future.
func (t *Tree) waitingSince(task *taskv1.Task) time.Time {
	var since time.Time
	later := func(times ...*timestamppb.Timestamp) {
		for _, at := range times {
			if at.AsTime().After(since) {
				since = at.AsTime()
			}
		}
	}
	seen := map[string]bool{}
	var became func(*taskv1.Task)
	became = func(of *taskv1.Task) {
		if seen[of.Id] {
			return
		}
		seen[of.Id] = true
		later(of.SubmittedAt)
		for _, attempt := range of.Attempts {
			later(attempt.EndedAt)
		}
		for _, binding := range of.Bindings {
			became(t.tasks[sibling(of.Id, binding.From)])
		}
		if of.HandedOffTo != "" {
			became(t.tasks[of.HandedOffTo])
		}
	}
	became(task)
	later(task.NotBefore)
	for _, other := range t.tasks {
		for _, attempt := range other.Attempts {
			if attempt.ReservedMicrodollars > 0 || attempt.Usage.GetMicrodollars() > 0 {
				later(attempt.EndedAt, attempt.UsageReportedAt)
			}
		}
	}
	for _, retry := range PlanWaits(task) {
		// A plan that can never do this task does not hold it.
		if !retry.Equal(IncompatibleUntil()) && retry.After(since) {
			since = retry
		}
	}
	return since
}

// Committed returns what the tree has spent or may still turn out to have
// spent. An attempt that is still running, or has not reported its cost, counts
// with all that it reserved.
func (t *Tree) Committed() int64 {
	var total int64
	for _, task := range t.tasks {
		for _, attempt := range task.Attempts {
			total = add(total, charge(attempt))
		}
	}
	return total
}

// MonthStart returns when the calendar month of a time began, in UTC.
func MonthStart(at time.Time) time.Time {
	year, month, _ := at.UTC().Date()
	return time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)
}

// CommittedSince returns what counts against the budget of the month that began
// at since: every attempt that is still running, the costs reported since then,
// and the reservations of attempts that ended since then without a report.
// Attempts on a quota bill no money, so none of theirs counts.
func CommittedSince(tasks []*taskv1.Task, since time.Time) int64 {
	var total int64
	for _, task := range tasks {
		for _, attempt := range task.Attempts {
			if attempt.Quota != "" {
				continue
			}
			if attempt.State != taskv1.AttemptState_ATTEMPT_STATE_ACTIVE && chargedAt(attempt).Before(since) {
				continue
			}
			total = add(total, charge(attempt))
		}
	}
	return total
}

// charge is what an attempt has cost or may still turn out to have cost.
func charge(attempt *taskv1.Attempt) int64 {
	switch {
	case attempt.Usage == nil:
		return attempt.ReservedMicrodollars
	case attempt.State == taskv1.AttemptState_ATTEMPT_STATE_ACTIVE:
		return max(attempt.Usage.Microdollars, attempt.ReservedMicrodollars)
	default:
		return attempt.Usage.Microdollars
	}
}

// chargedAt is when the cost of an ended attempt became known. Until it is, or
// if it was stored without a time, that is when the attempt ended.
func chargedAt(attempt *taskv1.Attempt) time.Time {
	if attempt.UsageReportedAt != nil {
		return attempt.UsageReportedAt.AsTime()
	}
	return attempt.EndedAt.AsTime()
}

// add adds amounts that are not negative. An absurd report must not overflow
// into an unlimited budget, so it stops at the largest number.
func add(total, more int64) int64 { return total + min(more, math.MaxInt64-total) }

// Env is everything outside the tree that a command may depend on.
type Env struct {
	Now time.Time
	// Lease is how long an attempt has before it must renew.
	Lease time.Duration
	// Human reports whether a contract is fulfilled by a person.
	Human func(contract string) bool
	// FindView returns the view that may be reused, or else the latest retired
	// one, or else nil.
	FindView func(contract string, input *anypb.Any) *View
	// MonthlyBudget is the most that all trees together may spend in a calendar
	// month. Zero allows no paid attempt.
	MonthlyBudget int64
	// SpentElsewhere returns what counts against the month's budget in every
	// other tree. It must keep others from starting paid attempts until this
	// command is saved. It is only asked for a paid claim under a budget, and
	// may be nil if there are no other trees.
	SpentElsewhere func(since time.Time) int64
}

// View is a stored value that can stand in for doing the work.
type View struct {
	ID    int64
	Value *anypb.Any
	// A retired view tells a new attempt which retirement it has seen.
	Retired bool
}

// Kind says how a caller should treat a refusal.
type Kind int

const (
	// Invalid requests can never succeed.
	Invalid Kind = iota
	// NotFound means the task does not exist.
	NotFound
	// Conflict means that the task is not in a state that allows the command, or
	// that this program has another version of its contract.
	Conflict
	// Elsewhere means that this program cannot check the result of finished
	// work, because it lacks the version of the contract. Another server may
	// have it, so the same command is worth repeating.
	Elsewhere
)

// Refusal is a command that the rules do not allow. The tree is unchanged,
// apart from leases that had already expired, and the price that a task waits for.
type Refusal struct {
	Kind    Kind
	Message string
	cause   error
}

func (r *Refusal) Error() string { return r.Message }

func (r *Refusal) Unwrap() error { return r.cause }

// ErrUnaffordable is the cause of refusing an attempt whose price is more than
// what is left of the cap.
var ErrUnaffordable = errors.New("more than what is left of the cap")

// ErrOverMonthlyBudget is the cause of refusing an attempt whose price is more
// than what is left of the month's budget.
var ErrOverMonthlyBudget = errors.New("more than what is left of the monthly budget")

// QuestionTaken refuses an exclusive question because another open one has its key, or
// because the caller has already asked for something else in its place.
var QuestionTaken = &Refusal{Kind: Conflict, Message: "there is already an open question for this key, or something else in its place"}

func refuse(kind Kind, format string, args ...any) error {
	return &Refusal{Kind: kind, Message: fmt.Sprintf(format, args...)}
}

// step applies one command to a tree and records what changed.
type step struct {
	tree        *Tree
	env         Env
	transitions []*taskv1.Transition
}

func (s *step) now() *timestamppb.Timestamp { return timestamppb.New(s.env.Now) }

func (s *step) move(task *taskv1.Task, to taskv1.State, format string, args ...any) {
	s.transitions = append(s.transitions, &taskv1.Transition{
		Task: task.Id, From: task.State, To: to, At: s.now(), Why: fmt.Sprintf(format, args...),
	})
	task.State, task.NotBefore, task.WaitingFor, task.UnaffordableMicrodollars = to, nil, "", 0
	task.MonthlyHeldMicrodollars = 0
}

func (s *step) succeed(task *taskv1.Task, value *anypb.Any, format string, args ...any) {
	task.Outcome = &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: value}}
	s.move(task, taskv1.State_STATE_SUCCEEDED, format, args...)
}

func (s *step) fail(task *taskv1.Task, failure *taskv1.Failure) {
	task.Outcome = &taskv1.Outcome{Kind: &taskv1.Outcome_Failure{Failure: failure}}
	s.move(task, taskv1.State_STATE_FAILED, "%s", failure.Explanation)
}

func (s *step) cancel(task *taskv1.Task, explanation, cause string) {
	if attempt := active(task); attempt != nil {
		s.end(attempt, taskv1.AttemptState_ATTEMPT_STATE_CANCELLED, explanation)
	}
	task.Outcome = &taskv1.Outcome{Kind: &taskv1.Outcome_Failure{Failure: &taskv1.Failure{
		Reason: taskv1.Reason_REASON_CANCELLED, Explanation: explanation, Cause: cause,
	}}}
	s.move(task, taskv1.State_STATE_CANCELLED, "%s", explanation)
}

func (s *step) end(attempt *taskv1.Attempt, state taskv1.AttemptState, explanation string) {
	attempt.State, attempt.EndedAt, attempt.Explanation = state, s.now(), explanation
}

// active returns the attempt that may finish a task, or nil.
func active(task *taskv1.Task) *taskv1.Attempt {
	if task.State != taskv1.State_STATE_RUNNING {
		return nil
	}
	return task.Attempts[len(task.Attempts)-1]
}
