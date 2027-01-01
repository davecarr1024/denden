// Package worktest runs workers inside a test, against a real server or against
// the task rules in memory. A test says what each worker can do, asks for work,
// and says what it expects.
package worktest

import (
	"context"
	"fmt"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	testingv1 "github.com/davecarr1024/denden/gen/denden/testing/v1"
	"github.com/davecarr1024/denden/internal/config"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/task"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	"github.com/davecarr1024/denden/internal/work"
)

// Limit is how long anything a test waits for may take.
const Limit = 30 * time.Second

const (
	poll  = 20 * time.Millisecond
	grace = 100 * time.Millisecond
)

// Contracts for tests. Study may submit Look and Draft, and all three return a
// Note. A value of Look or Draft is reused when the same input is asked for
// again; a value of Study or Roll never is.
var (
	Study = contract.Must[*testingv1.StudyRequest, *testingv1.Note]("denden.testing.v1.WritingService.Study")
	Look  = contract.Must[*testingv1.LookRequest, *testingv1.Note]("denden.testing.v1.WritingService.Look")
	Draft = contract.Must[*testingv1.DraftRequest, *testingv1.Note]("denden.testing.v1.WritingService.Draft")
	Roll  = contract.Must[*testingv1.RollRequest, *testingv1.RollResponse]("denden.testing.v1.ArithmeticService.Roll")
)

// Office is a scheduler and the workers that a test gives it.
type Office struct {
	// Tasks calls the scheduler. A test can make its calls go wrong.
	Tasks *Faulty
	// Logs holds what the workers have logged.
	Logs *servertest.Logs
	// URL is the address of a real server.
	URL string

	t testing.TB
}

// Real returns an office with a real server and its own database.
func Real(t testing.TB, lease time.Duration, settings ...map[string]string) *Office {
	t.Helper()
	server := servertest.Start(t, dbtest.URL(dbtest.New(t)), append(settings, map[string]string{config.Lease: lease.String()})...)
	office := newOffice(t, server.Tasks)
	office.URL = server.URL
	return office
}

// Simulated returns an office whose scheduler applies the real rules in memory.
// It suits tests with synctest, whose clock it follows. The contracts named last are for a
// person to fulfil.
func Simulated(t testing.TB, lease time.Duration, human ...string) *Office {
	t.Helper()
	return newOffice(t, &memory{lease: lease, human: human, trees: map[string]*task.Tree{}})
}

func newOffice(t testing.TB, tasks taskv1connect.TaskServiceClient) *Office {
	o := &Office{Tasks: &Faulty{TaskServiceClient: tasks}, Logs: &servertest.Logs{}, t: t}
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("worker logs:\n%s", o.Logs)
		}
	})
	return o
}

// Client asks for root tasks that may spend nothing.
func (o *Office) Client() work.Client { return work.Client{Tasks: o.Tasks} }

// Ask submits a root task.
func Ask[In, Out proto.Message](o *Office, key string, c contract.Contract[In, Out], input In) work.Handle[Out] {
	o.t.Helper()
	handle, err := work.Submit(o.t.Context(), o.Client(), key, c, input)
	if err != nil {
		o.t.Fatal(err)
	}
	return handle
}

// Await returns the value of a task, or the error its caller would see.
func Await[Out proto.Message](o *Office, handle work.Handle[Out]) (Out, error) {
	return AwaitWithin(o, Limit, handle)
}

// AwaitWithin is Await for a task whose many steps take longer than one may.
func AwaitWithin[Out proto.Message](o *Office, limit time.Duration, handle work.Handle[Out]) (Out, error) {
	ctx, cancel := context.WithTimeout(o.t.Context(), limit)
	defer cancel()
	return work.Await(ctx, o.Client(), handle)
}

// ExpectNote waits for a task to return a Note with this text.
func (o *Office) ExpectNote(handle work.Handle[*testingv1.Note], want string) {
	o.t.Helper()
	note, err := Await(o, handle)
	if err != nil {
		o.t.Fatal(err)
	}
	if note.Text != want {
		o.t.Errorf("%s returned %q, want %q", handle.ID, note.Text, want)
	}
}

