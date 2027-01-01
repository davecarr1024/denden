package judge_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/judge"
	"github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

// says is a model that gives one answer, and keeps what it was asked.
type says struct {
	answer string
	err    error
	asked  *string
}

func (says) Name() string           { return "fake/judge" }
func (says) MaxMicrodollars() int64 { return 5 }
func (s says) Ask(_ context.Context, question, _ string) (model.Answer, error) {
	*s.asked = question
	return model.Answer{Output: []byte(s.answer), Usage: &taskv1.Usage{Microdollars: 5}}, s.err
}

func judged(t *testing.T, m says, in *changev1.JudgeChangeRequest) (*changev1.Judgment, error) {
	t.Helper()
	o := worktest.Simulated(t, worktest.Limit)
	o.Worker("judge", judge.By(m, "plan")).Start()
	h, err := work.Submit(t.Context(), work.Client{Tasks: o.Tasks, CapMicrodollars: 100}, "j", judge.JudgeChange, in)
	if err != nil {
		t.Fatal(err)
	}
	return worktest.Await(o, h)
}

func change(diff string) *changev1.JudgeChangeRequest {
	return &changev1.JudgeChangeRequest{
		Patch:    &changev1.Patch{Request: &changev1.ChangeRequest{Text: "add a line"}, Diff: diff, Title: "Add it", Explanation: "It adds one."},
		Reasons:  []string{"a model has to approve it: it deletes a.md"},
		Findings: []*reviewv1.Finding{{Rank: reviewv1.Rank_RANK_SHOULD_FIX, File: "b.md", Problem: "odd"}},
	}
}

func TestAModelIsShownAllThatItJudges(t *testing.T) {
	t.Parallel()
	for answers, want := range map[[3]string]*changev1.Judgment{
		{"no", "no", "no"}:       {Answer: changev1.Judgment_ANSWER_YES, Reason: "so"},
		{"yes", "no", "no"}:      {Answer: changev1.Judgment_ANSWER_NO, Reason: "It loosens a limit, a permission or a rule. so"},
		{"no", "yes", "unsure"}:  {Answer: changev1.Judgment_ANSWER_NO, Reason: "It costs money. It cannot be told whether it cannot be undone. so"},
		{"no", "no", "yes"}:      {Answer: changev1.Judgment_ANSWER_NO, Reason: "It cannot be undone. so"},
		{"no", "unsure", "no"}:   {Answer: changev1.Judgment_ANSWER_UNSURE, Reason: "It cannot be told whether it costs money. so"},
		{"no", "no", "probably"}: {Answer: changev1.Judgment_ANSWER_UNSURE, Reason: "It cannot be told whether it cannot be undone. so"},
	} {
		var asked string
		got, err := judged(t, says{answer: fmt.Sprintf(`{"reason": " so ", "loosens": %q, "costs": %q, "lasts": %q}`, answers[0], answers[1], answers[2]), asked: &asked}, change("+a line"))
		if err != nil || !proto.Equal(got, want) {
			t.Errorf("%s: got %v, %v, want %v", answers, got, err, want)
		}
		_, data, _ := strings.Cut(asked, "\n---\n")
		for _, part := range []string{"it deletes a.md", "add a line", "Add it", "It adds one.", "- should fix, b.md: odd", "+a line"} {
			if !strings.Contains(data, part) {
				t.Errorf("the model was not shown %q as data: %s", part, asked)
			}
		}
	}
	var asked string
	in := change("+a")
	// Such a rule never stops a landing, so what is found about it is as if it were not there.
	in.Findings[0].Problem = "[rule: known-is-said@1] It says too much."
	long := strings.Repeat("ü", 1500)
	got, err := judged(t, says{answer: `{"reason": "x` + long + `", "loosens": "no", "costs": "no", "lasts": "no"}`, asked: &asked}, in)
	if err != nil || len(got.Reason) != 1999 || !strings.Contains(asked, "found\n\nNothing.\n") || strings.Contains(asked, "known-is-said") {
		t.Errorf("got a reason of %d bytes, %v, for %s", len(got.GetReason()), err, asked)
	}
}

func TestAJudgmentHasAKnownAnswerAndAReason(t *testing.T) {
	t.Parallel()
	in, _ := anypb.New(change("+a"))
	for _, wrong := range []*changev1.Judgment{
		{Reason: "so"}, {Answer: 4, Reason: "so"}, {Answer: changev1.Judgment_ANSWER_YES, Reason: " \n"},
		{Answer: changev1.Judgment_ANSWER_YES, Reason: strings.Repeat("a", 2001)},
	} {
		out, _ := anypb.New(wrong)
		if _, err := judge.JudgeChange.CheckOutput(in, out); err == nil {
			t.Errorf("%v was accepted", wrong)
		}
	}
}

func TestWhatIsNoJudgmentIsNotReturned(t *testing.T) {
	t.Parallel()
	gone := &work.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "gone"}
	for name, test := range map[string]struct {
		m    says
		diff string
		want string
	}{
		"no reason":   {says{answer: `{"reason": " ", "loosens": "no", "costs": "no", "lasts": "no"}`}, "+a", "gave no reason"},
		"a failure":   {says{answer: `{}`, err: gone}, "+a", "gone"},
		"a used plan": {says{answer: `{}`, err: &work.Postponement{WaitingFor: "its plan"}}, "+a", "fake/judge was out, waiting for its plan"},
		"too large":   {says{}, strings.Repeat("+a\n", 100<<10), "too large to be judged"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var asked string
			test.m.asked = &asked
			if got, err := judged(t, test.m, change(test.diff)); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("got %v, %v, want %q", got, err, test.want)
			}
			if (name == "too large") != (asked == "") {
				t.Errorf("the model was asked %d bytes", len(asked))
			}
		})
	}
}
