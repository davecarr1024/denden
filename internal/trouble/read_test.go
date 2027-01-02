package trouble

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/task"
)

// board lists its requests as the scheduler does, the one that changed last first.
type board struct {
	taskv1connect.TaskServiceClient
	t        *testing.T
	at       time.Time
	requests [][]*taskv1.Task
	// sent counts the tasks of the lists that are not of ready ones.
	sent int
	// fails is the list that fails, counted from now.
	fails int
}

func (b *board) List(_ context.Context, q *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	if b.fails--; b.fails == 0 {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("no list"))
	}
	all := slices.Concat(b.requests...)
	if q.Msg.State == taskv1.State_STATE_READY {
		all = slices.DeleteFunc(all, func(t *taskv1.Task) bool { return t.State != taskv1.State_STATE_READY })
	} else {
		all = all[:min(len(all), int(q.Msg.Limit))]
		b.sent += len(all)
	}
	sent := &taskv1.ListResponse{Tasks: all, ReadAt: timestamppb.New(b.at)}
	return connect.NewResponse(proto.CloneOf(sent)), nil
}

// add has a request with so many tasks be the one that changed last.
func (b *board) add(root string, tasks int) {
	made := []*taskv1.Task{{Id: root, State: taskv1.State_STATE_SUCCEEDED}}
	for i := 1; i < tasks; i++ {
		made = append(made, &taskv1.Task{Id: fmt.Sprintf("%s/%d", root, i), State: taskv1.State_STATE_SUCCEEDED})
	}
	b.requests = slices.Insert(b.requests, 0, made)
}

// touch changes the last task of a request, which then is the one that changed last.
func (b *board) touch(root, explanation string) {
	i := slices.IndexFunc(b.requests, func(tasks []*taskv1.Task) bool { return tasks[0].Id == root })
	tasks := b.requests[i]
	last := tasks[len(tasks)-1]
	last.Attempts = append(last.Attempts, &taskv1.Attempt{Explanation: explanation})
	b.requests = slices.Insert(slices.Delete(b.requests, i, i+1), 0, tasks)
}

// look reads a minute after the last time, and expects what a service that has just
// started reads. It returns how many tasks were sent for it.
func (b *board) look(s *Service) int {
	b.t.Helper()
	b.at, b.sent = b.at.Add(time.Minute), 0
	got, at, err := s.read(b.t.Context())
	if err != nil {
		b.t.Fatal(err)
	}
	sent := b.sent
	want, _, err := (&Service{tasks: b}).read(b.t.Context())
	if err != nil {
		b.t.Fatal(err)
	}
	if !at.Equal(b.at) {
		b.t.Errorf("read at %v, want %v", at, b.at)
	}
	if !slices.EqualFunc(got, want, func(x, y *taskv1.Task) bool { return proto.Equal(x, y) }) {
		b.t.Errorf("read %d tasks that are not the %d that there are", len(got), len(want))
	}
	return sent
}

// newBoard has more tasks than a look goes by.
func newBoard(t *testing.T) (*board, *Service) {
	t.Helper()
	b := &board{t: t, at: time.Unix(10_000_000, 0)}
	for i := range 300 {
		b.add(fmt.Sprintf("ask-%d", i), 7)
	}
	return b, &Service{tasks: b}
}

func TestALookReadsOnlyWhatChangedSinceTheLast(t *testing.T) {
	t.Parallel()
	b, s := newBoard(t)
	// Only the third can know that nothing was stored late.
	for range 2 {
		if sent := b.look(s); sent < looked {
			t.Errorf("sent %d at the start", sent)
		}
	}
	quiet := func(when string) {
		t.Helper()
		if sent := b.look(s); sent != firstRead {
			t.Errorf("sent %d %s", sent, when)
		}
	}
	quiet("with nothing new")
	b.touch("ask-20", "late")
	quiet("after an old request changed")
	b.requests[0] = append(b.requests[0], &taskv1.Task{Id: "ask-20/new"})
	quiet("after it got another task")
	// Longer than the first list.
	b.add("ask-long", 3*firstRead)
	if sent := b.look(s); sent <= firstRead || sent >= looked {
		t.Errorf("sent %d for a long request", sent)
	}
	b.touch("ask-long", "cut off at the end of the first list")
	b.look(s)
}

