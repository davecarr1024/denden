package publish_test

import (
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

// theOther has Claude give the first review as well, after an attempt by Codex.
func theOther(t *testing.T, plan string) func(any) {
	t.Helper()
	change := func(one *taskv1.Task) {
		if strings.HasSuffix(one.GetId(), "/next/review/defects") && len(one.Attempts) > 0 {
			one.Attempts = []*taskv1.Attempt{{Implementation: "codex/a", Quota: plan, QuotaLimited: true}, {Implementation: "claude-code/b", StandsInFor: plan, State: taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED}}
		}
	}
	return func(response any) {
		switch got := response.(type) {
		case *taskv1.GetResponse:
			change(got.Task)
		case *taskv1.ListResponse:
			for _, one := range got.Tasks {
				change(one)
			}
		}
	}
}

// A project that needs two reviews does not take one provider's twice, even if one of
// them stood in.
func TestAStandInIsNotASecondProvider(t *testing.T) {
	t.Parallel()
	o, in := opened(t, ordinary, "echo b >> docs/a.md")
	got, err := o.land(in, func() { o.Tasks.Alter(theOther(t, "codex-plan")) })
	if want := "no reviews of this commit by two providers are recorded for the work that asks"; err != nil || strings.Join(got.GetReasons(), "; ") != want {
		t.Errorf("got %v, %v, want %q", got, err, want)
	}
}

func TestAPullRequestSaysWhoStoodIn(t *testing.T) {
	t.Parallel()
	o, _ := opened(t, ordinary, "echo b >> docs/a.md")
	patch := o.patch("echo c >> docs/a.md")
	head, err := o.publish("again", patch)
	if err != nil {
		t.Fatal(err)
	}
	o.hub.Finish(head.Branch, "success")
	o.round("round", head.Repository.Commit, func(p *work.Plan) {
		o.Tasks.Alter(theOther(t, "codex-plan"))
		if _, err := work.Outcome(p, work.Step(p, "open", publish.OpenChange, &changev1.OpenChangeRequest{
			Patch: patch, Checked: &changev1.Checked{Head: head, Result: changev1.Checked_RESULT_PASSED},
			Review: "round/next/review", SecondOpinion: "round/next/second",
		})); err != nil {
			t.Error(err)
		}
	})
	_, bodies := o.hub.Pulls()
	for _, want := range []string{
		"**One of two reviews.** Codex was out\n",
		"**" + publish.ReadAgain + ":** only claude-code has seen this change, because codex-plan was used up.",
		"The next one stood in for codex-plan, which was used up.\n\nclaude-code, in task round/next/review, found",
		"claude-code, in task round/next/second, found",
	} {
		if !strings.Contains(bodies[2], want) {
			t.Errorf("the pull request does not say %q: %q", want, bodies[2])
		}
	}
}

func TestAChangeIsOrdinaryIfARuleMayApproveAllOfIt(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		setting, command string
		want             *changev1.Assessment
	}{
		"ordinary":       {ordinary, "echo b >> docs/a.md", &changev1.Assessment{Ordinary: true}},
		"a deleted file": {ordinary, "rm docs/a.md", &changev1.Assessment{Reasons: []string{"a model has to approve it: it deletes docs/a.md"}}},
		"no standards":   {"", "echo b >> docs/a.md", &changev1.Assessment{Reasons: []string{"the project has no .denden/project.json"}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o, in := opened(t, test.setting, test.command)
			got, err := worktest.Await(o.Office, worktest.Ask(o.Office, "assess", publish.AssessChange, &changev1.AssessChangeRequest{Patch: in.Patch}))
			if err != nil || !proto.Equal(got, test.want) {
				t.Errorf("got %v, %v, want %v", got, err, test.want)
			}
		})
	}
}

func TestAPatchThatCannotBeMadeIsNotAssessed(t *testing.T) {
	t.Parallel()
	o, in := opened(t, ordinary, "echo b >> docs/a.md")
	in.Patch.Diff = ""
	if got, err := worktest.Await(o.Office, worktest.Ask(o.Office, "assess", publish.AssessChange, &changev1.AssessChangeRequest{Patch: in.Patch})); err == nil {
		t.Errorf("got %v", got)
	}
}

func TestAnAssessmentSaysOneThing(t *testing.T) {
	t.Parallel()
	in, _ := anypb.New(&changev1.AssessChangeRequest{})
	out, _ := anypb.New(&changev1.Assessment{Ordinary: true, Reasons: []string{"but"}})
	if _, err := publish.AssessChange.CheckOutput(in, out); err == nil {
		t.Error("an ordinary change with a reason against it was accepted")
	}
}

// The first review counts as the one of whoever looked for defects, so two answers of
// one provider never count as two.
func TestAReviewIsOfTheProviderThatLookedForDefects(t *testing.T) {
	t.Parallel()
	for part, want := range map[string]string{
		"simplifications": "",
		"defects":         "no reviews of this commit by two providers are recorded for the work that asks",
	} {
		t.Run(part, func(t *testing.T) {
			t.Parallel()
			o, in := opened(t, ordinary, "echo b >> docs/a.md")
			byClaude := func(one *taskv1.Task) {
				if strings.HasSuffix(one.GetId(), "/next/review/"+part) && len(one.Attempts) > 0 {
					one.Attempts = []*taskv1.Attempt{{Implementation: "claude-code/b", State: taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED}}
				}
			}
			got, err := o.land(in, func() {
				o.Tasks.Alter(func(response any) {
					switch got := response.(type) {
					case *taskv1.GetResponse:
						byClaude(got.Task)
					case *taskv1.ListResponse:
						for _, one := range got.Tasks {
							byClaude(one)
						}
					}
				})
			})
			if err != nil || strings.Join(got.GetReasons(), "; ") != want || (got.GetCommit() != "") != (want == "") {
				t.Errorf("got %v, %v, want %q", got, err, want)
			}
		})
	}
}

func TestAPullRequestSaysThatAPlanWasSpared(t *testing.T) {
	t.Parallel()
	o, _ := opened(t, ordinary, "echo b >> docs/a.md")
	patch := o.patch("echo c >> docs/a.md")
	head, err := o.publish("again", patch)
	if err != nil {
		t.Fatal(err)
	}
	o.hub.Finish(head.Branch, "success")
	o.round("round", head.Repository.Commit, func(p *work.Plan) {
		// Claude took it, and Codex was never asked.
		spared := theOther(t, "codex-plan")
		o.Tasks.Alter(func(response any) {
			spared(response)
			if got, ok := response.(*taskv1.GetResponse); ok && strings.HasSuffix(got.Task.GetId(), "/next/review/defects") && len(got.Task.Attempts) > 0 {
				got.Task.Attempts = got.Task.Attempts[len(got.Task.Attempts)-1:]
			}
		})
		if _, err := work.Outcome(p, work.Step(p, "open", publish.OpenChange, &changev1.OpenChangeRequest{
			Patch: patch, Checked: &changev1.Checked{Head: head, Result: changev1.Checked_RESULT_PASSED},
			Review: "round/next/review", SecondOpinion: "round/next/second",
		})); err != nil {
			t.Error(err)
		}
	})
	_, bodies := o.hub.Pulls()
	for _, want := range []string{
		"**One of two reviews.** Codex was being spared\n",
		"because codex-plan was heading to run out.",
		"The next one stood in for codex-plan, which was heading to run out.",
	} {
		if !strings.Contains(bodies[2], want) {
			t.Errorf("the pull request does not say %q: %q", want, bodies[2])
		}
	}
}
