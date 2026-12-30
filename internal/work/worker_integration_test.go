//go:build integration

package work_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	testingv1 "github.com/davecarr1024/denden/gen/denden/testing/v1"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

const (
	// longLease never expires during a test.
	longLease = time.Minute
	// renewedLease leaves time for its renewals even on a busy machine.
	renewedLease = 3 * time.Second
	// shortLease expires soon, because its worker cannot renew it.
	shortLease = time.Second
)

// fail is a permanent failure of the work itself.
func fail(why string) error {
	return &work.Failure{Reason: taskv1.Reason_REASON_INSUFFICIENT_INFORMATION, Explanation: why}
}

// pickyEcho fulfils Look by returning its topic, which must not be empty.
func pickyEcho() work.Implementation {
	return look(func(_ context.Context, _ *work.Task, in *testingv1.LookRequest) (noteResult, error) {
		if in.Topic == "" {
			return noteResult{}, fail("no topic")
		}
		return work.Return(worktest.Note(in.Topic))
	})
}

func TestAnotherAttemptFollowsOneThatBroke(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name  string
		broke func() (noteResult, error)
		want  string
	}{
		{"an error", func() (noteResult, error) { return noteResult{}, errors.New("bad\x00luck") }, "bad\x00luck"},
		{"a panic", func() (noteResult, error) { panic("bad luck") }, "the implementation panicked: bad luck"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			o := worktest.Real(t, longLease)
			asked := askLook(o, "asked")
			var runs atomic.Int32
			o.Worker("w", look(func(context.Context, *work.Task, *testingv1.LookRequest) (noteResult, error) {
				if runs.Add(1) == 1 {
					return test.broke()
				}
				return work.Return(worktest.Note("better"))
			})).Start()

			o.ExpectNote(asked, "better")
			attempts := o.ExpectAttempts(asked.ID, failed, succeeded)
			if attempts[0].Explanation != test.want {
				t.Errorf("explanation is %q, want %q", attempts[0].Explanation, test.want)
			}
		})
	}
}

func TestAFailureEndsATaskAtOnce(t *testing.T) {
	t.Parallel()
	o := worktest.Real(t, longLease)
	asked := worktest.Ask(o, "asked", worktest.Look, &testingv1.LookRequest{})
	o.Worker("w", pickyEcho()).Start()

	_, err := worktest.Await(o, asked)

	expectFailure(t, err, work.Failure{
		Reason: taskv1.Reason_REASON_INSUFFICIENT_INFORMATION, Explanation: "no topic", Task: asked.ID,
	})
	o.ExpectAttempts(asked.ID, failed)
}

func TestAValueThatIsTooLargeBreaksTheAttempt(t *testing.T) {
	t.Parallel()
	for name, size := range map[string]int{"to store": 2 << 20, "to send": 5 << 20} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o := worktest.Real(t, longLease)
			asked := askLook(o, "asked")
			var runs atomic.Int32
			o.Worker("w", look(func(context.Context, *work.Task, *testingv1.LookRequest) (noteResult, error) {
				if runs.Add(1) == 1 {
					return work.Return(worktest.Note(strings.Repeat("a", size)))
				}
				return work.Return(worktest.Note("brief"))
			})).Start()

			o.ExpectNote(asked, "brief")
			o.ExpectAttempts(asked.ID, failed, succeeded)
		})
	}
}

func TestAPostponementUsesNoAttempt(t *testing.T) {
	t.Parallel()
	o := worktest.Real(t, longLease)
	asked := askLook(o, "asked")
	var runs atomic.Int32
	o.Worker("w", look(func(context.Context, *work.Task, *testingv1.LookRequest) (noteResult, error) {
		// This is more often than a task may break.
		if runs.Add(1) <= 4 {
			return noteResult{}, &work.Postponement{Delay: time.Millisecond, WaitingFor: "the limit to reset"}
		}
		return work.Return(worktest.Note("patient"))
	})).Start()

	o.ExpectNote(asked, "patient")
	for attempt := 1; attempt <= 5; attempt++ {
		o.Logs.Wait(t, "attempt ended", map[string]any{"request": asked.ID, "task": asked.ID, "attempt": attempt, "succeeded": attempt == 5})
	}
	attempts := o.ExpectAttempts(asked.ID, postponed, postponed, postponed, postponed, succeeded)
	if got := attempts[0].Explanation; got != "the limit to reset" {
		t.Errorf("explanation is %q, want what it waited for", got)
	}
}

