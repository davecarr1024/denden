package tasktest

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/task"
)

const maxAttempts = 3

// legal lists every change of state in the design. The rules record each new
// task as blocked first, even if it is ready or fulfilled in the same moment.
var legal = map[taskv1.State][]taskv1.State{
	taskv1.State_STATE_UNSPECIFIED: {Blocked},
	Blocked:                        {Ready, Succeeded, Failed, Cancelled},
	Ready:                          {Running, Succeeded, Failed, Cancelled},
	Running:                        {Ready, Succeeded, HandedOff, Failed, Cancelled},
	HandedOff:                      {Succeeded, Failed, Cancelled},
}

// checker collects the promises that one command broke.
type checker struct {
	before, after map[string]*taskv1.Task
	broken        []string
}

func (c *checker) require(ok bool, format string, args ...any) {
	if !ok {
		c.broken = append(c.broken, fmt.Sprintf(format, args...))
	}
}

// violations returns every promise that a command broke. It reaches its own
// conclusions from the stored tasks, without asking the rules under test.
func violations(before, after []*taskv1.Task, transitions []*taskv1.Transition, now time.Time) []string {
	c := &checker{before: byID(before), after: byID(after)}
	c.checkTransitions(transitions, now)
	for _, t := range before {
		c.checkKept(t)
	}
	for _, t := range after {
		c.checkShape(t)
		c.checkAttempts(t)
		c.checkDependencies(t)
		c.checkOwnership(t)
	}
	c.checkCycles(after)
	c.checkBudget(after)
	return c.broken
}

func byID(tasks []*taskv1.Task) map[string]*taskv1.Task {
	m := map[string]*taskv1.Task{}
	for _, t := range tasks {
		m[t.Id] = t
	}
	return m
}

// checkTransitions requires an unbroken chain of legal changes per task, and
// that nothing but cancellation follows the end of an owner.
func (c *checker) checkTransitions(transitions []*taskv1.Transition, now time.Time) {
	states := map[string]taskv1.State{}
	for id, t := range c.before {
		states[id] = t.State
	}
	for _, t := range transitions {
		c.require(t.From == states[t.Task], "%s moved from %s, but was %s", t.Task, name(t.From), name(states[t.Task]))
		c.require(slices.Contains(legal[t.From], t.To), "%s moved from %s to %s", t.Task, name(t.From), name(t.To))
		c.require(t.Why != "", "%s moved without saying why", t.Task)
		c.require(t.At.AsTime().Equal(now), "%s moved at %s, but it is %s", t.Task, t.At.AsTime(), now)
		c.require(!final(states[task.Owner(t.Task)]) || t.To == Cancelled, "%s became %s after its owner ended", t.Task, name(t.To))
		states[t.Task] = t.To
	}
	for id, t := range c.after {
		c.require(t.State == states[id], "%s is %s, but its transitions end at %s", id, name(t.State), name(states[id]))
	}
}

// checkKept requires that a request, an outcome, and ended attempts last.
func (c *checker) checkKept(old *taskv1.Task) {
	t := c.after[old.Id]
	if t == nil {
		c.require(false, "%s vanished", old.Id)
		return
	}
	c.require(proto.Equal(request(old), request(t)), "the request of %s changed", t.Id)
	if final(old.State) {
		c.require(old.State == t.State && proto.Equal(old.Outcome, t.Outcome), "%s was final, but changed", t.Id)
	}
	c.require(len(old.Attempts) <= len(t.Attempts), "%s lost an attempt", t.Id)
	for i, was := range old.Attempts {
		if i >= len(t.Attempts) {
			break
		}
		is := t.Attempts[i]
		c.require(proto.Equal(start(was), start(is)), "the start of attempt %d of %s changed", was.Number, t.Id)
		c.require(was.Usage == nil || proto.Equal(was.Usage, is.Usage), "the usage of attempt %d of %s changed", was.Number, t.Id)
		if was.Usage != nil {
			c.require(proto.Equal(was.UsageReportedAt, is.UsageReportedAt), "when the usage of attempt %d of %s arrived changed", was.Number, t.Id)
		} else {
			c.require((is.Usage == nil) == (is.UsageReportedAt == nil), "attempt %d of %s has usage or the time it arrived, but not both", was.Number, t.Id)
		}
		if was.State != AttemptActive {
			ended := proto.CloneOf(was)
			ended.Usage, ended.UsageReportedAt = is.Usage, is.UsageReportedAt // It may arrive late.
			c.require(proto.Equal(ended, is), "attempt %d of %s had ended, but changed", was.Number, t.Id)
		}
	}
}

