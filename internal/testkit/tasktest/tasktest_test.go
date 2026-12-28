package tasktest

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/task"
)

// recorder stands in for a test, so that a failure can be inspected.
type recorder struct {
	failure, log string
	cleanups     []func()
}

func (*recorder) Helper()                           {}
func (r *recorder) Failed() bool                    { return r.failure != "" }
func (r *recorder) Cleanup(f func())                { r.cleanups = append(r.cleanups, f) }
func (r *recorder) Logf(format string, args ...any) { r.log += fmt.Sprintf(format, args...) }
func (r *recorder) Fatalf(format string, args ...any) {
	r.failure = fmt.Sprintf(format, args...)
	runtime.Goexit()
}

// record runs a test that may fail, with its cleanups.
func record(test func(*Scheduler)) *recorder {
	r := &recorder{}
	done := make(chan struct{})
	go func() {
		defer close(done)
		test(New(r))
	}()
	<-done
	for _, f := range r.cleanups {
		f()
	}
	return r
}

func TestAFailurePrintsWhatHappened(t *testing.T) {
	t.Parallel()
	r := record(func(s *Scheduler) {
		s.Submit("job", Look("rail"))
		s.Advance(time.Minute)
		s.Claim("job").Return(Note("done"))
		s.Refused(task.Conflict, "").Claim("job")
		s.ExpectState(Ready, "job")
	})
	if r.failure != "job is succeeded, want ready" {
		t.Errorf("the failure was %q", r.failure)
	}
	for _, want := range []string{"0s   job: blocked -> ready", "1m0s > Claim", "running -> succeeded: attempt 1", "refused: job is not"} {
		if !strings.Contains(r.log, want) {
			t.Errorf("the timeline does not mention %q:\n%s", want, r.log)
		}
	}
	if quiet := record(func(s *Scheduler) { s.Submit("job", Look("rail")) }); quiet.log != "" {
		t.Errorf("a passing test printed %q", quiet.log)
	}
}

func TestWrongExpectationsFail(t *testing.T) {
	t.Parallel()
	for want, test := range map[string]func(*Scheduler){
		"was refused: no task":         func(s *Scheduler) { s.Cancel("missing", "unwanted") },
		"was accepted, but should be":  func(s *Scheduler) { s.Refused(task.Invalid, "x").Cancel("job", "unwanted") },
		"was refused with":             func(s *Scheduler) { s.Refused(task.Invalid, "no task").Cancel("missing", "unwanted") },
		"does not allow reuse":         func(s *Scheduler) { s.StoreView(Study("x"), Note("x")) },
		"there is no such view":        func(s *Scheduler) { s.RetireView(Look("x")) },
		"there is no task missing":     func(s *Scheduler) { s.ExpectState(Ready, "missing") },
		"job is ready, want succeeded": func(s *Scheduler) { s.ExpectValue("job", Note("x")) },
		"done returned":                func(s *Scheduler) { s.ExpectValue("done", Note("other")) },
		"job is ready, want failed":    func(s *Scheduler) { s.ExpectFailure("job", taskv1.Reason_REASON_NOT_POSSIBLE, "", "") },
		"no failed with":               func(s *Scheduler) { s.ExpectFailure("no", taskv1.Reason_REASON_NOT_POSSIBLE, "", "yes") },
		"the attempts at done are":     func(s *Scheduler) { s.ExpectAttempts("done", AttemptExpired) },
		"the input of job is":          func(s *Scheduler) { s.ExpectInput("job", Note("x")) },
		"0 is committed, want 1":       func(s *Scheduler) { s.ExpectCommitted(1) },
	} {
		r := record(func(s *Scheduler) {
			s.Restore(sample("job", Ready), sample("done", Succeeded), sample("no", Failed))
			test(s)
		})
		if !strings.Contains(r.failure, want) {
			t.Errorf("the failure was %q, want %q", r.failure, want)
		}
	}
}

func TestABrokenPromiseFailsTheTest(t *testing.T) {
	t.Parallel()
	r := record(func(s *Scheduler) {
		s.Restore(sample("job", Ready))
		// This tree could not have been reached, so any command notices.
		s.Rewrite("job", func(t *taskv1.Task) { t.CompleteInput = nil })
		s.Do(task.Expire{})
	})
	if !strings.Contains(r.failure, "broke a promise") || !strings.Contains(r.log, "job is rewritten") {
		t.Errorf("the failure was %q, after %q", r.failure, r.log)
	}
}

