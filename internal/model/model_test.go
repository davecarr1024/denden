package model_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/davecarr1024/denden/internal/model"
)

// unpriced answers without saying what it cost, so no running task is needed.
type unpriced struct {
	output string
	err    error
}

func (unpriced) Name() string           { return "fake-model" }
func (unpriced) MaxMicrodollars() int64 { return 1 }
func (u unpriced) Ask(context.Context, string, string) (model.Answer, error) {
	return model.Answer{Output: []byte(u.output), Models: []string{"haiku"}}, u.err
}

func TestAnAnswerNamesItsModelsAlsoWithAnError(t *testing.T) {
	broken := errors.New("broken")
	for name, test := range map[string]struct {
		model unpriced
		value int
		want  string
	}{
		"an answer":            {unpriced{output: "7"}, 7, ""},
		"a failed model":       {unpriced{output: "7", err: broken}, 0, "broken"},
		"an unreadable answer": {unpriced{output: `"seven"`}, 0, "fake-model gave an unreadable answer"},
	} {
		t.Run(name, func(t *testing.T) {
			value, answer, err := model.Ask[int](t.Context(), nil, test.model, "?", "{}")

			if value != test.value || !slices.Equal(answer.Models, []string{"haiku"}) {
				t.Errorf("value = %d, models = %q", value, answer.Models)
			}
			if (err == nil) != (test.want == "") || (err != nil && !strings.Contains(err.Error(), test.want)) {
				t.Errorf("error = %v, want %q", err, test.want)
			}
		})
	}
}
