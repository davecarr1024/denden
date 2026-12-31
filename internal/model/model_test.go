package model_test

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	testingv1 "github.com/davecarr1024/denden/gen/denden/testing/v1"
	"github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

// unpriced answers without saying what it cost, so there is nothing to report
// to a server.
type unpriced struct {
	output string
	err    error
}

func (unpriced) Name() string           { return "fake-model" }
func (unpriced) MaxMicrodollars() int64 { return 1 }
func (u unpriced) Ask(context.Context, string, string) (model.Answer, error) {
	return model.Answer{Output: []byte(u.output)}, u.err
}

func (u unpriced) Edit(ctx context.Context, _, _ string, run func(context.Context, func(string) *exec.Cmd) error, _ ...string) (model.Answer, error) {
	return model.Answer{Output: []byte(u.output)}, errors.Join(u.err, run(ctx, nil))
}

// priced is unpriced, except that a question has a cost to report.
type priced struct{ unpriced }

func (p priced) Ask(ctx context.Context, question, schema string) (model.Answer, error) {
	answer, err := p.unpriced.Ask(ctx, question, schema)
	answer.Usage = &taskv1.Usage{Microdollars: 1}
	return answer, err
}

func TestAFailedUsageReportKeepsTheErrorOfTheModel(t *testing.T) {
	t.Parallel()
	o := worktest.Simulated(t, time.Minute)
	o.Tasks.Next("ReportUsage", worktest.Refused(connect.CodeFailedPrecondition))
	postponement := &work.Postponement{Delay: time.Hour, WaitingFor: "room"}
	failure := &work.Failure{Explanation: "too dear"}
	said := priced{unpriced{err: errors.Join(postponement, failure)}}
	o.Worker("w", work.Implement(worktest.Look, "look", "1",
		func(ctx context.Context, task *work.Task, _ *testingv1.LookRequest) (work.Result[*testingv1.Note], error) {
			_, err := model.Ask[int](ctx, task, said, "?", "{}")

			var gotPostponement *work.Postponement
			var gotFailure *work.Failure
			if !errors.As(err, &gotPostponement) || gotPostponement != postponement ||
				!errors.As(err, &gotFailure) || gotFailure != failure {
				t.Errorf("error = %v, want what the model said", err)
			}
			if connect.CodeOf(err) != connect.CodeFailedPrecondition || !strings.Contains(err.Error(), "report usage") {
				t.Errorf("error = %v, want also why the usage was not reported", err)
			}
			return work.Return(worktest.Note("done"))
		})).Start()

	o.ExpectNote(worktest.Ask(o, "asked", worktest.Look, &testingv1.LookRequest{Topic: "asked"}), "done")
}

func TestAnAnswerIsReadAsTheTypeThatWasAskedFor(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		model unpriced
		value int
		want  string
	}{
		"an answer":            {unpriced{output: "7"}, 7, ""},
		"a failed model":       {unpriced{output: "7", err: errors.New("broken")}, 0, "broken"},
		"an unreadable answer": {unpriced{output: `"seven"`}, 0, "fake-model gave an unreadable answer"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			value, err := model.Ask[int](t.Context(), &work.Task{}, test.model, "?", "{}")

			if value != test.value {
				t.Errorf("value = %d, want %d", value, test.value)
			}
			if (err == nil) != (test.want == "") || (err != nil && !strings.Contains(err.Error(), test.want)) {
				t.Errorf("error = %v, want %q", err, test.want)
			}

			ran := false
			edited, editErr := model.Edit[int](t.Context(), &work.Task{}, test.model, "?", "{}", func(context.Context, func(string) *exec.Cmd) error {
				ran = true
				return nil
			})
			if !ran || edited != value || (editErr == nil) != (err == nil) {
				t.Errorf("an edit gave %d, %v, and ran is %t; want the same as a question", edited, editErr, ran)
			}
		})
	}
}