func TestABindingGivesATaskTheValuesOfItsSiblings(t *testing.T) {
	t.Parallel()
	o := worktest.Real(t, longLease)
	asked := askStudy(o, "asked")
	o.Worker("w", echo(), joinNotes(), study(func(ctx context.Context, task *work.Task, _ *testingv1.StudyRequest) (noteResult, error) {
		subject, errA := submitLook(ctx, task, "a")
		first, errB := submitLook(ctx, task, "b")
		second, errC := submitLook(ctx, task, "c")
		if err := errors.Join(errA, errB, errC); err != nil {
			return noteResult{}, err
		}
		joined, err := work.Submit(ctx, task, "joined", worktest.Draft, &testingv1.DraftRequest{Style: "plain"},
			work.Bind("subject", subject), work.Bind("sources", first), work.Bind("sources", second))
		if err != nil {
			return noteResult{}, err
		}
		found, err := work.Await(ctx, task, joined)
		if err != nil {
			return noteResult{}, err
		}
		return work.Return(found)
	})).Start()

	o.ExpectNote(asked, "plain a: b, c")
}

// joinNotes fulfils Draft by listing the notes it was given.
func joinNotes() work.Implementation {
	return work.Implement(worktest.Draft, "join", "1", func(_ context.Context, _ *work.Task, in *testingv1.DraftRequest) (noteResult, error) {
		text := in.Style + " " + in.Subject.GetText() + ":"
		for i, source := range in.Sources {
			if i > 0 {
				text += ","
			}
			text += " " + source.Text
		}
		return work.Return(worktest.Note(text))
	})
}

func TestSeveralChildrenCanBeAwaitedAtOnce(t *testing.T) {
	t.Parallel()
	o := worktest.Real(t, longLease)
	asked := askStudy(o, "asked")
	keys := []string{"a", "b", "c", "d"}
	o.Worker("w", echo(), study(func(ctx context.Context, task *work.Task, _ *testingv1.StudyRequest) (noteResult, error) {
		type answer struct {
			index int
			found note
			err   error
		}
		answers := make(chan answer)
		for i, key := range keys {
			go func() {
				found, err := lookAndAwait(ctx, task, key)
				answers <- answer{i, found, err}
			}()
		}
		texts := make([]string, len(keys))
		var problems error
		for range keys {
			a := <-answers
			texts[a.index], problems = a.found.GetText(), errors.Join(problems, a.err)
		}
		if problems != nil {
			return noteResult{}, problems
		}
		if !slices.Equal(texts, keys) {
			return noteResult{}, fail("the values were mixed up")
		}
		return work.Return(worktest.Note("all"))
	})).Start()

	o.ExpectNote(asked, "all")
	o.ExpectAttempts(asked.ID, succeeded)
}

func TestAwaitingOnAWorkerWithOneSlotDoesNotDeadlock(t *testing.T) {
	t.Parallel()
	o := worktest.Real(t, longLease)
	first, second := askStudy(o, "first"), askStudy(o, "second")
	o.Worker("w", echo(), study(func(ctx context.Context, task *work.Task, _ *testingv1.StudyRequest) (noteResult, error) {
		found, err := lookAndAwait(ctx, task, "child")
		if err != nil {
			return noteResult{}, err
		}
		return work.Return(found)
	})).Start()

	o.ExpectNote(first, "child")
	o.ExpectNote(second, "child")
	o.ExpectAttempts(first.ID, succeeded)
}

// studies are implementations of Study that work in different ways, which show
// in how their attempts end.
var studies = []struct {
	name string
	ends taskv1.AttemptState
	run  studyFunc
}{
	{"direct", succeeded, func(_ context.Context, _ *work.Task, in *testingv1.StudyRequest) (noteResult, error) {
		if in.Topic == "" {
			return noteResult{}, fail("no topic")
		}
		return work.Return(worktest.Note(in.Topic))
	}},
	{"await", succeeded, func(ctx context.Context, task *work.Task, in *testingv1.StudyRequest) (noteResult, error) {
		child, err := work.Submit(ctx, task, "look", worktest.Look, &testingv1.LookRequest{Topic: in.Topic})
		if err != nil {
			return noteResult{}, err
		}
		found, err := work.Await(ctx, task, child)
		if err != nil {
			return noteResult{}, err
		}
		return work.Return(found)
	}},
	{"handoff", handedOff, func(ctx context.Context, task *work.Task, in *testingv1.StudyRequest) (noteResult, error) {
		return work.HandOff(work.Submit(ctx, task, "look", worktest.Look, &testingv1.LookRequest{Topic: in.Topic}))
	}},
}