// request returns the parts of a task that never change.
func request(t *taskv1.Task) *taskv1.Task {
	return &taskv1.Task{
		Id: t.Id, Contract: t.Contract, ContractVersion: t.ContractVersion, Input: t.Input, Bindings: t.Bindings,
		Human: t.Human, SubmittedAt: t.SubmittedAt, CapMicrodollars: t.CapMicrodollars,
	}
}

// start returns the parts of an attempt that never change.
func start(a *taskv1.Attempt) *taskv1.Attempt {
	return &taskv1.Attempt{
		Number: a.Number, Worker: a.Worker, Implementation: a.Implementation, ImplementationVersion: a.ImplementationVersion,
		StartedAt: a.StartedAt, RetiredView: a.RetiredView, ReservedMicrodollars: a.ReservedMicrodollars, Build: a.Build, Quota: a.Quota,
	}
}

// checkShape requires an outcome in final states only, of the right kind.
func (c *checker) checkShape(t *taskv1.Task) {
	switch {
	case !final(t.State):
		c.require(t.Outcome == nil, "%s has an outcome, but is %s", t.Id, name(t.State))
	case t.State == Succeeded:
		promised, _ := contract.Find(t.Contract)
		got := t.Outcome.GetValue().MessageName()
		c.require(got != "" && (!known(t) || got == promised.Output), "%s succeeded with the wrong type of value: %q", t.Id, got)
	default:
		failure := t.Outcome.GetFailure()
		c.require(failure.GetReason() != 0 && failure.GetExplanation() != "", "%s ended without a full reason", t.Id)
		c.require((t.State == Cancelled) == (failure.GetReason() == taskv1.Reason_REASON_CANCELLED),
			"%s is %s because of %s", t.Id, name(t.State), failure.GetReason())
	}
	c.require(t.State == Ready || t.NotBefore == nil && t.WaitingFor == "", "%s is %s, but still waits for %q", t.Id, name(t.State), t.WaitingFor)
	c.require(t.State == Blocked || t.State == Failed || t.State == Cancelled || t.CompleteInput != nil,
		"%s is %s without a complete input", t.Id, name(t.State))
}

// checkAttempts requires one active attempt, the last, while a task runs, and
// none otherwise.
func (c *checker) checkAttempts(t *taskv1.Task) {
	broken := 0
	for i, a := range t.Attempts {
		c.require(int(a.Number) == i+1, "attempt %d of %s has number %d", i+1, t.Id, a.Number)
		running := t.State == Running && i == len(t.Attempts)-1
		c.require(running == (a.State == AttemptActive), "%s is %s, but attempt %d is %s", t.Id, name(t.State), a.Number, a.State)
		c.require(a.Worker != "" && a.Implementation != "" && a.StartedAt != nil, "attempt %d of %s does not say who made it, how, and when", a.Number, t.Id)
		explained := a.State == AttemptActive || a.State == AttemptSucceeded || a.State == AttemptHandedOff
		c.require(explained == (a.Explanation == ""), "attempt %d of %s is %s, and explains %q", a.Number, t.Id, a.State, a.Explanation)
		c.require((a.State == AttemptActive) == (a.EndedAt == nil), "attempt %d of %s has the wrong end", a.Number, t.Id)
		if a.State == AttemptFailed || a.State == AttemptExpired {
			broken++
		}
	}
	c.require(t.State != Running || len(t.Attempts) > 0, "%s runs without an attempt", t.Id)
	c.require(broken <= maxAttempts, "%s broke %d attempts", t.Id, broken)
	c.require(broken < maxAttempts || final(t.State), "%s goes on after %d broken attempts", t.Id, broken)
}

// checkDependencies requires that bindings name siblings, that nothing starts
// before its dependencies succeed, and that nothing waits without a reason.
func (c *checker) checkDependencies(t *taskv1.Task) {
	unfinished, failed := 0, 0
	for _, b := range t.Bindings {
		dependency := c.after[task.Owner(t.Id)+"/"+b.From]
		if dependency == nil || strings.Contains(b.From, "/") {
			c.require(false, "%s depends on %q, which is not a sibling", t.Id, b.From)
			return
		}
		switch dependency.State {
		case Succeeded:
		case Failed, Cancelled:
			failed++
		default:
			unfinished++
		}
	}
	switch t.State {
	case Blocked:
		c.require(failed == 0, "%s still waits, although a dependency failed", t.Id)
		c.require(unfinished > 0 || !known(t), "%s still waits, although its dependencies are done", t.Id)
	case Ready, Running, HandedOff, Succeeded:
		c.require(failed+unfinished == 0, "%s is %s before its dependencies succeeded", t.Id, name(t.State))
	}
}