// sample returns a task that is correct in the given state.
func sample(id string, state taskv1.State) *taskv1.Task {
	in := Pack(Study("x").input)
	t := &taskv1.Task{Id: id, Contract: writing + "Study", ContractVersion: 1, Input: in, CompleteInput: in, State: state}
	attempt := func(state taskv1.AttemptState) {
		t.Attempts = []*taskv1.Attempt{{
			Number: 1, Worker: "w", Implementation: "test", ImplementationVersion: "1", State: state, StartedAt: timestamppb.New(noon),
		}}
		if state != AttemptActive {
			t.Attempts[0].EndedAt = timestamppb.New(noon)
		}
		if state == AttemptFailed {
			t.Attempts[0].Explanation = "no"
		}
	}
	failure := func(reason taskv1.Reason) {
		t.Outcome = &taskv1.Outcome{Kind: &taskv1.Outcome_Failure{Failure: &taskv1.Failure{Reason: reason, Explanation: "no"}}}
	}
	switch state {
	case Running:
		attempt(AttemptActive)
	case HandedOff:
		attempt(AttemptHandedOff)
		t.HandedOffTo = id + "/child"
	case Succeeded:
		attempt(AttemptSucceeded)
		t.Outcome = &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: Pack(Note("x"))}}
	case Failed:
		attempt(AttemptFailed)
		failure(taskv1.Reason_REASON_NOT_POSSIBLE)
	case Cancelled:
		failure(taskv1.Reason_REASON_CANCELLED)
	}
	return t
}

var noon = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

