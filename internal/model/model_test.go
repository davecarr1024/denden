package model_test

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/davecarr1024/denden/internal/model"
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

func (u unpriced) Edit(ctx context.Context, _, _ string, run func(context.Context, func(string) *exec.Cmd) error) (model.Answer, error) {
	return model.Answer{Output: []byte(u.output)}, errors.Join(u.err, run(ctx, nil))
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
