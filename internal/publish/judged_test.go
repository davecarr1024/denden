package publish_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/judge"
	"github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

const byModel = `{"landing": {"by": "denden"}, "approval": [{"effect": "it lasts", "step": "model", "files": ["docs/"]}]}`

func TestAnAssessmentNamesWhoWroteWhatAModelMayApprove(t *testing.T) {
	t.Parallel()
	const edit = "echo b >> docs/a.md"
	for name, test := range map[string]struct {
		setting, command string
		other            bool // Another patch than the one that was written.
		want             []string
	}{
		"a model may approve it":             {setting: byModel, command: edit, want: []string{"round/write"}},
		"a rule may":                         {setting: ordinary, command: edit},
		"only a person may":                  {setting: byModel, command: edit + "; mkdir cmd; echo x > cmd/x"},
		"a person lands every change":        {setting: strings.Replace(byModel, "denden", "person", 1), command: edit},
		"nobody is known to have it written": {setting: byModel, command: edit, other: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o, in := opened(t, test.setting, test.command)
			patch := proto.CloneOf(in.Patch)
			if test.other {
				patch.Title = "Another"
			}
			o.round("round", in.PullRequest.Head.Repository.Commit, func(p *work.Plan) {
				got, err := work.Outcome(p, work.Step(p, "assess", publish.AssessChange, &changev1.AssessChangeRequest{Patch: patch}))
				if err != nil || !slices.Equal(got.Writers, test.want) {
					t.Errorf("got %v, %v, want the writers %q", got, err, test.want)
				}
			})
		})
	}
}

func TestAnAssessmentWaitsForTheRecordOfWhoWrote(t *testing.T) {
	t.Parallel()
	o, in := opened(t, byModel, "echo b >> docs/a.md")
	o.round("round", in.PullRequest.Head.Repository.Commit, func(p *work.Plan) {
		o.Tasks.Next("List", worktest.Refused(connect.CodeInvalidArgument))
		got, err := work.Outcome(p, work.Step(p, "assess", publish.AssessChange, &changev1.AssessChangeRequest{Patch: in.Patch}))
		if err != nil || !slices.Equal(got.Writers, []string{"round/write"}) || len(o.Task("round/next/assess").Attempts) != 2 {
			t.Errorf("got %v, %v, want who wrote the change after a second attempt", got, err)
		}
	})
}

func TestNobodyJudgesWhatTwoProvidersWrote(t *testing.T) {
	t.Parallel()
	o, in := opened(t, byModel, "echo b >> docs/a.md")
	o.round("round", in.PullRequest.Head.Repository.Commit, func(p *work.Plan) {
		o.Tasks.Alter(func(response any) {
			listed, ok := response.(*taskv1.ListResponse)
			if !ok {
				return
			}
			// The patch that was written, and a repair that returned the same one.
			i := slices.IndexFunc(listed.Tasks, func(one *taskv1.Task) bool { return one.Contract == develop.WriteChange.Name })
			published := slices.IndexFunc(listed.Tasks, func(one *taskv1.Task) bool { return one.Id == "round/next/publish" })
			repair := proto.CloneOf(listed.Tasks[i])
			repair.Id, repair.Contract = "round/fix", develop.FixChange.Name
			repair.Attempts = []*taskv1.Attempt{{Implementation: "another/model"}}
			head := &changev1.Head{}
			if err := listed.Tasks[published].Outcome.GetValue().UnmarshalTo(head); err != nil {
				t.Error(err)
			}
			repaired, err := anypb.New(&changev1.FixChangeRequest{Patch: in.Patch, Checked: &changev1.Checked{Head: head}})
			if err != nil {
				t.Error(err)
			}
			repair.CompleteInput = repaired
			listed.Tasks = slices.Insert(listed.Tasks, 0, repair)
		})
		if _, err := work.Outcome(p, work.Step(p, "publish", publish.PublishChange, &changev1.PublishChangeRequest{Patch: in.Patch})); err != nil {
			t.Error(err)
		}
		got, err := work.Outcome(p, work.Step(p, "assess", publish.AssessChange, &changev1.AssessChangeRequest{Patch: in.Patch}))
		if err != nil || len(got.Reasons) != 1 || len(got.Writers) != 0 {
			t.Errorf("got %v, %v, want no writers", got, err)
		}
	})
}

type refusing struct{ reviewer }

func (refusing) Ask(context.Context, string, string) (model.Answer, error) {
	return model.Answer{Output: []byte(`{"reason": "It @breaks\na promise.", "answer": "no"}`), Usage: &taskv1.Usage{}}, nil
}

func TestAPullRequestSaysWhatAModelThinksOfLandingIt(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		other  bool   // The judgment is about another patch.
		unlike string // Whose work the judge was kept from.
		shown  bool
		passes bool // The judge hands it off.
	}{
		"kept from the writer":    {unlike: "round/write", shown: true},
		"handed off by the judge": {unlike: "round/write", passes: true},
		"kept from someone else":  {unlike: "round/next/prepare"},
		"kept from nobody":        {},
		"about another patch":     {unlike: "round/write", other: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o, _ := opened(t, byModel, "echo b >> docs/a.md")
			o.wrote = o.patch("echo c >> docs/a.md")
			head, err := o.publish("new", o.wrote)
			if err != nil {
				t.Fatal(err)
			}
			o.hub.Finish(head.Branch, "success")
			answers := judge.By(refusing{"claude-code/b"}, "plan")
			if test.passes {
				answers = work.Implement(judge.JudgeChange, "claude-code/b", "1", func(ctx context.Context, t *work.Task, in *changev1.JudgeChangeRequest) (work.Result[*changev1.Judgment], error) {
					if strings.HasSuffix(t.ID, "/again") {
						return work.Return(&changev1.Judgment{Answer: changev1.Judgment_ANSWER_NO, Reason: "It breaks."})
					}
					p := work.NewPlan(ctx, t)
					return work.HandOff(work.Step(p, "again", judge.JudgeChange, in), p.Err)
				})
			}
			o.Worker("judge", answers).Start()
			patch := proto.CloneOf(o.wrote)
			if test.other {
				patch.Title = "Another"
			}
			var others []work.Binding
			if test.unlike != "" {
				others = append(others, work.Unlike(test.unlike))
			}
			o.round("round", head.Repository.Commit, func(p *work.Plan) {
				asked := work.Step(p, "judge", judge.JudgeChange, &changev1.JudgeChangeRequest{Patch: patch}, others...)
				if _, err := work.Outcome(p, asked); err != nil {
					t.Error(err)
				}
				if _, err := work.Outcome(p, work.Step(p, "open", publish.OpenChange, &changev1.OpenChangeRequest{
					Patch: o.wrote, Checked: &changev1.Checked{Head: head, Result: changev1.Checked_RESULT_PASSED}, Judgment: asked.ID,
				})); err != nil {
					t.Error(err)
				}
			})
			_, bodies := o.hub.Pulls()
			body := bodies[len(bodies)]
			if strings.Contains(body, "claude-code, in task round/next/judge, says **no**: It ") != test.shown ||
				strings.Contains(body, "May it land?") != test.shown || strings.Contains(body, " @breaks") {
				t.Errorf("the pull request says %q", body)
			}
		})
	}
}