// Each case starts from a correct step, breaks one promise, and names it.
func TestEveryPromiseIsChecked(t *testing.T) {
	t.Parallel()
	type step struct {
		before, after []*taskv1.Task
		moves         []*taskv1.Transition
	}
	// still is a step in which nothing happens.
	still := func(tasks ...*taskv1.Task) step { return step{before: clone(tasks), after: tasks} }
	move := func(id string, from, to taskv1.State) *taskv1.Transition {
		return &taskv1.Transition{Task: id, From: from, To: to, At: timestamppb.New(noon), Why: "because"}
	}
	change := func(t *taskv1.Task, by func(*taskv1.Task)) *taskv1.Task { by(t); return t }
	bound := func(t *taskv1.Task, from ...string) *taskv1.Task {
		for _, key := range from {
			t.Bindings = append(t.Bindings, &taskv1.Binding{Field: "f", From: key})
		}
		if t.State == Blocked {
			t.CompleteInput = nil
		}
		return t
	}

	correct := []step{
		still(sample("job", HandedOff), bound(sample("job/child", Blocked), "a", "b"), sample("job/ok", Succeeded),
			bound(sample("job/a", Ready), "ok"), bound(sample("job/b", Blocked), "a", "ok"), sample("job/other", Cancelled)),
		still(sample("job", Failed), sample("job/child", Cancelled), sample("job/ok", Succeeded)),
		{
			before: []*taskv1.Task{sample("job", Ready)}, after: []*taskv1.Task{sample("job", Succeeded)},
			moves: []*taskv1.Transition{move("job", Ready, Running), move("job", Running, Succeeded)},
		},
	}
	for i, c := range correct {
		if got := violations(c.before, c.after, c.moves, noon); len(got) > 0 {
			t.Errorf("correct step %d has violations: %q", i, got)
		}
	}

	for want, c := range map[string]step{
		"job moved from running, but was ready": {
			before: []*taskv1.Task{sample("job", Ready)}, after: []*taskv1.Task{sample("job", Succeeded)},
			moves: []*taskv1.Transition{move("job", Running, Succeeded)},
		},
		"job moved from succeeded to ready": {
			before: []*taskv1.Task{sample("job", Succeeded)}, after: []*taskv1.Task{sample("job", Ready)},
			moves: []*taskv1.Transition{move("job", Succeeded, Ready)},
		},
		"job is running, but its transitions end at ready": {
			before: []*taskv1.Task{sample("job", Ready)}, after: []*taskv1.Task{sample("job", Running)},
		},
		"job moved without saying why": {
			before: []*taskv1.Task{sample("job", Ready)}, after: []*taskv1.Task{sample("job", Running)},
			moves: []*taskv1.Transition{{Task: "job", From: Ready, To: Running, At: timestamppb.New(noon)}},
		},
		"but it is 2026-01-01 12:00": {
			before: []*taskv1.Task{sample("job", Ready)}, after: []*taskv1.Task{sample("job", Running)},
			moves: []*taskv1.Transition{{Task: "job", From: Ready, To: Running, Why: "x"}},
		},
		"job/a became running after its owner ended": {
			before: []*taskv1.Task{sample("job", Running), sample("job/a", Ready)},
			after:  []*taskv1.Task{sample("job", Succeeded), sample("job/a", Cancelled)},
			moves: []*taskv1.Transition{
				move("job", Running, Succeeded), move("job/a", Ready, Running), move("job/a", Running, Cancelled),
			},
		},
		"job vanished": {before: []*taskv1.Task{sample("job", Ready)}},
		"the request of job changed": {
			before: []*taskv1.Task{sample("job", Ready)},
			after:  []*taskv1.Task{change(sample("job", Ready), func(t *taskv1.Task) { t.CapMicrodollars = 5 })},
		},
		"job was final, but changed": {
			before: []*taskv1.Task{sample("job", Succeeded)},
			after: []*taskv1.Task{change(sample("job", Succeeded), func(t *taskv1.Task) {
				t.Outcome.Kind = &taskv1.Outcome_Value{Value: Pack(Note("y"))}
			})},
		},
		"job lost an attempt": {
			before: []*taskv1.Task{sample("job", Succeeded)},
			after:  []*taskv1.Task{change(sample("job", Succeeded), func(t *taskv1.Task) { t.Attempts = nil })},
		},
		"attempt 1 of job had ended, but changed": {
			before: []*taskv1.Task{sample("job", Succeeded)},
			after: []*taskv1.Task{change(sample("job", Succeeded), func(t *taskv1.Task) {
				t.Attempts[0].State = AttemptExpired
			})},
		},
		"the start of attempt 1 of job changed": {
			before: []*taskv1.Task{sample("job", Running)},
			after:  []*taskv1.Task{change(sample("job", Running), func(t *taskv1.Task) { t.Attempts[0].Worker = "x" })},
		},
		"the usage of attempt 1 of job changed": {
			before: []*taskv1.Task{change(sample("job", Running), func(t *taskv1.Task) { t.Attempts[0].Usage = &taskv1.Usage{Microdollars: 1} })},
			after:  []*taskv1.Task{sample("job", Running)},
		},
		"when the usage of attempt 1 of job arrived changed": {
			before: []*taskv1.Task{change(sample("job", Running), func(t *taskv1.Task) { t.Attempts[0].Usage = &taskv1.Usage{Microdollars: 1} })},
			after: []*taskv1.Task{change(sample("job", Running), func(t *taskv1.Task) {
				t.Attempts[0].Usage, t.Attempts[0].UsageReportedAt = &taskv1.Usage{Microdollars: 1}, timestamppb.New(noon)
			})},
		},
		"attempt 1 of job has usage or the time it arrived, but not both": {
			before: []*taskv1.Task{sample("job", Running)},
			after:  []*taskv1.Task{change(sample("job", Running), func(t *taskv1.Task) { t.Attempts[0].Usage = &taskv1.Usage{Microdollars: 1} })},
		},
		"attempt 1 of job does not say who": still(change(sample("job", Running), func(t *taskv1.Task) { t.Attempts[0].Worker = "" })),
		"and explains \"\"":                 still(change(sample("job", Failed), func(t *taskv1.Task) { t.Attempts[0].Explanation = "" })),
		"job/a goes on, although job handed off without it": still(
			sample("job", HandedOff), sample("job/child", Running), sample("job/a", Ready)),
		"60 is committed, but the cap is 5": still(change(sample("job", Running), func(t *taskv1.Task) {
			t.CapMicrodollars, t.Attempts[0].ReservedMicrodollars = 5, 60
			t.Attempts[0].Usage = &taskv1.Usage{Microdollars: 1}
		})),
		"job has an outcome, but is ready": still(change(sample("job", Ready), func(t *taskv1.Task) { t.Outcome = &taskv1.Outcome{} })),
		"job succeeded with the wrong type": still(change(sample("job", Succeeded), func(t *taskv1.Task) {
			t.Outcome.Kind = &taskv1.Outcome_Value{Value: Pack(Yes)}
		})),
		"job ended without a full reason": still(change(sample("job", Failed), func(t *taskv1.Task) { t.Outcome = nil })),
		"job is cancelled because of REASON_NOT_POSSIBLE": still(change(sample("job", Failed), func(t *taskv1.Task) {
			t.State = Cancelled
		})),
		"job is running, but still waits": still(change(sample("job", Running), func(t *taskv1.Task) { t.WaitingFor = "x" })),
		"job is ready without a complete": still(change(sample("job", Ready), func(t *taskv1.Task) { t.CompleteInput = nil })),
		"attempt 1 of job has number 2":   still(change(sample("job", Running), func(t *taskv1.Task) { t.Attempts[0].Number = 2 })),
		"job is ready, but attempt 1 is":  still(change(sample("job", Running), func(t *taskv1.Task) { t.State = Ready })),
		"attempt 1 of job has the wrong end": still(change(sample("job", Failed), func(t *taskv1.Task) {
			t.Attempts[0].EndedAt = nil
		})),
		"job runs without an attempt": still(change(sample("job", Running), func(t *taskv1.Task) { t.Attempts = nil })),
		"job goes on after 3 broken attempts": still(change(sample("job", Ready), func(t *taskv1.Task) {
			t.Attempts = brokenAttempts(3)
		})),
		"job broke 4 attempts":                         still(change(sample("job", Failed), func(t *taskv1.Task) { t.Attempts = brokenAttempts(4) })),
		`job/a depends on "b", which is not a sibling`: still(sample("job", Running), bound(sample("job/a", Blocked), "b")),
		`job/a depends on "b/c", which is not a`: still(sample("job", Running), bound(sample("job/a", Ready), "b/c"),
			sample("job/b", Running), sample("job/b/c", Succeeded)),
		"job/a still waits, although a dependency failed": still(sample("job", Running),
			bound(sample("job/a", Blocked), "x", "y"), sample("job/x", Ready), sample("job/y", Failed)),
		"job/a still waits, although its dependencies are done": still(sample("job", Running),
			bound(sample("job/a", Blocked), "x"), sample("job/x", Succeeded)),
		"job/a is ready before its dependencies": still(sample("job", Running),
			bound(sample("job/a", Ready), "x"), sample("job/x", Running)),
		"job/a has no owner":                           still(sample("job/a", Ready)),
		"job/a is unfinished, but its owner has ended": still(sample("job", Succeeded), sample("job/a", Ready)),
		"job/a has a cap":                              still(sample("job", Running), change(sample("job/a", Ready), func(t *taskv1.Task) { t.CapMicrodollars = 1 })),
		"job/a can EFFECT_SPEND_MONEY, but its owner cannot": still(change(sample("job", Running), func(t *taskv1.Task) {
			t.Contract = writing + "Look"
		}), sample("job/a", Ready)),
		"job handed off to nobody":          still(change(sample("job", HandedOff), func(t *taskv1.Task) { t.HandedOffTo = "" })),
		"which is not its child":            still(sample("job", HandedOff)),
		"but job has not taken its outcome": still(sample("job", HandedOff), sample("job/child", Succeeded)),
		"job/child, which returns another type": still(sample("job", HandedOff), change(sample("job/child", Ready), func(t *taskv1.Task) {
			t.Contract = review
		})),
		"job/a waits for itself": still(sample("job", Running), bound(sample("job/a", Blocked), "b"), bound(sample("job/b", Blocked), "a")),
		"10 is committed, but the cap is 5": still(change(sample("job", Running), func(t *taskv1.Task) {
			t.CapMicrodollars, t.Attempts[0].ReservedMicrodollars = 5, 10
		})),
	} {
		got := violations(c.before, c.after, c.moves, noon)
		if !strings.Contains(strings.Join(got, "\n"), want) {
			t.Errorf("violations are %q, want %q", got, want)
		}
	}
}

func brokenAttempts(n int32) []*taskv1.Attempt {
	var attempts []*taskv1.Attempt
	for i := range n {
		attempts = append(attempts, &taskv1.Attempt{Number: i + 1, State: AttemptExpired, EndedAt: timestamppb.New(noon)})
	}
	return attempts
}
