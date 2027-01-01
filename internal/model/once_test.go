package model_test

import (
	"context"
	"errors"
	"testing"

	"github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/work"
)

type away struct{}

func (away) Name() string           { return "a/b" }
func (away) MaxMicrodollars() int64 { return 0 }
func (away) Ask(context.Context, string, string) (model.Answer, error) {
	return model.Answer{}, nil
}

func TestWhatOnlyPutsAQuestionOffFailsAtOnce(t *testing.T) {
	t.Parallel()
	wrong := errors.New("wrong")
	for want, err := range map[string]error{
		"a/b was out, waiting for its plan":    &work.Postponement{WaitingFor: "its plan"},
		"a/b was out, waiting for A to answer": &work.Outage{Of: "A"},
	} {
		var failure *work.Failure
		if got := model.AtOnce(away{}, err); !errors.As(got, &failure) || failure.Explanation != want {
			t.Errorf("got %v, want a failure that says %q", got, want)
		}
	}
	if got := model.AtOnce(away{}, wrong); !errors.Is(got, wrong) {
		t.Errorf("another error became %v", got)
	}
	if got := model.AtOnce(away{}, nil); got != nil {
		t.Errorf("no error became %v", got)
	}
}
