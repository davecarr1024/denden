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

func TestOnlyAChangeThatNoPersonApprovesIsSparable(t *testing.T) {
	t.Parallel()
	assessed := func(state taskv1.State, reasons ...string) *taskv1.Task {
		value, err := anypb.New(&changev1.Assessment{Ordinary: len(reasons) == 0, Reasons: reasons})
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
		"ordinary":            {defects, assessed(succeeded), true},
		"a model approves it": {defects, assessed(succeeded, "a model has to approve it: README.md: why"), true},
		"a stronger model does": {defects, assessed(succeeded,
			"a stronger model has to approve it: internal/pages/static/world.js: why",
			"a model has to approve it: it changes 500 lines, which is more than 400"), true},
		"a contract": {defects, assessed(succeeded, "a stronger model has to approve it: proto/a.proto: why"), false},
		"a person approves it": {defects, assessed(succeeded,
			"a model has to approve it: README.md: why", "a person has to approve it: compose.yaml: why"), false},
		"the owner approves it": {defects, assessed(succeeded, "the owner has to approve it: docs/decisions.md: why"), false},
		"another reason":        {defects, assessed(succeeded, "the project has a person land every change"), false},
		"assessment unfinished": {defects, assessed(taskv1.State_STATE_RUNNING), false},
		"asked without one":     {defects, nil, false},
		"another contract":      {&taskv1.Task{Id: defects.Id, Contract: review.FindSimplifications.Name}, assessed(succeeded), false},
	} {
		got := develop.Sparable(func(id string) *taskv1.Task {
			if id == "a/next/assess" {
				return test.assess
			}
			return nil
		}, test.review)
		if got != test.want {
			t.Errorf("%s: sparable is %t", name, got)
		}
	}
}