// TestEveryStudyConforms is the conformance test of the Study contract. It sees
// only what a caller sees, apart from checking that the intended way was used.
func TestEveryStudyConforms(t *testing.T) {
	t.Parallel()
	for _, s := range studies {
		t.Run(s.name, func(t *testing.T) {
			t.Parallel()
			o := worktest.Real(t, longLease)
			o.Worker("w", pickyEcho(), study(s.run)).Start()

			topical := askStudy(o, "moss")
			o.ExpectNote(topical, "moss")
			o.ExpectAttempts(topical.ID, s.ends)

			empty := worktest.Ask(o, "empty", worktest.Study, &testingv1.StudyRequest{})
			_, err := worktest.Await(o, empty)
			expectFailure(t, err, work.Failure{
				Reason: taskv1.Reason_REASON_INSUFFICIENT_INFORMATION, Explanation: "no topic", Task: empty.ID,
			})
		})
	}
}

func TestAnAttemptThatStartsOverFindsItsChildren(t *testing.T) {
	t.Parallel()
	o := worktest.Real(t, longLease)
	asked := askStudy(o, "asked")
	var parents, children atomic.Int32
	o.Worker("w",
		look(func(_ context.Context, _ *work.Task, in *testingv1.LookRequest) (noteResult, error) {
			children.Add(1)
			return work.Return(worktest.Note(in.Topic))
		}),
		study(func(ctx context.Context, task *work.Task, _ *testingv1.StudyRequest) (noteResult, error) {
			a, errA := submitLook(ctx, task, "a")
			b, errB := submitLook(ctx, task, "b")
			if err := errors.Join(errA, errB); err != nil {
				return noteResult{}, err
			}
			if _, err := work.Await(ctx, task, a); err != nil {
				return noteResult{}, err
			}
			if parents.Add(1) == 1 {
				return noteResult{}, errors.New("broke after submitting")
			}
			return work.HandOff(b, nil)
		})).Start()

	o.ExpectNote(asked, "b")
	o.ExpectAttempts(asked.ID, failed, handedOff)
	tree, err := o.Tasks.List(t.Context(), connect.NewRequest(&taskv1.ListRequest{Root: asked.ID}))
	if err != nil {
		t.Fatal(err)
	}
	if got := len(tree.Msg.Tasks); got != 3 {
		t.Errorf("there are %d tasks, want the root and 2 children: %v", got, tree.Msg.Tasks)
	}
	if got := children.Load(); got != 2 {
		t.Errorf("children ran %d times, want once each", got)
	}
}

func TestARenewedLeaseOutlivesItsFirstDeadline(t *testing.T) {
	t.Parallel()
	o := worktest.Real(t, renewedLease)
	asked, letGo := askLook(o, "asked"), make(chan bool)
	o.Worker("w", look(func(ctx context.Context, _ *work.Task, _ *testingv1.LookRequest) (noteResult, error) {
		select {
		case <-letGo:
			return work.Return(worktest.Note("slow"))
		case <-ctx.Done():
			return noteResult{}, ctx.Err()
		}
	})).Start()

	// This deadline can only come from a renewal after the first one had passed.
	o.Until(asked.ID, "renewed beyond its first deadline", func(t *taskv1.Task) bool {
		return len(t.Attempts) > 0 && t.Attempts[0].Deadline.AsTime().Sub(t.Attempts[0].StartedAt.AsTime()) > 2*renewedLease
	})
	letGo <- true

	o.ExpectNote(asked, "slow")
	o.ExpectAttempts(asked.ID, succeeded)
}

func TestALostLeaseCancelsTheAttempt(t *testing.T) {
	t.Parallel()
	o := worktest.Real(t, shortLease)
	asked, causes := askLook(o, "asked"), make(chan error, 1)
	o.Tasks.Next("Renew", worktest.Times(100, worktest.Unavailable)...)
	first := o.Worker("first", look(func(ctx context.Context, _ *work.Task, _ *testingv1.LookRequest) (noteResult, error) {
		<-ctx.Done()
		causes <- context.Cause(ctx)
		return work.Return(worktest.Note("too late"))
	})).Start()

	if got := receive(t, "the context to end", causes).Error(); got != "the scheduler no longer accepts this attempt" {
		t.Errorf("cause is %q, want it to say that the lease is lost", got)
	}
	o.Logs.Wait(t, "attempt abandoned", map[string]any{"request": asked.ID, "task": asked.ID, "attempt": 1})
	first.Stop()
	first.Wait()
	o.Tasks.Repair("Renew")
	o.Worker("second", echo()).Start()

	o.ExpectNote(asked, "asked")
	if first := o.Task(asked.ID).Attempts[0]; first.State != expired {
		t.Errorf("the first attempt is %s, want it expired", first.State)
	}
}

