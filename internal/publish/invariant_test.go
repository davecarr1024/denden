package publish

import (
	"context"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	reviewv1 "github.com/davecarr1024/denden/gen/denden/review/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/github"
	"github.com/davecarr1024/denden/internal/project"
	"github.com/davecarr1024/denden/internal/review"
	"github.com/davecarr1024/denden/internal/work"
	"github.com/davecarr1024/denden/internal/workspace"
)

type reviewsOnly struct {
	taskv1connect.TaskServiceClient
	tasks map[string]*taskv1.Task
}

func (s reviewsOnly) Get(_ context.Context, r *connect.Request[taskv1.GetRequest]) (*connect.Response[taskv1.GetResponse], error) {
	return connect.NewResponse(&taskv1.GetResponse{Task: s.tasks[r.Msg.Id]}), nil
}

func (s reviewsOnly) List(context.Context, *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	return connect.NewResponse(&taskv1.ListResponse{}), nil
}

func TestInvariantRequiredToLand(t *testing.T) {
	const repo = "davecarr1024/denden"
	change := &reviewv1.Change{Repository: repo, Base: "a", Head: "b"}
	pack := func(message proto.Message) *anypb.Any {
		value, err := anypb.New(message)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	done := func(name string, input, value proto.Message, provider string) *taskv1.Task {
		return &taskv1.Task{State: taskv1.State_STATE_SUCCEEDED, Contract: name, Input: pack(input),
			Attempts: []*taskv1.Attempt{{Implementation: provider}},
			Outcome:  &taskv1.Outcome{Kind: &taskv1.Outcome_Value{Value: pack(value)}}}
	}
	tasks := map[string]*taskv1.Task{
		"round/r": done(review.ReviewChange.Name, &reviewv1.ReviewChangeRequest{Change: change}, &reviewv1.Findings{}, "plan"),
		"round/m": done(review.Prepare.Name, &reviewv1.PrepareReviewRequest{Change: change}, &reviewv1.Material{}, "git"),
		"round/s": done(review.SecondOpinion.Name, &reviewv1.SecondOpinionRequest{}, &reviewv1.Findings{}, "claude-code/a"),
	}
	tasks["round/s"].Id = "round/s"
	tasks["round/s"].Bindings = []*taskv1.Binding{{From: "m"}}
	p := Publisher{Hub: github.Client{Repository: repo}, Tasks: reviewsOnly{tasks: tasks}}
	for name, alter := range map[string]func(*reviewv1.ProjectReport){
		"pass":                            func(*reviewv1.ProjectReport) {},
		"pass by whoever is available":    func(*reviewv1.ProjectReport) {},
		"unknown to whoever is available": func(r *reviewv1.ProjectReport) { r.Verdict = reviewv1.Verdict_VERDICT_UNKNOWN },
		"unknown":                         func(r *reviewv1.ProjectReport) { r.Verdict = reviewv1.Verdict_VERDICT_UNKNOWN },
		"another version":                 func(r *reviewv1.ProjectReport) { r.Ref.Version++ },
		"another head":                    func(r *reviewv1.ProjectReport) { r.Change.Head = "c" },
		"older reviewer":                  nil,
		"absent reviewer":                 nil,
		"old contract":                    func(*reviewv1.ProjectReport) {},
	} {
		t.Run(name, func(t *testing.T) {
			r := &reviewv1.ProjectReport{Change: proto.CloneOf(change), Ref: project.Composition(repo), Verdict: reviewv1.Verdict_VERDICT_PASS,
				File: "worker.go", Quote: "work.HandOff", Evidence: "The scheduler takes over.", Defects: &reviewv1.Findings{}}
			tasks["round/r"].ContractVersion = review.ReviewChange.Version
			if name == "old contract" {
				tasks["round/r"].ContractVersion = 1
			}
			switch {
			case name == "absent reviewer":
				delete(tasks, "round/r/defects")
			case alter == nil:
				tasks["round/r/defects"] = done(review.FindDefects.Name, &reviewv1.FindDefectsRequest{}, &reviewv1.Findings{}, "codex/a")
			default:
				alter(r)
				tasks["round/r/defects"] = done(review.FindProjectDefects.Name, &reviewv1.FindProjectDefectsRequest{}, r, "codex/a")
				if strings.HasSuffix(name, "available") {
					tasks["round/r/defects"].Contract = review.AvailableProjectDefects.Name
				}
			}
			reasons, err := p.unreviewed(t.Context(), &work.Task{ID: "round/land"}, commit{id: "b", source: workspace.Source{Base: "a"}},
				&changev1.LandChangeRequest{Review: "round/r", SecondOpinion: "round/s"})
			if name == "older reviewer" && len(reasons) != 1 {
				t.Errorf("legacy provider did review the change: %v", reasons)
			}
			if err != nil || (strings.HasPrefix(name, "pass") && len(reasons) != 0) || (!strings.HasPrefix(name, "pass") && !strings.Contains(strings.Join(reasons, " "), "project invariant")) {
				t.Errorf("reasons = %v, error = %v", reasons, err)
			}
		})
	}
}

func TestALongTextSaysThatItGoesOn(t *testing.T) {
	t.Parallel()
	if got := shown(strings.Repeat("ü", maxShown)); len(got) > maxShown+200 || !strings.HasSuffix(got, "which are linked below.") {
		t.Errorf("got %d bytes that end with %q", len(got), got[len(got)-40:])
	}
}