func TestALookFindsAChangeThatWasStoredAfterALaterOne(t *testing.T) {
	t.Parallel()
	b, s := newBoard(t)
	b.look(s)
	b.look(s)
	b.look(s)
	// The change of ask-7 is numbered before the one of ask-9, and stored after it.
	b.touch("ask-9", "stored first")
	b.look(s)
	b.touch("ask-7", "stored late")
	b.requests[0], b.requests[1] = b.requests[1], b.requests[0]
	b.look(s)
}

func TestAFailedLookLosesNothing(t *testing.T) {
	t.Parallel()
	for fails := 1; fails <= 2; fails++ {
		b, s := newBoard(t)
		for range 3 {
			b.look(s)
		}
		b.touch("ask-20", "before the failure")
		b.fails, b.at = fails, b.at.Add(time.Minute)
		if _, _, err := s.read(t.Context()); err == nil || strings.Contains(err.Error(), "no list") {
			t.Errorf("list %d: %v", fails, err)
		}
		b.touch("ask-21", "after it")
		b.look(s)
	}
}

func TestAReadyTaskIsAsTheListOfReadyOnesHasIt(t *testing.T) {
	t.Parallel()
	b, s := newBoard(t)
	old := b.requests[250][3]
	old.State = taskv1.State_STATE_READY
	b.requests[290][3].State = taskv1.State_STATE_READY // More than a look goes by came after it.
	for range 3 {
		b.look(s)
	}
	// The month's budget ran out, which changes no request.
	old.MonthlyHeldMicrodollars = 5
	tasks, _, err := s.read(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(tasks, func(t *taskv1.Task) bool { return t.Id == old.Id })
	if tasks[i].MonthlyHeldMicrodollars != 5 {
		t.Error("the hold is not seen")
	}
	if last := tasks[len(tasks)-1]; len(tasks) != looked+1 || last.Id != b.requests[290][3].Id {
		t.Errorf("read %d tasks, the last one %s", len(tasks), last.Id)
	}
}

func TestLargeValuesAreNotKept(t *testing.T) {
	t.Parallel()
	pack := func(m proto.Message) *anypb.Any {
		packed, err := anypb.New(m)
		if err != nil {
			t.Fatal(err)
		}
		return packed
	}
	review := pack(&reviewv1.ReviewChangeRequest{})
	asked, patch := pack(&changev1.DevelopChangeRequest{}), pack(&changev1.Patch{Diff: "much"})
	value := func(of *anypb.Any) *taskv1.Outcome { return &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: of}} }
	failed := &taskv1.Outcome{Kind: &taskv1.Outcome_Failure{Failure: &taskv1.Failure{Explanation: "no"}}}
	developed := value(pack(&changev1.Developed{}))
	for _, test := range []struct{ of, want *taskv1.Task }{
		{&taskv1.Task{Id: "ask-1", Input: asked, CompleteInput: asked, Outcome: developed}, &taskv1.Task{Id: "ask-1", Input: asked, Outcome: developed}},
		{&taskv1.Task{Id: "ask-1", Input: patch, Outcome: value(patch)}, &taskv1.Task{Id: "ask-1"}},
		{&taskv1.Task{Id: "ask-1/write", Input: asked, Outcome: developed}, &taskv1.Task{Id: "ask-1/write"}},
		{&taskv1.Task{Id: "ask-1/review", Input: review}, &taskv1.Task{Id: "ask-1/review", Input: review}},
		{&taskv1.Task{Id: "ask-1/write", Input: asked, Outcome: failed}, &taskv1.Task{Id: "ask-1/write", Outcome: failed}},
	} {
		if got := needed(test.of); !proto.Equal(got, test.want) {
			t.Errorf("%s: got %v, want %v", task.Root(test.of.Id), got, test.want)
		}
	}
}
