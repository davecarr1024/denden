//go:build integration

package develop_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	testingv1 "github.com/davecarr1024/denden/gen/denden/testing/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
)

const (
	trialSource = "internal/other/source.go"
	trialTarget = "internal/example/example.go"
)

func trialLookup(pin *changev1.Repository) *changev1.ResolveSourceRequest {
	return &changev1.ResolveSourceRequest{Repository: pin, AllowedPath: trialSource,
		Need: &changev1.SourceNeed{Commit: pin.Commit, Path: trialSource, Reason: changev1.SourceNeed_REASON_DECLARATION}}
}

type trialAnswer struct{ base string }

func (trialAnswer) Name() string           { return "replacement" }
func (trialAnswer) MaxMicrodollars() int64 { return 0 }
func (a trialAnswer) Ask(_ context.Context, question, _ string) (model.Answer, error) {
	var facts struct {
		Commit string            `json:"commit"`
		Files  map[string]string `json:"files"`
		Source map[string]string `json:"read_only_source"`
	}
	text := strings.TrimSpace(question)
	if err := json.Unmarshal([]byte(text[strings.LastIndexByte(text, '\n')+1:]), &facts); err != nil {
		return model.Answer{}, errors.New("missing question facts")
	}
	if _, editable := facts.Files[trialSource]; editable || facts.Files[trialTarget] == "" {
		return model.Answer{}, errors.New("wrong editable files")
	}
	if facts.Commit != a.base || !strings.Contains(facts.Source[trialSource], "const Needed = 42") {
		return model.Answer{}, errors.New("missing pinned source")
	}
	return model.Answer{Usage: &taskv1.Usage{}, Output: []byte(`{"title":"Use the supplied value","explanation":"Match the other package.","edits":[{"path":"internal/example/example.go","contents":"package example\n\nconst Value = 42\n"}]}`)}, nil
}

