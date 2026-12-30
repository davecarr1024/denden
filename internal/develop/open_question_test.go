package develop

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"connectrpc.com/connect"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
)

func TestOpenQuestionConflictOnlyAcceptsTheSchedulingCollision(t *testing.T) {
	marker, err := connect.NewErrorDetail(&taskv1.OpenQuestionConflict{})
	if err != nil {
		t.Fatal(err)
	}
	other, err := connect.NewErrorDetail(&taskv1.Task{})
	if err != nil {
		t.Fatal(err)
	}
	precondition := connect.NewError(connect.CodeFailedPrecondition, errors.New("approval unavailable"))
	precondition.AddDetail(other)
	unavailable := connect.NewError(connect.CodeUnavailable, errors.New("approval unavailable"))
	unavailable.AddDetail(marker)
	for name, err := range map[string]error{
		"unrelated detail":     precondition,
		"marker on wrong code": unavailable,
		"nil":                  nil,
		"other precondition":   connect.NewError(connect.CodeFailedPrecondition, errors.New("approval unavailable")),
		"wording alone":        connect.NewError(connect.CodeFailedPrecondition, errors.New("there is already an open question for this key")),
		"different error code": connect.NewError(connect.CodeUnavailable, errors.New("there is already an open question for this key")),
	} {
		t.Run(name, func(t *testing.T) {
			if openQuestionConflict(err) {
				t.Fatalf("unrelated error treated as an open-question collision: %v", err)
			}
		})
	}
	precondition.AddDetail(marker)
	if !openQuestionConflict(fmt.Errorf("submit approval: %w", precondition)) {
		t.Fatal("missed a wrapped collision after an unrelated detail")
	}
}

func TestADeferredQuestionCannotSwitchHeads(t *testing.T) {
	repo := &changev1.Repository{Name: "owner/project", Commit: strings.Repeat("a", 40)}
	step := &changev1.NextStepRequest{Checked: &changev1.Checked{Head: &changev1.Head{Repository: repo}}}
	q := &decisionv1.ApproveRequest{Repository: repo.Name, Head: strings.Repeat("b", 40)}
	if _, err := put(nil, &changev1.AnsweredRequest{Step: step, Question: q}, nil); err == nil || !strings.Contains(err.Error(), "different head") {
		t.Fatalf("put a question for another head: %v", err)
	}
}
