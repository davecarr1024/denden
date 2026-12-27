package task_test

import (
	"flag"
	"fmt"
	"math/rand/v2"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	testingv1 "github.com/davecarr1024/denden/gen/denden/testing/v1"
	"github.com/davecarr1024/denden/internal/task"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

const usualTrees = 100

var trees = flag.Uint64("trees", usualTrees, "how many random trees to try")

// TestRandomTrees drives many trees with random commands, crashed workers, lost
// answers, repeats, and clock jumps. The harness checks its promises after each
// command. Then every worker behaves, and every task must end. To replay one
// tree: go test ./internal/task -run 'TestRandomTrees/all/seed=17$'
// To try many more: go test ./internal/task -run TestRandomTrees -trees 20000
func TestRandomTrees(t *testing.T) {
	t.Parallel()
	const commands, kinds = 120, 16
	var mu sync.Mutex
	finished, seen := uint64(0), map[string]bool{}
	t.Run("all", func(t *testing.T) {
		for seed := range *trees {
			t.Run(fmt.Sprintf("seed=%d", seed), func(t *testing.T) {
				t.Parallel()
				s := runChaos(t, rand.New(rand.NewPCG(seed, 0)), commands)
				mu.Lock()
				defer mu.Unlock()
				finished++
				for _, move := range s.History() {
					seen[move.From.String()+" -> "+move.To.String()] = true
				}
			})
		}
	})
	// The harness refuses changes of state that are not in the design. If some
	// that are never happen, this test has stopped being thorough.
	if finished == *trees && finished >= usualTrees && len(seen) != kinds {
		t.Errorf("reached %d kinds of transition, want %d: %v", len(seen), kinds, seen)
	}
}

func FuzzTrees(f *testing.F) {
	f.Add([]byte("a job"), uint8(40))
	f.Fuzz(func(t *testing.T, choices []byte, commands uint8) {
		runChaos(t, rand.New(&tape{choices: choices, rest: rand.NewPCG(1, 2)}), int(commands))
	})
}

// tape lets the fuzzer make the random choices, one byte each, until it runs
// out of them.
type tape struct {
	choices []byte
	rest    rand.Source
}

func (t *tape) Uint64() uint64 {
	if len(t.choices) == 0 {
		return t.rest.Uint64()
	}
	choice := t.choices[0]
	t.choices = t.choices[1:]
	return uint64(choice) * 0x0101010101010101
}

type chaos struct {
	*tt.Scheduler
	t      *testing.T
	r      *rand.Rand
	calm   bool            // whether the root's worker is reliable, so that the tree can grow
	leases []*taskv1.Lease // every lease ever given, including those that are over
}

func runChaos(t *testing.T, r *rand.Rand, commands int) *tt.Scheduler {
	c := &chaos{Scheduler: tt.New(t), t: t, r: r, calm: r.IntN(3) > 0}
	for range r.IntN(3) {
		c.StoreView(pick(r, tt.Look("0"), tt.Draft("0"), tt.Draft("1")), tt.Note("reused"))
	}
	c.Submit("job", tt.Study("0").Cap(int64(r.IntN(4)*20)))
	for range commands {
		if r.IntN(4) == 0 {
			c.jump()
			continue
		}
		c.send(c.command())
	}

	// From now on, workers behave. People and money are still missing.
	c.behave(10)
	for _, stuck := range c.Tasks() {
		if !task.Final(stuck.State) && !c.excused(stuck) {
			t.Fatalf("%s is %s, and nobody can help it", stuck.Id, stuck.State)
		}
	}
	// Now people answer, and there is a way to do the rest for free.
	for busy := true; busy; {
		busy = c.behave(0)
		for _, t := range c.Tasks() {
			if t.Human && c.Task(t.Id).State == tt.Ready {
				c.Answer(t.Id, "dave", tt.Yes)
				busy = true
			}
		}
	}
	for _, stuck := range c.Tasks() {
		if !task.Final(stuck.State) {
			t.Fatalf("%s is still %s", stuck.Id, stuck.State)
		}
	}
	return c.Scheduler
}

func pick[V any](r *rand.Rand, from ...V) V { return from[r.IntN(len(from))] }

// mostly picks one that is suitable, if there is one, but sometimes any other.
func mostly[V any](r *rand.Rand, from []V, suitable func(V) bool) V {
	var good []V
	for _, v := range from {
		if suitable(v) {
			good = append(good, v)
		}
	}
	if len(good) == 0 || r.IntN(6) == 0 {
		good = from
	}
	return pick(r, good...)
}

// key is mostly a key, but sometimes a path that must not work as one.
func (c *chaos) key() string {
	return pick(c.r, "a", "b", "c", "d", "e", "a", "b", "c", "d", "e", "a/b", "")
}

// work is something for a child of the given owner to do.
func (c *chaos) work(owner string) tt.Work {
	topic := pick(c.r, "0", "1")
	switch c.r.IntN(6) {
	case 0:
		return tt.Study(topic)
	case 1:
		return tt.Look(topic)
	case 2:
		return tt.Review(topic)
	case 3:
		return tt.Any(roll, &testingv1.RollRequest{Sides: 6})
	default:
		w := tt.Draft(topic)
		for range c.r.IntN(4) {
			from := mostly(c.r, c.Tasks(), func(t *taskv1.Task) bool {
				return task.Owner(t.Id) == owner && strings.HasPrefix(t.Contract, writing) && !t.Human
			})
			w = w.Fill(pick(c.r, "sources", "sources", "sources", "subject"), strings.TrimPrefix(from.Id, owner+"/"))
		}
		return w
	}
}

func (c *chaos) value() proto.Message {
	return pick[proto.Message](c.r, tt.Note("0"), tt.Note("0"), tt.Note("1"), tt.Yes, &testingv1.RollResponse{Result: 4})
}

// why is a reason that a worker gives, which it sometimes forgets.
func (c *chaos) why() string { return pick(c.r, "it broke", "it broke", "it broke", "") }

// jump moves the clock a little, a lot, or to a moment when something changes.
func (c *chaos) jump() {
	d := time.Duration(c.r.IntN(5000)) * time.Millisecond
	if next, ok := c.next(); ok && c.r.IntN(3) == 0 {
		d = max(0, next-pick(c.r, 0, time.Nanosecond))
	} else if c.r.IntN(10) == 0 {
		d = time.Hour
	}
	if job := c.Task("job"); c.calm && job.State == tt.Running {
		c.Skip(min(d, 50*time.Second))
		c.Do(task.Renew{Lease: &taskv1.Lease{Task: "job", Attempt: int32(len(job.Attempts))}})
		return
	}
	c.Skip(d)
}

// next returns how long it is until a lease ends or a pause is over.
func (c *chaos) next() (time.Duration, bool) {
	var wait time.Duration
	for _, t := range c.Tasks() {
		at := t.NotBefore
		if t.State == tt.Running {
			at = t.Attempts[len(t.Attempts)-1].Deadline
		}
		if d := at.AsTime().Sub(c.Now()); at != nil && d > 0 && (wait == 0 || d < wait) {
			wait = d
		}
	}
	return wait, wait > 0
}

func (c *chaos) command() task.Command {
	target := mostly(c.r, c.Tasks(), func(t *taskv1.Task) bool { return t.State == tt.Ready })
	if c.r.IntN(3) == 0 || len(c.leases) == 0 {
		return c.claim(target, int64(c.r.IntN(4)*10*c.r.IntN(2)))
	}
	switch c.r.IntN(40) {
	case 0:
		return task.Cancel{Task: target.Id, Reason: "on a whim"}
	case 1, 2, 3:
		return task.Answer{Task: target.Id, By: "dave", ContractVersion: 1, Value: tt.Pack(pick(c.r, tt.Yes, tt.No))}
	case 4:
		return task.Expire{}
	}
	lease := mostly(c.r, c.leases, func(l *taskv1.Lease) bool {
		t := c.Task(l.Task)
		return t.State == tt.Running && int(l.Attempt) == len(t.Attempts)
	})
	choice := c.r.IntN(12)
	if lease.Task == "job" && c.r.IntN(20) > 0 {
		choice = c.r.IntN(8) // The end of the root ends everything, so put it off.
	}
	switch choice {
	case 0:
		return task.Renew{Lease: lease}
	case 1:
		reserved := c.Task(lease.Task).Attempts[lease.Attempt-1].ReservedMicrodollars
		return task.ReportUsage{Lease: lease, Usage: &taskv1.Usage{Microdollars: c.r.Int64N(reserved + 1)}}
	case 2, 3, 4, 5, 6, 7:
		return task.Submit{Request: c.work(lease.Task).Request(c.key(), lease)}
	}
	finish := &taskv1.FinishRequest{Lease: lease}
	switch c.r.IntN(9) {
	case 0, 8:
		finish.Result = &taskv1.FinishRequest_Failure{Failure: &taskv1.Failure{Reason: notPossible, Explanation: c.why()}}
	case 1:
		finish.Result = &taskv1.FinishRequest_RetryBecause{RetryBecause: c.why()}
	case 2:
		finish.Result = &taskv1.FinishRequest_Postpone{Postpone: &taskv1.Postponement{
			Delay: durationpb.New(time.Duration(c.r.IntN(3)) * time.Minute), WaitingFor: "a limit",
		}}
	case 3, 4, 5:
		finish.Result = &taskv1.FinishRequest_HandOffTo{HandOffTo: c.key()}
	default:
		finish.Result = &taskv1.FinishRequest_Value{Value: tt.Pack(c.value())}
	}
	return task.Finish{Request: finish}
}

func (c *chaos) claim(t *taskv1.Task, cost int64) task.Command {
	return task.Claim{Task: t.Id, Worker: "w", Offer: &taskv1.Offer{
		Contract: t.Contract, ContractVersion: t.ContractVersion, Implementation: "test", ImplementationVersion: "1", MaxMicrodollars: cost,
	}}
}

// send gives a command to the scheduler. Sometimes the answer is lost, so the
// sender repeats it, which must confirm the first answer and change nothing.
// Only a claim is different, because each one starts a new attempt.
func (c *chaos) send(command task.Command) {
	c.t.Helper()
	err := c.Try(command)
	claim, isClaim := command.(task.Claim)
	if isClaim && err == nil {
		c.leases = append(c.leases, &taskv1.Lease{Task: claim.Task, Attempt: int32(len(c.Task(claim.Task).Attempts))})
	}
	if err != nil || c.r.IntN(3) > 0 || isClaim {
		return
	}
	before := len(c.History())
	c.Do(command)
	if len(c.History()) != before {
		c.t.Fatalf("a repeated command moved a task")
	}
}

// behave lets workers do everything they can, and reports whether they did
// anything. A paid contract costs the given amount.
func (c *chaos) behave(cost int64) bool {
	c.t.Helper()
	worked := false
	for range 1000 {
		busy := false
		c.Do(task.Expire{})
		for _, t := range c.Tasks() {
			price := int64(0)
			if t.Contract == writing+"Study" {
				price = cost
			}
			if c.Task(t.Id).State == tt.Ready && c.Claimable(t.Id, price) == nil {
				c.fulfil(c.ClaimCosting(t.Id, price))
				busy, worked = true, true
			}
		}
		if busy {
			continue
		}
		wait, ok := c.next()
		if !ok {
			return worked
		}
		c.Advance(wait)
	}
	c.t.Fatal("the workers never ran out of work")
	return false
}

// fulfil finishes an attempt properly, directly or through a child.
func (c *chaos) fulfil(a *tt.Attempt) {
	t := c.Task(a.Lease.Task)
	if t.Contract == roll {
		a.Return(&testingv1.RollResponse{Result: 4})
		return
	}
	if len(c.Tasks()) < 30 && c.r.IntN(3) == 0 {
		a.Submit("x", tt.Draft("x"))
		a.Submit("y", tt.Draft("y").Fill("subject", "x"))
		a.HandOff("y")
		return
	}
	a.Return(tt.Note("behaved"))
}

// excused reports whether an unfinished task waits for a person or for money,
// by itself or through others. Nothing else may keep a task waiting.
func (c *chaos) excused(t *taskv1.Task) bool {
	switch t.State {
	case tt.Ready:
		return t.Human || t.Contract == writing+"Study" && c.Claimable(t.Id, 0) == nil && c.Claimable(t.Id, 10) != nil
	case tt.Blocked:
		waiting := false
		for _, b := range t.Bindings {
			dependency := c.Task(task.Owner(t.Id) + "/" + b.From)
			if dependency.State == tt.Succeeded {
				continue
			}
			if task.Final(dependency.State) || !c.excused(dependency) {
				return false
			}
			waiting = true
		}
		return waiting
	case tt.HandedOff:
		return c.excused(c.Task(t.HandedOffTo))
	default:
		return false
	}
}
