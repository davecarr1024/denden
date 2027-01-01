package publish_test

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/judge"
	"github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

const byModel = `{"landing": {"by": "denden", "judged": true}, "approval": [{"effect": "it lasts", "step": "model", "files": ["docs/"]}]}`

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
		"a person may":                       {setting: byModel, command: edit + "; mkdir cmd; echo x > cmd/x", want: []string{"round/write"}},
		"only the owner may":                 {setting: byModel, command: edit + "; echo x >> docs/decisions.md"},
		"the project has no model judge":     {setting: unjudgedDocs, command: edit},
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
	for name, first := range map[string]bool{"the repair comes first": true, "the repair comes last": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			twoWrote(t, first)
		})
	}
}

func twoWrote(t *testing.T, repairFirst bool) {
	t.Helper()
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
			repair.Attempts = []*taskv1.Attempt{{Implementation: "another/model", State: taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED}}
			head := &changev1.Head{}
			if err := listed.Tasks[published].Outcome.GetValue().UnmarshalTo(head); err != nil {
				t.Error(err)
			}
			repaired, err := anypb.New(&changev1.FixChangeRequest{Patch: in.Patch, Checked: &changev1.Checked{Head: head}})
			if err != nil {
				t.Error(err)
			}
			repair.CompleteInput = repaired
			at := len(listed.Tasks)
			if repairFirst {
				at = 0
			}
			listed.Tasks = slices.Insert(listed.Tasks, at, repair)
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
	return model.Answer{Output: []byte(`{"reason": "It @breaks\na promise.", "loosens": "yes", "costs": "no", "lasts": "no"}`), Usage: &taskv1.Usage{}}, nil
}

func TestAPullRequestSaysWhatAModelThinksOfLandingIt(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		other  bool   // The judgment is about another patch.
		untold bool   // The judge was not told why it was asked.
		unlike string // Whose work the judge was kept from.
		shown  bool
		passes bool // The judge hands it off.
	}{
		"kept from the writer":    {unlike: "round/write", shown: true},
		"handed off by the judge": {unlike: "round/write", passes: true},
		"kept from someone else":  {unlike: "round/next/prepare"},
		"kept from nobody":        {},
		"about another patch":     {unlike: "round/write", other: true},
		"not told all":            {unlike: "round/write", untold: true},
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
			reasons := []string{"a model has to approve it: docs/a.md: it lasts"}
			if test.untold {
				reasons = nil
			}
			var others []work.Binding
			if test.unlike != "" {
				others = append(others, work.Unlike(test.unlike))
			}
			o.round("round", head.Repository.Commit, func(p *work.Plan) {
				asked := work.Step(p, "judge", judge.JudgeChange, &changev1.JudgeChangeRequest{Patch: patch, Reasons: reasons}, others...)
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
			if strings.Contains(body, "claude-code, in task round/next/judge, says **no**: It loosens a limit, a permission or a rule. It ") != test.shown ||
				strings.Contains(body, "May it land without the owner?") != test.shown || strings.Contains(body, " @breaks") {
				t.Errorf("the pull request says %q", body)
			}
		})
	}
}

const unjudgedDocs = `{"landing": {"by": "denden"}, "approval": [{"effect": "it lasts", "step": "model", "files": ["docs/"]}]}`

// sure is a judge that gives one answer on whether a change loosens anything.
type sure struct {
	reviewer
	answer string
}

func (s sure) Ask(context.Context, string, string) (model.Answer, error) {
	return model.Answer{Output: []byte(`{"reason": "so", "loosens": "` + s.answer + `", "costs": "no", "lasts": "no"}`), Usage: &taskv1.Usage{}}, nil
}

// toJudge is what a judge of a change is asked once both reviews are in.
func (o office) toJudge(in *changev1.LandChangeRequest, reasons ...string) *changev1.JudgeChangeRequest {
	o.t.Helper()
	asked := &changev1.JudgeChangeRequest{Patch: proto.CloneOf(in.Patch), Reasons: reasons}
	for _, by := range []string{in.Review, in.SecondOpinion} {
		found := &reviewv1.Findings{}
		if err := o.Task(by).Outcome.GetValue().UnmarshalTo(found); err != nil {
			o.t.Error(err)
		}
		asked.Findings = append(asked.Findings, found.Findings...)
	}
	return asked
}

