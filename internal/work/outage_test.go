package work_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	testingv1 "github.com/davecarr1024/denden/gen/denden/testing/v1"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

// unanswered is what a worker sees of a service that is away. Its text must stay private.
var unanswered = connect.NewError(connect.CodeUnavailable, errors.New("dial postgres://den:secret@db"))

// during fulfils Look with what fails says of an attempt, or else with a note.
func during(fails func(context.Context, *work.Task) error) work.Implementation {
	return look(func(ctx context.Context, t *work.Task, _ *testingv1.LookRequest) (noteResult, error) {
		if err := fails(ctx, t); err != nil {
			return noteResult{}, err
		}
		return work.Return(worktest.Note("done"))
	})
}

// patient starts a worker with the pauses that it has in use.
func patient(o *worktest.Office, implementation work.Implementation) {
	w := o.Worker("w", implementation)
	w.Poll, w.Pause = 10*time.Second, work.NewWorker("usual", o.Tasks, o.Logs.Logger()).Pause
	w.Start()
}

// passed waits until a task has ended, for two days of the test's clock.
func passed(t *testing.T, o *worktest.Office, id string) *taskv1.Task {
	t.Helper()
	for range 2 * 24 * 60 {
		if task := o.Task(id); task.Outcome != nil {
			return task
		}
		time.Sleep(time.Minute)
	}
	attempts := o.Task(id).Attempts
	t.Fatalf("after two days and %d attempts it still goes on, the last: %v", len(attempts), attempts[len(attempts)-1])
	return nil
}

func TestWorkOutlastsAnOutage(t *testing.T) {
	for name, away := range map[string]error{
		"of Denden's server": fmt.Errorf("store: %w", unanswered),
		"that is too slow":   connect.NewError(connect.CodeDeadlineExceeded, context.DeadlineExceeded),
		"of somebody else":   &work.Outage{Of: "GitHub", Err: errors.New("502")},
		"beside an answer":   errors.Join(&work.Outage{Err: errors.New("422")}, fmt.Errorf("look: %w", unanswered)),
	} {
		t.Run(name, func(t *testing.T) {
			simulate(t, func(t *testing.T, o *worktest.Office) {
				back := time.Now().Add(19 * time.Minute)
				patient(o, during(func(context.Context, *work.Task) error {
					if time.Now().Before(back) {
						return away
					}
					return nil
				}))
				task := passed(t, o, askLook(o, "look").ID)
				if task.State != taskv1.State_STATE_SUCCEEDED || time.Since(back) > 7*time.Minute {
					t.Errorf("%s after the outage the task is %v", time.Since(back), task)
				}
				// 30 s, 1 min, 2 min, 4 min, and then 5 min each.
				o.ExpectAttempts(task.Id, postponed, postponed, postponed, postponed, postponed, postponed, postponed, succeeded)
			})
		})
	}
}

func TestAnOutageThatNeverPassesEndsTheWorkAndSaysSo(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		began, tries := time.Now(), 0
		patient(o, during(func(context.Context, *work.Task) error {
			if tries++; tries%2 == 0 { // Two that take turns are one outage.
				return &work.Outage{Of: "GitHub", Err: errors.New("502")}
			}
			return unanswered
		}))
		task := passed(t, o, askLook(o, "look").ID)
		took, why := time.Since(began), task.Outcome.GetFailure().GetExplanation()
		if took < 24*time.Hour || took > 24*time.Hour+10*time.Minute {
			t.Errorf("it ended after %s", took)
		}
		if !strings.HasPrefix(why, "gave up after 3 attempts") || !strings.Contains(why, " did not answer, and no attempt got further from "+began.UTC().Format("2006-01-02 15:04")+" to ") {
			t.Errorf("it says %q", why)
		}
		if strings.Contains(task.String(), "secret") || strings.Contains(o.Logs.String(), "secret") {
			t.Error("the task or the log holds the text of the error")
		}
	})
}

func TestOnlyAnUnbrokenOutageAddsUp(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		// GitHub is away for 20 hours, twice, and in between the work waits for its check.
		began, looked := time.Now(), false
		patient(o, during(func(context.Context, *work.Task) error {
			switch since := time.Since(began); {
			case since > 20*time.Hour && !looked:
				looked = true
				return &work.Postponement{Delay: time.Second, WaitingFor: "GitHub's check"}
			case since < 40*time.Hour:
				return &work.Outage{Of: "GitHub", Err: errors.New("502")}
			}
			return nil
		}))
		if task := passed(t, o, askLook(o, "look").ID); task.State != taskv1.State_STATE_SUCCEEDED {
			t.Errorf("the task ended with %v", task.Outcome)
		}
	})
}