func TestALateResultIsNotAccepted(t *testing.T) {
	t.Parallel()
	o := worktest.Real(t, shortLease)
	asked, late := askLook(o, "asked"), make(chan bool)
	o.Tasks.Next("Renew", worktest.Times(100, worktest.Unavailable)...)
	o.Tasks.Next("Finish", func(_ context.Context, call func() error) error {
		<-late
		return call()
	})
	o.Worker("first", look(func(context.Context, *work.Task, *testingv1.LookRequest) (noteResult, error) {
		return work.Return(worktest.Note("too late"))
	})).Start()
	o.Until(asked.ID, "taken from its worker", func(t *taskv1.Task) bool {
		return len(t.Attempts) > 0 && t.Attempts[0].State == expired
	})

	close(late)
	o.Logs.Wait(t, "result not accepted", map[string]any{"task": asked.ID, "attempt": 1})
	if first := o.Task(asked.ID).Attempts[0]; first.State != expired {
		t.Errorf("the first attempt is %s, want it to stay expired", first.State)
	}
}

func TestCancellingARootStopsRunningWork(t *testing.T) {
	t.Parallel()
	o := worktest.Real(t, renewedLease)
	asked := askStudy(o, "asked")
	running, causes := make(chan bool), make(chan error, 1)
	o.Worker("w",
		study(func(ctx context.Context, task *work.Task, _ *testingv1.StudyRequest) (noteResult, error) {
			_, err := lookAndAwait(ctx, task, "child")
			return noteResult{}, err
		}),
		look(func(ctx context.Context, _ *work.Task, _ *testingv1.LookRequest) (noteResult, error) {
			close(running)
			<-ctx.Done()
			causes <- context.Cause(ctx)
			return noteResult{}, ctx.Err()
		})).Start()
	receive(t, "the child to run", running)

	o.Cancel(asked.ID)

	if got := receive(t, "the child's context to end", causes).Error(); got != "the scheduler no longer accepts this attempt" {
		t.Errorf("cause is %q, want it to say that the lease is lost", got)
	}
	_, err := worktest.Await(o, asked)
	expectFailure(t, err, work.Failure{Reason: taskv1.Reason_REASON_CANCELLED, Explanation: "cancelled: test", Task: asked.ID})
	o.ExpectAttempts(asked.ID+"/child", cancelled)
}

func TestAFailureThatAParentPassesOnNamesTheChild(t *testing.T) {
	t.Parallel()
	o := worktest.Real(t, longLease)
	asked := askStudy(o, "asked")
	seen := make(chan error, 1)
	o.Worker("w", pickyEcho(), study(func(ctx context.Context, task *work.Task, _ *testingv1.StudyRequest) (noteResult, error) {
		child, err := work.Submit(ctx, task, "child", worktest.Look, &testingv1.LookRequest{})
		if err != nil {
			return noteResult{}, err
		}
		_, err = work.Await(ctx, task, child)
		seen <- err
		return noteResult{}, err
	})).Start()

	child := asked.ID + "/child"
	expectFailure(t, receive(t, "the child to fail", seen), work.Failure{
		Reason: taskv1.Reason_REASON_INSUFFICIENT_INFORMATION, Explanation: "no topic", Task: child,
	})
	failure := o.Ended(asked.ID).Outcome.GetFailure()
	if failure.GetReason() != taskv1.Reason_REASON_INSUFFICIENT_INFORMATION || failure.GetCause() != child || failure.GetExplanation() != "no topic" {
		t.Errorf("failure is %v, want the reason of %s", failure, child)
	}
	o.ExpectAttempts(asked.ID, failed)
}

func TestACancelledChildIsAFailedDependencyOfItsParent(t *testing.T) {
	t.Parallel()
	o := worktest.Real(t, longLease)
	asked := askStudy(o, "asked")
	o.Worker("w", study(func(ctx context.Context, task *work.Task, _ *testingv1.StudyRequest) (noteResult, error) {
		child, err := work.Submit(ctx, task, "child", worktest.Look, &testingv1.LookRequest{Topic: "x"})
		if err != nil {
			return noteResult{}, err
		}
		o.Cancel(child.ID)
		_, err = work.Await(ctx, task, child)
		return noteResult{}, err
	})).Start()

	failure := o.Ended(asked.ID).Outcome.GetFailure()
	if failure.GetReason() != taskv1.Reason_REASON_DEPENDENCY_FAILED || failure.GetCause() != asked.ID+"/child" {
		t.Errorf("failure is %v, want a dependency failure caused by the child", failure)
	}
}

