package task_test

import (
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/anypb"

	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/decision"
	"github.com/davecarr1024/denden/internal/task"
)

// decisionAsked returns a tree whose one task has just asked a person, and the time.
func decisionAsked(t *testing.T, expires bool, options ...string) (*task.Tree, time.Time) {
	t.Helper()
	brief := &decisionv1.Brief{Title: "Bell", Summary: "Which bell?"}
	for _, key := range options {
		brief.Options = append(brief.Options, &decisionv1.Option{Key: key, Label: key})
	}
	input, err := anypb.New(&decisionv1.DecideRequest{Brief: brief, QuestionExpires: expires})
	if err != nil {
		t.Fatal(err)
	}
	tree, now := task.NewTree(), time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	submit := task.Submit{Request: &taskv1.SubmitRequest{
		Key: "ask", Contract: decision.Decide.Name, ContractVersion: decision.Decide.Version, Input: input,
	}}
	if _, err := task.Apply(tree, submit, askedAt(now)); err != nil {
		t.Fatal(err)
	}
	return tree, now
}

func askedAt(now time.Time) task.Env {
	return task.Env{
		Now:      now,
		Human:    func(string) bool { return true },
		FindView: func(string, *anypb.Any) *task.View { return nil },
	}
}

func TestOnlyAMarkedQuestionLapses(t *testing.T) {
	t.Parallel()
	const week = 7 * 24 * time.Hour
	for name, c := range map[string]struct {
		expires bool
		options []string
		after   time.Duration
		want    taskv1.State
	}{
		"just before a week":   {true, []string{"no"}, week - time.Nanosecond, taskv1.State_STATE_READY},
		"after a week":         {true, []string{"no"}, week, taskv1.State_STATE_CANCELLED},
		"without the mark":     {false, []string{"no"}, 30 * week, taskv1.State_STATE_READY},
		"a proposal":           {true, []string{"yes", "no"}, 30 * week, taskv1.State_STATE_READY},
		"another yes or no":    {false, []string{"yes", "no"}, 30 * week, taskv1.State_STATE_READY},
		"another of one thing": {false, []string{"dismiss"}, 30 * week, taskv1.State_STATE_READY},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tree, now := decisionAsked(t, c.expires, c.options...)
			if _, err := task.Apply(tree, task.Expire{}, askedAt(now.Add(c.after))); err != nil {
				t.Fatal(err)
			}
			if got := tree.Task("ask").State; got != c.want {
				t.Errorf("it is %s, want %s", got, c.want)
			}
		})
	}
}

func TestAnAnswerCountsOnlyBeforeTheQuestionLapses(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		after time.Duration
		want  taskv1.State
	}{
		"in time": {7*24*time.Hour - time.Nanosecond, taskv1.State_STATE_SUCCEEDED},
		"late":    {7 * 24 * time.Hour, taskv1.State_STATE_CANCELLED},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tree, now := decisionAsked(t, true, "no")
			value, err := anypb.New(&decisionv1.Response{Text: "The one at the door."})
			if err != nil {
				t.Fatal(err)
			}
			answer := task.Answer{Task: "ask", By: "dave", ContractVersion: decision.Decide.Version, Value: value}
			_, err = task.Apply(tree, answer, askedAt(now.Add(c.after)))
			if got := tree.Task("ask").State; got != c.want || (err == nil) != (c.want == taskv1.State_STATE_SUCCEEDED) {
				t.Errorf("it is %s, %v", got, err)
			}
		})
	}
}