// Task returns a task as it is now.
func (o *Office) Task(id string) *taskv1.Task {
	o.t.Helper()
	response, err := o.Tasks.TaskServiceClient.Get(o.t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: id}))
	if err != nil {
		o.t.Fatal(err)
	}
	return response.Msg.Task
}

// Until waits for a task to be as described, and returns it.
func (o *Office) Until(id, what string, holds func(*taskv1.Task) bool) *taskv1.Task {
	o.t.Helper()
	var found *taskv1.Task
	eventually.Within(o.t, Limit, id+" to be "+what, func() error {
		response, err := o.Tasks.TaskServiceClient.Get(o.t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: id}))
		if err != nil {
			return err
		}
		found = response.Msg.Task
		if !holds(found) {
			return fmt.Errorf("%v", found)
		}
		return nil
	})
	return found
}

// Ended waits for a task to reach a final state, and returns it.
func (o *Office) Ended(id string) *taskv1.Task {
	o.t.Helper()
	return o.Until(id, "ended", func(t *taskv1.Task) bool { return task.Final(t.State) })
}

// ExpectAttempts checks how every attempt at a task has gone.
func (o *Office) ExpectAttempts(id string, want ...taskv1.AttemptState) []*taskv1.Attempt {
	o.t.Helper()
	attempts := o.Task(id).Attempts
	got := make([]taskv1.AttemptState, len(attempts))
	for i, attempt := range attempts {
		got[i] = attempt.State
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		o.t.Fatalf("attempts at %s are %v, want %v", id, got, want)
	}
	return attempts
}

// Answer waits until a task waits for a person, and answers it.
func (o *Office) Answer(id string, version int32, answer func(*taskv1.Task) proto.Message) error {
	o.t.Helper()
	waiting := o.Until(id, "waiting for a person", func(t *taskv1.Task) bool { return t.Human && t.State == taskv1.State_STATE_READY })
	value, err := anypb.New(answer(waiting))
	if err != nil {
		return err
	}
	_, err = o.Tasks.Answer(o.t.Context(), connect.NewRequest(&taskv1.AnswerRequest{Id: id, By: "a person", ContractVersion: version, Value: value}))
	return err
}

// Cancel stops a task and everything below it.
func (o *Office) Cancel(id string) {
	o.t.Helper()
	if _, err := o.Tasks.Cancel(o.t.Context(), connect.NewRequest(&taskv1.CancelRequest{Id: id, Reason: "test"})); err != nil {
		o.t.Fatal(err)
	}
}

// Worker is a worker in an office. Its settings may be changed before Start.
type Worker struct {
	*work.Worker

	t       testing.TB
	stop    context.CancelFunc
	stopped chan struct{}
}

// Worker returns a worker that has not started. It has one slot, so that a test
// which needs more must say so.
func (o *Office) Worker(name string, implementations ...work.Implementation) *Worker {
	w := work.NewWorker(name, o.Tasks, o.Logs.Logger(), implementations...)
	w.Slots, w.Poll, w.Pause, w.Grace = 1, poll, poll, grace
	return &Worker{Worker: w, t: o.t, stopped: make(chan struct{})}
}

// Start runs the worker until Stop, or until the test ends.
func (w *Worker) Start() *Worker {
	w.t.Helper()
	ctx, stop := context.WithCancel(context.Background())
	w.stop = stop
	go func() {
		defer close(w.stopped)
		w.Run(ctx)
	}()
	w.t.Cleanup(w.Wait)
	w.t.Cleanup(w.Stop)
	return w
}

// Stop tells the worker to stop, but does not wait for it.
func (w *Worker) Stop() { w.stop() }

// Wait waits for the worker to stop.
func (w *Worker) Wait() {
	w.t.Helper()
	eventually.Receive(w.t, Limit, w.Name+" to stop", w.stopped)
}

// Running reports whether the worker has yet to stop.
func (w *Worker) Running() bool {
	select {
	case <-w.stopped:
		return false
	default:
		return true
	}
}

// Note is the value that most of these contracts promise.
func Note(text string) *testingv1.Note { return &testingv1.Note{Text: text} }