func TestAStopLetsAttemptsFinishWithinTheGracePeriod(t *testing.T) {
	t.Parallel()
	o := worktest.Real(t, longLease)
	asked := askLook(o, "asked")
	started, letGo := make(chan bool), make(chan bool)
	w := o.Worker("w", stubborn(started, letGo))
	w.Grace = worktest.Limit
	w.Start()
	receive(t, "the attempt to start", started)

	w.Stop()
	later := askLook(o, "later")
	letGo <- true
	w.Wait()

	o.ExpectNote(asked, "stubborn")
	o.ExpectAttempts(asked.ID, succeeded)
	o.ExpectAttempts(later.ID)
}

func TestAStopGivesLongerAttemptsBack(t *testing.T) {
	t.Parallel()
	o := worktest.Real(t, longLease)
	asked, started := askLook(o, "asked"), make(chan bool)
	first := o.Worker("first", look(func(ctx context.Context, _ *work.Task, _ *testingv1.LookRequest) (noteResult, error) {
		close(started)
		<-ctx.Done()
		return noteResult{}, ctx.Err()
	})).Start()
	receive(t, "the attempt to start", started)

	first.Stop()
	first.Wait()
	o.Worker("second", echo()).Start()

	o.ExpectNote(asked, "asked")
	attempts := o.ExpectAttempts(asked.ID, postponed, succeeded)
	if got := attempts[0].Explanation; got != "another worker, because first stopped" {
		t.Errorf("explanation is %q, want it to name the stopped worker", got)
	}
	if got := attempts[1].Worker; got != "second" {
		t.Errorf("%q finished the task, want the second worker", got)
	}
}

func TestAnAttemptReservesAndReportsItsCost(t *testing.T) {
	t.Parallel()
	o := worktest.Real(t, longLease)
	free := study(func(ctx context.Context, task *work.Task, _ *testingv1.StudyRequest) (noteResult, error) {
		if err := task.ReportUsage(ctx, &taskv1.Usage{Microdollars: 30}); err != nil {
			return noteResult{}, err
		}
		return work.Return(worktest.Note(task.ID))
	})
	paid := free.Costing(70).OnQuota("claude-plan")
	client := o.Client()
	client.CapMicrodollars = 100
	asked, err := work.Submit(t.Context(), client, "asked", worktest.Study, &testingv1.StudyRequest{})
	if err != nil {
		t.Fatal(err)
	}
	unpaid := askStudy(o, "unpaid")

	w := o.Worker("paid", paid).Start()

	o.ExpectNote(asked, "asked")
	attempt := o.ExpectAttempts(asked.ID, succeeded)[0]
	if attempt.ReservedMicrodollars != 70 || attempt.Usage.GetMicrodollars() != 30 {
		t.Errorf("reserved %d and spent %d, want 70 and 30", attempt.ReservedMicrodollars, attempt.Usage.GetMicrodollars())
	}
	if attempt.Quota != "claude-plan" {
		t.Errorf("the attempt draws on %q, want claude-plan", attempt.Quota)
	}
	o.ExpectAttempts(unpaid.ID)

	// Costing left the original as it was.
	w.Stop()
	w.Wait()
	o.Worker("free", free).Start()
	o.ExpectNote(unpaid, "unpaid")
}

func TestAServerThatStopsAnsweringIsAskedAgain(t *testing.T) {
	t.Parallel()
	o := worktest.Real(t, longLease)
	var stalled atomic.Bool
	server, err := url.Parse(o.URL)
	if err != nil {
		t.Fatal(err)
	}
	onward := httputil.NewSingleHostReverseProxy(server)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/Finish") && !stalled.Swap(true) {
			_, _ = io.Copy(io.Discard, r.Body)
			<-r.Context().Done()
			return
		}
		onward.ServeHTTP(w, r)
	}))
	defer proxy.Close()
	impatient := &http.Client{Timeout: 2 * time.Second}
	o.Tasks.TaskServiceClient = taskv1connect.NewTaskServiceClient(impatient, proxy.URL, authority.Show(servertest.Secret))
	asked := askLook(o, "asked")
	w := o.Worker("w", echo()).Start()

	o.ExpectNote(asked, "asked")
	o.ExpectAttempts(asked.ID, succeeded)
	if !stalled.Load() {
		t.Error("no answer was held back")
	}
	w.Stop()
	w.Wait()
}