func TestWhatIsNoOutageBreaksTheAttempt(t *testing.T) {
	for name, err := range map[string]error{
		"another error":                 errors.New("no"),
		"a refusal":                     connect.NewError(connect.CodePermissionDenied, errors.New("no")),
		"an error that says it is none": &work.Outage{Err: errors.New("no")},
	} {
		t.Run(name, func(t *testing.T) {
			simulate(t, func(t *testing.T, o *worktest.Office) {
				patient(o, during(func(context.Context, *work.Task) error { return err }))
				passed(t, o, askLook(o, "look").ID)
				o.ExpectAttempts("look", failed, failed, failed)
			})
		})
	}
}

func TestAFailureDuringAnOutageStaysAFailure(t *testing.T) {
	simulate(t, func(t *testing.T, o *worktest.Office) {
		failure := &work.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "no such thing"}
		patient(o, during(func(context.Context, *work.Task) error { return errors.Join(unanswered, failure) }))
		if got := passed(t, o, askLook(o, "look").ID).Outcome.GetFailure().GetExplanation(); got != "no such thing" {
			t.Errorf("it says %q", got)
		}
	})
}

// An outage must not have work paid for again and again, and what was paid must count.
func TestAnOutageRepeatsNoPaidAttemptForFree(t *testing.T) {
	const most = 10 // microdollars that an attempt may cost
	for name, test := range map[string]struct {
		limit int64
		usage *taskv1.Usage // nil if the attempt doesn't say what it cost.
		lost  bool          // The report of the cost doesn't arrive.
		want  []taskv1.AttemptState
		spent int64
	}{
		"it cost something":     {limit: 100, usage: &taskv1.Usage{Microdollars: 7}, want: []taskv1.AttemptState{failed, failed, failed}, spent: 21},
		"the cap ends it first": {limit: 20, usage: &taskv1.Usage{Microdollars: 7}, want: []taskv1.AttemptState{failed, failed}, spent: 14},
		"it has no price":       {limit: 100, usage: &taskv1.Usage{OutputTokens: 7}, want: []taskv1.AttemptState{failed, failed, failed}},
		"it doesn't say":        {limit: 100, want: []taskv1.AttemptState{failed, failed, failed}, spent: 30},
		"its report is lost":    {limit: 15, usage: &taskv1.Usage{}, lost: true, want: []taskv1.AttemptState{failed}, spent: 10},
		"it cost nothing":       {limit: 10, usage: &taskv1.Usage{}, want: []taskv1.AttemptState{postponed, postponed, postponed, postponed, postponed, succeeded}, spent: 10},
	} {
		t.Run(name, func(t *testing.T) {
			simulate(t, func(t *testing.T, o *worktest.Office) {
				if test.lost {
					o.Tasks.Next("ReportUsage", worktest.Refused(connect.CodeInternal))
				}
				tries := 0
				patient(o, work.Implement(worktest.Study, "model", "1", func(ctx context.Context, t *work.Task, _ *testingv1.StudyRequest) (noteResult, error) {
					if tries++; tries == 6 {
						return work.Return(worktest.Note("done"))
					}
					if test.usage != nil {
						_ = t.ReportUsage(ctx, test.usage)
					}
					return noteResult{}, unanswered
				}).Costing(most))
				client := o.Client()
				client.CapMicrodollars = test.limit
				asked, err := work.Submit(t.Context(), client, "study", worktest.Study, &testingv1.StudyRequest{})
				if err != nil {
					t.Fatal(err)
				}
				time.Sleep(time.Hour)

				var spent int64
				for _, attempt := range o.ExpectAttempts(asked.ID, test.want...) {
					if attempt.Usage == nil {
						spent += attempt.ReservedMicrodollars
					}
					spent += attempt.Usage.GetMicrodollars()
				}
				if strings.Contains(o.Task(asked.ID).String(), "secret") || strings.Contains(o.Logs.String(), "secret") {
					t.Error("the task or the log holds the text of the error")
				}
				if spent != test.spent || spent > test.limit {
					t.Errorf("it counts %d against a cap of %d, want %d", spent, test.limit, test.spent)
				}
			})
		})
	}
}
