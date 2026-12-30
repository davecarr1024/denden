package publish_test

import (
	"fmt"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/review"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

// standingIn has Codex give the second opinion as well, after an attempt by Claude.
func standingIn(t *testing.T, plan string) func(any) {
	t.Helper()
	change := func(one *taskv1.Task) {
		if !strings.HasSuffix(one.GetId(), "/next/second") || len(one.Attempts) == 0 {
			return
		}
		asked := &reviewv1.SecondOpinionRequest{}
		if one.Contract == review.SecondOpinion.Name {
			if err := one.CompleteInput.UnmarshalTo(asked); err != nil {
				t.Error(err)
			}
			one.CompleteInput, _ = anypb.New(&reviewv1.AvailableOpinionRequest{Material: asked.Material})
			one.Contract = review.AvailableOpinion.Name
		}
		one.Attempts = []*taskv1.Attempt{{Implementation: "claude-code/b"}, {Implementation: "codex/a", StandsInFor: plan, State: taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED}}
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

// theOther has Claude give the first review as well, after an attempt by Codex, in a project
// with an invariant.
func theOther(t *testing.T, plan string) func(any) {
	t.Helper()
	change := func(one *taskv1.Task) {
		if strings.HasSuffix(one.GetId(), "/next/review/defects") && len(one.Attempts) > 0 {
			one.Attempts = []*taskv1.Attempt{{Implementation: "codex/a"}, {Implementation: "claude-code/b", StandsInFor: plan, State: taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED}}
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

func TestAReviewStandsInOnlyForAnOrdinaryChangeAndAUsedUpPlan(t *testing.T) {
	t.Parallel()
	const (
		undiverse = "no reviews of this commit by two providers are recorded for the work that asks"
		edit      = "echo b >> docs/a.md"
	)
	for name, test := range map[string]struct {
		command, plan, want string
		standIn             func(*testing.T, string) func(any)
	}{
		"an ordinary change":                     {edit, "claude-plan", "", standingIn},
		"a protected file":                       {edit + "; mkdir cmd; echo x > cmd/x", "claude-plan", "a person has to approve it: cmd/x: it holds the rules of approval, or what enforces them; " + undiverse, standingIn},
		"a plan that was not used up":            {edit, "", undiverse, standingIn},
		"the first review of an ordinary change": {edit, "codex-plan", "", theOther},
		"the first review of a protected file":   {edit + "; mkdir cmd; echo x > cmd/x", "codex-plan", "a person has to approve it: cmd/x: it holds the rules of approval, or what enforces them; " + undiverse, theOther},
		"a first plan that was not used up":      {edit, "", undiverse, theOther},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o, in := opened(t, ordinary, test.command)
			got, err := o.land(in, func() { o.Tasks.Alter(test.standIn(t, test.plan)) })
			if err != nil || strings.Join(got.Reasons, "; ") != test.want || (got.Commit != "") != (test.want == "") {
				t.Errorf("got %v, %v, want %q", got, err, test.want)
			}
		})
	}
}

func TestAPullRequestSaysWhoStoodIn(t *testing.T) {
	t.Parallel()
	const inPlaceOf = "The next one stood in for %s, which was used up. That counts only for a change that a rule may approve.\n\n%s, in task round/next/%s, found"
	for name, test := range map[string]struct {
		standIn func(any)
		want    []string
		again   bool
	}{
		"for the second opinion": {standingIn(t, "claude-plan"), []string{
			fmt.Sprintf(inPlaceOf, "claude-plan", "codex", "second"), "codex, in task round/next/review, found",
		}, false},
		"for the first review": {theOther(t, "codex-plan"), []string{
			fmt.Sprintf(inPlaceOf, "codex-plan", "claude-code", "review"), "claude-code, in task round/next/second, found",
			"**" + publish.ReadAgain + ":** only claude-code has seen this change, because codex-plan was used up.",
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o, _ := opened(t, ordinary, "echo b >> docs/a.md")
			patch := o.patch("echo c >> docs/a.md")
			head, err := o.publish("again", patch)
			if err != nil {
				t.Fatal(err)
			}
			o.hub.Finish(head.Branch, "success")
			o.round("round", head.Repository.Commit, func(p *work.Plan) {
				o.Tasks.Alter(test.standIn)
				if _, err := work.Outcome(p, work.Step(p, "open", publish.OpenChange, &changev1.OpenChangeRequest{
					Patch: patch, Checked: &changev1.Checked{Head: head, Result: changev1.Checked_RESULT_PASSED},
					Review: "round/next/review", SecondOpinion: "round/next/second",
				})); err != nil {
					t.Error(err)
				}
			})
			_, bodies := o.hub.Pulls()
			for _, want := range test.want {
				if !strings.Contains(bodies[2], want) {
					t.Errorf("the pull request does not say %q: %q", want, bodies[2])
				}
			}
			if strings.Contains(bodies[2], publish.ReadAgain) != test.again {
				t.Errorf("whether to read it again: %q", bodies[2])
			}
		})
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
