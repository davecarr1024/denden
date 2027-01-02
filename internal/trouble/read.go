package trouble

import (
	"context"
	"crypto/sha256"
	"fmt"
	"slices"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/task"
)

const (
	// looked bounds the tasks that one look goes by, the latest changed first.
	looked = 2000
	// firstRead is how many of them are read first.
	firstRead = 100
	// slow is longer than any change of a request takes to be stored.
	slow = 30 * time.Second
)

// reading is what a look read: the requests that changed last, the latest first.
type reading struct {
	at       time.Time
	requests []request
}

// request is a request with what the rules need of its tasks.
type request struct {
	root  string
	tasks []*taskv1.Task
	// sum tells whether anything of its tasks changed, and since is the look that first
	// saw them as they are.
	sum   [sha256.Size]byte
	since time.Time
}

// read returns the tasks that a look goes by, and when they were read: the ones that
// changed last, and all that are ready, as one can wait for long with nothing changing.
func (s *Service) read(ctx context.Context) ([]*taskv1.Task, time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	latest, err := s.latest(ctx)
	if err != nil {
		return nil, time.Time{}, err
	}
	s.last = latest
	waiting, err := s.list(ctx, &taskv1.ListRequest{State: taskv1.State_STATE_READY})
	if err != nil {
		return nil, time.Time{}, err
	}
	var tasks []*taskv1.Task
	for _, one := range latest.requests {
		tasks = append(tasks, one.tasks...)
	}
	tasks = tasks[:min(len(tasks), looked)]
	at := map[string]int{}
	for i, t := range tasks {
		at[t.Id] = i
	}
	for _, t := range waiting.Tasks {
		if i, known := at[t.Id]; known {
			tasks[i] = needed(t) // What holds it can change while its request does not.
		} else {
			tasks = append(tasks, needed(t))
		}
	}
	return tasks, latest.at, nil // Waiting is counted to the first of the reads.
}

// latest reads the requests that changed since the last look, and takes the others from
// there. It lists more and more until it reaches a request that is as it was. Whatever
// comes after that one changed before it, so it is as it was too.
//
// A change is numbered a moment before it is stored, and one with a higher number can be
// stored first. So only a request that was as it is for a while at the last look counts.
func (s *Service) latest(ctx context.Context) (reading, error) {
	before := map[string]request{}
	for _, one := range s.last.requests {
		before[one.root] = one
	}
	for limit := firstRead; ; limit *= 2 {
		limit = min(limit, looked)
		listed, err := s.list(ctx, &taskv1.ListRequest{LastChangedFirst: true, Limit: int32(limit)})
		if err != nil {
			return reading{}, err
		}
		found := reading{at: listed.ReadAt.AsTime()}
		all := limit == looked || len(listed.Tasks) < limit
		for rest := listed.Tasks; len(rest) > 0; {
			root := task.Root(rest[0].Id)
			end := slices.IndexFunc(rest, func(t *taskv1.Task) bool { return task.Root(t.Id) != root })
			if end < 0 {
				if end = len(rest); !all {
					break // The list may have cut it off.
				}
			}
			one, old := summed(root, rest[:end], found.at), before[root]
			rest = rest[end:]
			if one.sum == old.sum {
				one.since = old.since
			}
			found.requests = append(found.requests, one)
			if !all && one.sum == old.sum && s.last.at.Sub(old.since) >= slow {
				found.requests = append(found.requests, s.last.without(found.requests)...)
				return found, nil
			}
		}
		if all {
			return found, nil
		}
	}
}

// without returns the requests of a reading that are not among these, as far as the rules
// can still go by them when these come first.
func (r reading) without(these []request) (left []request) {
	known, count := map[string]bool{}, 0
	for _, one := range these {
		known[one.root] = true
		count += len(one.tasks)
	}
	for _, one := range r.requests {
		if !known[one.root] && count < looked {
			left = append(left, one)
			count += len(one.tasks)
		}
	}
	return left
}

func (s *Service) list(ctx context.Context, which *taskv1.ListRequest) (*taskv1.ListResponse, error) {
	listed, err := s.tasks.List(ctx, connect.NewRequest(which))
	if err != nil {
		// Only the code: the error can hold the server's address, and it is logged.
		return nil, fmt.Errorf("list tasks: %s", connect.CodeOf(err))
	}
	return listed.Msg, nil
}

// summed makes a request of its tasks.
func summed(root string, tasks []*taskv1.Task, at time.Time) request {
	one, sum := request{root: root, since: at}, sha256.New()
	for _, t := range tasks {
		// What cannot be encoded was not decoded either.
		encoded, _ := proto.MarshalOptions{Deterministic: true}.Marshal(t)
		part := sha256.Sum256(encoded)
		_, _ = sum.Write(part[:])
		one.tasks = append(one.tasks, needed(t))
	}
	one.sum = [sha256.Size]byte(sum.Sum(nil))
	return one
}

// needed is a task with only what the rules read, because its values can be large. A rule
// that reads more has to add it here.
func needed(t *taskv1.Task) *taskv1.Task {
	kept := &taskv1.Task{
		Id: t.Id, Contract: t.Contract, ContractVersion: t.ContractVersion, Human: t.Human, State: t.State,
		Attempts: t.Attempts, NotBefore: t.NotBefore, WaitingFor: t.WaitingFor, SubmittedAt: t.SubmittedAt,
		UnaffordableMicrodollars: t.UnaffordableMicrodollars, MonthlyHeldMicrodollars: t.MonthlyHeldMicrodollars,
	}
	if failure := t.GetOutcome().GetFailure(); failure != nil {
		kept.Outcome = t.Outcome
	}
	// The review inside a change can make up for a lost one.
	if t.Input.MessageIs(&reviewv1.ReviewChangeRequest{}) {
		kept.Input = t.Input
	}
	if t.Id != task.Root(t.Id) {
		return kept
	}
	if t.GetOutcome().GetValue().MessageIs(&changev1.Developed{}) {
		kept.Outcome = t.Outcome
	}
	if t.Input.MessageIs(&changev1.DevelopChangeRequest{}) || t.Input.MessageIs(&proposalv1.ProposeRequest{}) {
		kept.Input = t.Input
	}
	return kept
}