func TestAModelsYesLandsWhatIsNotLeftToTheOwner(t *testing.T) {
	t.Parallel()
	const (
		edit   = "echo b >> docs/a.md"
		needed = "a model has to approve it: docs/a.md: it lasts"
		none   = "no single judgment by a model of another provider than the writer's, which was told what holds now, is recorded; " + needed
	)
	// The writer of these tests is of the provider "round".
	for name, test := range map[string]struct {
		setting, command, answer string
		asked                    int
		ask                      func(*changev1.JudgeChangeRequest)
		alter                    func(*taskv1.Task)
		want                     string
		lost                     bool // The first look at the record fails.
		landed                   bool // By a person, before it is this change's turn.
	}{
		"it loosens nothing":                     {want: ""},
		"it loosens nothing, looked up again":    {lost: true},
		"what a person may approve":              {command: edit + "; mkdir cmd; echo x > cmd/x"},
		"what no policy names":                   {command: edit + "; mkdir internal/other; echo x > internal/other/x"},
		"a large change":                         {command: "seq 401 >> docs/a.md"},
		"it loosens something":                   {answer: "yes", want: "a model says no to it, in task round/next/judge0; " + needed},
		"it is not sure":                         {answer: "unsure", want: "a model says unsure to it, in task round/next/judge0; " + needed},
		"it is not sure, but a person landed it": {answer: "unsure", landed: true, lost: true},
		"nobody was asked":                       {asked: -1, want: none},
		"two were asked":                         {asked: 1, want: none},
		"a project that did not choose this":     {setting: unjudgedDocs, want: needed},
		"a file of the rules":                    {command: edit + "; echo x >> docs/decisions.md", want: needed + "; the owner has to approve it: docs/decisions.md: it holds what the owner has decided"},
		"it was not told the reasons":            {ask: func(in *changev1.JudgeChangeRequest) { in.Reasons = nil }, want: none},
		"it was not told a finding":              {ask: func(in *changev1.JudgeChangeRequest) { in.Findings = in.Findings[1:] }, want: none},
		"it judged another patch":                {ask: func(in *changev1.JudgeChangeRequest) { in.Patch.Title = "Another" }, want: none},
		"the writer judged it": {alter: func(one *taskv1.Task) {
			for _, attempt := range one.Attempts {
				attempt.Implementation = "round/other"
			}
		}, want: none},
		"it was handed off": {alter: func(one *taskv1.Task) { one.HandedOffTo = "round/next/judge0/again" }, want: none},
		"a reused answer after another's failure": {alter: func(one *taskv1.Task) {
			for _, attempt := range one.Attempts {
				attempt.State = taskv1.AttemptState_ATTEMPT_STATE_FAILED
			}
		}, want: none},
		"a reused answer":         {alter: func(one *taskv1.Task) { one.Attempts = nil }, want: none},
		"it was kept from nobody": {alter: func(one *taskv1.Task) { one.Unlike = nil }, want: none},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			o, in := opened(t, cmp.Or(test.setting, byModel), cmp.Or(test.command, edit))
			o.Worker("judge", judge.By(sure{"claude-code/b", cmp.Or(test.answer, "no")}, "plan")).Start()
			in.Review, in.SecondOpinion = "round/next/review", "round/next/second"
			var got *changev1.Landing
			o.round("round", in.PullRequest.Head.Repository.Commit, func(p *work.Plan) {
				assessed, err := work.Outcome(p, work.Step(p, "assess", publish.AssessChange, &changev1.AssessChangeRequest{Patch: in.Patch}))
				if err != nil {
					t.Error(err)
				}
				asked := o.toJudge(in, assessed.Reasons...)
				if test.ask != nil {
					test.ask(asked)
				}
				for i := range test.asked + 1 {
					if _, err := work.Outcome(p, work.Step(p, fmt.Sprint("judge", i), judge.JudgeChange, asked, work.Unlike("round/write"))); err != nil {
						t.Error(err)
					}
				}
				if test.alter != nil {
					o.Tasks.Alter(func(response any) {
						if listed, ok := response.(*taskv1.ListResponse); ok {
							for _, one := range listed.Tasks {
								if one.Contract == judge.JudgeChange.Name {
									test.alter(one)
								}
							}
						}
					})
				}
				if test.landed {
					o.hub.Land(in.PullRequest.Head.Branch)
				}
				if test.lost {
					o.Tasks.Next("List", worktest.Refused(connect.CodeInvalidArgument))
				}
				if got, err = landing(p, "land", in); err != nil {
					t.Error(err)
				}
			})
			if want := map[bool]string{true: "claude-code: so"}[test.want == "" && !test.landed]; got.GetCleared() != want {
				t.Errorf("%q cleared it, want %q", got.GetCleared(), want)
			}
			if strings.Join(got.GetReasons(), "; ") != test.want || (got.GetCommit() != "") != (test.want == "") {
				t.Errorf("got %v, want %q", got, test.want)
			}
		})
	}
}
