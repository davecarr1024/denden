package worktest_test

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	testingv1 "github.com/davecarr1024/denden/gen/denden/testing/v1"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

func echo() work.Implementation {
	return work.Implement(worktest.Look, "echo", "1", func(_ context.Context, _ *work.Task, in *testingv1.LookRequest) (work.Result[*testingv1.Note], error) {
		return work.Return(worktest.Note(in.Topic))
	})
}

func ask(o *worktest.Office) work.Handle[*testingv1.Note] {
	return worktest.Ask(o, "asked", worktest.Look, &testingv1.LookRequest{Topic: "moss"})
}

func TestAWorkerFulfilsWhatIsAsked(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		o := worktest.Simulated(t, time.Second)
		asked := ask(o)
		w := o.Worker("w", echo()).Start()

		o.ExpectNote(asked, "moss")

		if !proto.Equal(o.Ended(asked.ID), o.Task(asked.ID)) || !w.Running() {
			t.Error("the task or the worker changed after the task had ended")
		}
		w.Stop()
		w.Wait()
		if w.Running() {
			t.Error("the worker still runs")
		}
	})
}

func TestASimulatedLeaseExpires(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		o := worktest.Simulated(t, time.Second)
		asked := ask(o)
		offer := &taskv1.Offer{Contract: worktest.Look.Name, ContractVersion: worktest.Look.Version, Implementation: "none", ImplementationVersion: "1"}
		if _, err := o.Tasks.Claim(t.Context(), connect.NewRequest(&taskv1.ClaimRequest{Worker: "silent", Offers: []*taskv1.Offer{offer}})); err != nil {
			t.Fatal(err)
		}
		o.ExpectAttempts(asked.ID, taskv1.AttemptState_ATTEMPT_STATE_ACTIVE)
		<-time.After(time.Second)
		o.ExpectAttempts(asked.ID, taskv1.AttemptState_ATTEMPT_STATE_EXPIRED)
	})
}

func TestFaultsApplyToOneCallEach(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		o := worktest.Simulated(t, time.Second)
		get := func() error {
			_, err := o.Tasks.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: "asked"}))
			return err
		}
		o.Tasks.Next("Submit", worktest.AnswerLost)
		o.Tasks.Next("Get", worktest.Unavailable, worktest.Refused(connect.CodeAborted))

		_, err := work.Submit(t.Context(), o.Client(), "asked", worktest.Look, &testingv1.LookRequest{})

		if got := connect.CodeOf(err); got != connect.CodeUnavailable {
			t.Errorf("submit returned %v, want unavailable", err)
		}
		if err := get(); connect.CodeOf(err) != connect.CodeUnavailable {
			t.Errorf("the first call returned %v, want unavailable", err)
		}
		if err := get(); connect.CodeOf(err) != connect.CodeAborted {
			t.Errorf("the second call returned %v, want aborted", err)
		}
		if err := get(); err != nil {
			t.Errorf("the third call returned %v, but the lost submission took effect", err)
		}
		if calls := o.Tasks.Calls("Get"); calls != 3 {
			t.Errorf("counted %d calls, want 3", calls)
		}

		o.Tasks.Next("Get", worktest.Unavailable)
		o.Tasks.Repair("Get")
		if err := get(); err != nil {
			t.Errorf("a repaired call returned %v", err)
		}
	})
}

func TestWrongExpectationsFail(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name   string
		expect func(*worktest.Office)
		want   string
	}{
		{"another value", func(o *worktest.Office) { o.ExpectNote(ask(o), "fern") }, `asked returned "moss", want "fern"`},
		{"other attempts", func(o *worktest.Office) { o.ExpectAttempts(o.Ended(ask(o).ID).Id) }, "attempts at asked are [ATTEMPT_STATE_SUCCEEDED], want []"},
		{"a task that never ends", func(o *worktest.Office) {
			o.Tasks.Next("Claim", worktest.Times(1e4, worktest.Unavailable)...)
			o.Ended(ask(o).ID)
		}, "waited 30s for asked to be ended; last seen: "},
		{"a missing task", func(o *worktest.Office) { o.Task("missing") }, "not_found: missing"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				fake := &fakeTest{TB: t}
				done := make(chan bool)
				go func() {
					defer close(done)
					o := worktest.Simulated(fake, time.Second)
					o.Worker("w", echo()).Start()
					test.expect(o)
				}()
				<-done
				if err := errors.Join(fake.failures...); err == nil || !strings.Contains(err.Error(), test.want) {
					t.Errorf("failed with %v, want %q", err, test.want)
				}
			})
		})
	}
}

// fakeTest stands in for a test, so that its failures can be inspected. Its
// cleanup runs with that of the real test.
type fakeTest struct {
	testing.TB
	failures []error
}

func (*fakeTest) Helper()             {}
func (*fakeTest) Failed() bool        { return false }
func (*fakeTest) Logf(string, ...any) {}
func (f *fakeTest) Errorf(format string, args ...any) {
	f.failures = append(f.failures, fmt.Errorf(format, args...))
}
func (f *fakeTest) Fatal(args ...any) { f.Fatalf("%s", fmt.Sprint(args...)) }
func (f *fakeTest) Fatalf(format string, args ...any) {
	f.Errorf(format, args...)
	runtime.Goexit()
}