// Study and Draft are test contracts. ResolveSource is a real contract. The two Draft implementations
// are offline scripts. Neither has credentials or chooses its successor.
func TestWriterResumesWithOneReadOnlySource(t *testing.T) {
	hub := githubtest.New(t, map[string]string{trialSource: "package other\n\nconst Needed = 42\n", trialTarget: "package example\n\nconst Value = 0\n"})

	request := asking(hub.Base)
	request.Repository.Name = githubtest.Name
	request.Text = "Match the other package's value in " + trialTarget
	request.MayChange = []string{trialTarget}
	encoded, err := protojson.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	o := worktest.Real(t, time.Minute)
	plan := work.Implement(worktest.Study, "plan", "1", func(ctx context.Context, task *work.Task, in *testingv1.StudyRequest) (work.Result[*testingv1.Note], error) {
		p := work.NewPlan(ctx, task)
		first := work.Step(p, "first", worktest.Draft, &testingv1.DraftRequest{Style: in.Topic})
		need, err := work.Outcome(p, first)
		if err != nil {
			return work.Result[*testingv1.Note]{}, err
		}
		lookup := trialLookup(request.Repository)
		if err := protojson.Unmarshal([]byte(need.Text), lookup.Need); err != nil {
			return work.Result[*testingv1.Note]{}, err
		}
		source := work.Step(p, "source", develop.ResolveSource, lookup)
		resolved, err := work.Outcome(p, source)
		if err != nil {
			return work.Result[*testingv1.Note]{}, err
		}
		if resolved.Source == nil {
			return work.Result[*testingv1.Note]{}, errors.New("no authorized source")
		}
		ref := resolved.Source
		next := work.Step(p, "resume", worktest.Draft, &testingv1.DraftRequest{Style: in.Topic, Subject: tt.Note(ref.Path), Named: map[string]*testingv1.Note{"repository": tt.Note(ref.Repository.Name), "commit": tt.Note(ref.Repository.Commit)}})
		return work.HandOff(next, p.Err)
	})
	o.Worker("planner", plan).Start()
	first := o.Worker("first", work.Implement(worktest.Draft, "first", "1", func(_ context.Context, _ *work.Task, _ *testingv1.DraftRequest) (work.Result[*testingv1.Note], error) {
		need, err := protojson.Marshal(trialLookup(request.Repository).Need)
		if err != nil {
			return work.Result[*testingv1.Note]{}, err
		}
		return work.Return(tt.Note(string(need)))
	})).Start()
	h, err := work.Submit(t.Context(), work.Client{Tasks: o.Tasks, CapMicrodollars: 25}, "trial", worktest.Study, &testingv1.StudyRequest{Topic: string(encoded)})
	if err != nil {
		t.Fatal(err)
	}
	ready := func(task *taskv1.Task) bool { return task.State == tt.Ready }
	o.Until(h.ID+"/source", "ready", ready)
	first.Stop()
	first.Wait()
	o.Tasks.Next("Submit", worktest.AnswerLost)
	o.Worker("reader", develop.SourceReader{LocalRepositories: hub.Repositories}.Implementation()).Start()
	o.Until(h.ID+"/resume", "ready after lost reply", ready)
	o.Until(h.ID, "replayed handoff", func(task *taskv1.Task) bool { return task.State == tt.HandedOff })
	o.Worker("replacement", work.Implement(worktest.Draft, "replacement", "1", func(ctx context.Context, task *work.Task, in *testingv1.DraftRequest) (work.Result[*testingv1.Note], error) {
		w := develop.Writer{Answerer: trialAnswer{hub.Base}, LocalRepositories: hub.Repositories}
		pinned := new(changev1.ChangeRequest)
		if err := protojson.Unmarshal([]byte(in.Style), pinned); err != nil {
			return work.Result[*testingv1.Note]{}, err
		}
		ref := &changev1.SourceReference{Path: in.Subject.GetText(), Repository: &changev1.Repository{Name: in.Named["repository"].GetText(), Commit: in.Named["commit"].GetText()}}
		patch, err := w.TrialEdit(ctx, task, pinned, trialLookup(pinned.Repository), ref)
		if err != nil {
			return work.Result[*testingv1.Note]{}, err
		}
		if !proto.Equal(request, patch.Request) {
			return work.Result[*testingv1.Note]{}, errors.New("changed request")
		}
		return work.Return(tt.Note(patch.Diff))
	})).Start()
	result, err := worktest.Await(o, h)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Text, "+const Value = 42") || strings.Contains(result.Text, trialSource) || o.Task(h.ID).CapMicrodollars != 25 {
		t.Fatalf("unexpected trial result: %s", result.Text)
	}
	for _, step := range []string{"first", "source", "resume"} {
		if got := len(o.Task(h.ID + "/" + step).Attempts); got != 1 {
			t.Errorf("%s attempts = %d", step, got)
		}
	}
	for _, step := range []string{"source", "resume"} {
		rec := o.Task(h.ID + "/" + step)
		raw, err := proto.Marshal(rec)
		if err != nil || strings.Contains(string(raw), "const Needed = 42") {
			t.Fatalf("unexpected source in %s history or serialization error: %v", step, err)
		}
	}
	if o.Tasks.Calls("Submit") < 5 {
		t.Error("lost submission was not retried")
	}
}

func TestSourceTrialOmitsUnavailableFile(t *testing.T) {
	hub := githubtest.New(t, map[string]string{trialSource: strings.Repeat("x", 16<<10+1)})
	o := worktest.Real(t, time.Minute)
	o.Worker("reader", develop.SourceReader{LocalRepositories: hub.Repositories}.Implementation()).Start()
	h := worktest.Ask(o, "omit", develop.ResolveSource, trialLookup(&changev1.Repository{Name: githubtest.Name, Commit: hub.Base}))
	result, err := worktest.Await(o, h)
	if err != nil || result.Source != nil || len(o.Task(h.ID).Attempts) != 1 {
		t.Fatalf("expected an omitted file after one lookup: %v", err)
	}
}
