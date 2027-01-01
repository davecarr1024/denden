package develop_test

import (
	"testing"

	"google.golang.org/protobuf/types/known/anypb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/review"
)

func TestOnlyAReviewOfAnOrdinaryChangeIsOrdinary(t *testing.T) {
	t.Parallel()
	assessed := func(ordinary bool, state taskv1.State) *taskv1.Task {
		value, err := anypb.New(&changev1.Assessment{Ordinary: ordinary})
		if err != nil {
			t.Fatal(err)
		}
		return &taskv1.Task{
			Contract: publish.AssessChange.Name, State: state,
			Outcome: &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: value}},
		}
	}
	defects := &taskv1.Task{Id: "a/next/review/defects", Contract: review.AvailableProjectDefects.Name}
	succeeded := taskv1.State_STATE_SUCCEEDED
	for name, test := range map[string]struct {
		review *taskv1.Task
		assess *taskv1.Task
		want   bool
	}{
		"ordinary":              {defects, assessed(true, succeeded), true},
		"not ordinary":          {defects, assessed(false, succeeded), false},
		"assessment unfinished": {defects, assessed(true, taskv1.State_STATE_RUNNING), false},
		"asked without one":     {defects, nil, false},
		"another contract":      {&taskv1.Task{Id: defects.Id, Contract: review.FindSimplifications.Name}, assessed(true, succeeded), false},
	} {
		got := develop.Ordinary(func(id string) *taskv1.Task {
			if id == "a/next/assess" {
				return test.assess
			}
			return nil
		}, test.review)
		if got != test.want {
			t.Errorf("%s: ordinary is %t", name, got)
		}
	}
}