// known reports whether this program has the version of a task's contract.
// Otherwise another server must go on with the task.
func known(t *taskv1.Task) bool {
	wanted, err := contract.Find(t.Contract)
	return err == nil && wanted.Version == t.ContractVersion
}

// checkOwnership requires that owners outlive their descendants, that a child
// has no effect its owner lacks, and that handoffs go to a child that returns
// the same type.
func (c *checker) checkOwnership(t *taskv1.Task) {
	own, _ := contract.Find(t.Contract)
	if id := task.Owner(t.Id); id != "" {
		owner := c.after[id]
		if owner == nil {
			c.require(false, "%s has no owner", t.Id)
			return
		}
		c.require(!final(owner.State) || final(t.State), "%s is unfinished, but its owner has ended", t.Id)
		c.require(t.CapMicrodollars == 0, "%s has a cap, but is not a root", t.Id)
		if allowed, err := contract.Find(owner.Contract); err == nil && known(owner) && known(t) {
			for _, effect := range own.Effects {
				c.require(slices.Contains(allowed.Effects, effect), "%s can %s, but its owner cannot", t.Id, effect)
			}
		}
	}
	c.require(t.State != HandedOff || t.HandedOffTo != "", "%s handed off to nobody", t.Id)
	if t.HandedOffTo == "" {
		return
	}
	child := c.after[t.HandedOffTo]
	if child == nil || task.Owner(child.Id) != t.Id {
		c.require(false, "%s handed off to %q, which is not its child", t.Id, t.HandedOffTo)
		return
	}
	c.checkUnneeded(t, child)
	c.require(t.State != HandedOff || !final(child.State) || child.State == Succeeded && !known(t), "%s is done, but %s has not taken its outcome", child.Id, t.Id)
	if offered, err := contract.Find(child.Contract); err == nil && known(child) && known(t) {
		c.require(offered.Output == own.Output, "%s handed off to %s, which returns another type", t.Id, child.Id)
	}
}

// checkUnneeded requires that once a task has handed off, only the child that
// took over and what it depends on go on.
func (c *checker) checkUnneeded(t, heir *taskv1.Task) {
	needed := []*taskv1.Task{heir}
	for i := 0; i < len(needed); i++ {
		for _, b := range needed[i].Bindings {
			if d := c.after[t.Id+"/"+b.From]; d != nil && !slices.Contains(needed, d) {
				needed = append(needed, d)
			}
		}
	}
	for _, other := range c.after {
		if task.Owner(other.Id) == t.Id && !slices.Contains(needed, other) {
			c.require(final(other.State), "%s goes on, although %s handed off without it", other.Id, t.Id)
		}
	}
}

// checkCycles requires that no task waits for itself, however indirectly.
func (c *checker) checkCycles(tasks []*taskv1.Task) {
	const open, done = 1, 2
	seen := map[string]int{}
	var visit func(id string)
	visit = func(id string) {
		t := c.after[id]
		if t == nil || seen[id] == done {
			return
		}
		if seen[id] == open {
			c.require(false, "%s waits for itself", id)
			return
		}
		seen[id] = open
		for _, b := range t.Bindings {
			visit(task.Owner(id) + "/" + b.From)
		}
		visit(t.HandedOffTo)
		seen[id] = done
	}
	for _, t := range tasks {
		visit(t.Id)
	}
}

// checkBudget requires that commitments stay under the cap. The rules cannot
// stop an attempt from spending more than it reserved, so such an excess is
// allowed on top.
func (c *checker) checkBudget(tasks []*taskv1.Task) {
	var limit, committed, excess int64
	for _, t := range tasks {
		limit = sum(limit, t.CapMicrodollars)
		for _, a := range t.Attempts {
			cost := a.ReservedMicrodollars
			if a.Usage != nil {
				cost = a.Usage.Microdollars
				excess = sum(excess, max(0, cost-a.ReservedMicrodollars))
			}
			if a.State == AttemptActive {
				cost = max(cost, a.ReservedMicrodollars) // It may spend more yet.
			}
			committed = sum(committed, cost)
		}
	}
	for _, t := range tasks {
		price := t.UnaffordableMicrodollars
		c.require(price == 0 || t.State == Ready && price > limit-committed, "%s is %s, and waits for %d although %d is left", t.Id, name(t.State), price, limit-committed)
	}
	c.require(committed <= sum(limit, excess), "%d is committed, but the cap is %d", committed, limit)
}

// sum adds amounts that are not negative. It stops at the largest number.
func sum(a, b int64) int64 {
	if a > math.MaxInt64-b {
		return math.MaxInt64
	}
	return a + b
}

func final(state taskv1.State) bool {
	return state == Succeeded || state == Failed || state == Cancelled
}
