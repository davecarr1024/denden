//go:build integration

package develop_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	testingv1 "github.com/davecarr1024/denden/gen/denden/testing/v1"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/publish"
	"github.com/davecarr1024/denden/internal/testkit/githubtest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
	"github.com/davecarr1024/denden/internal/work"
	"github.com/davecarr1024/denden/internal/workspace"
)

const (
	trialSource = "internal/other/source.go"
	trialTarget = "internal/example/example.go"
	trialLimit  = 16 << 10
)

type sourceNeed struct{ Path, Commit, Reason string }

// This trial authorizes exactly one file, independently of the writer.
func (n sourceNeed) read(ctx context.Context, pin workspace.Source) (string, error) {
	if n.Commit != pin.Base || n.Path != trialSource || strings.TrimSpace(n.Reason) == "" || len(n.Reason) > 256 {
		return "", errors.New("outside trial scope")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	files, err := workspace.Open(ctx, pin)
	if err != nil {
		return "", err
	}
	content, ok, err := files.File(ctx, pin.Base, n.Path, trialLimit)
	if err = errors.Join(err, files.Close()); err != nil {
		return "", err
	}
	if !ok || content == "" || !utf8.ValidString(content) || publish.HoldsSecret(content) {
		return "", errors.New("source unavailable")
	}
	return content, nil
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

// Study, Draft and Look are test contracts. The two Draft implementations
// are offline scripts. Neither has credentials or chooses its successor.
func TestWriterResumesWithOneReadOnlySource(t *testing.T) {
	hub := githubtest.New(t, map[string]string{trialSource: "package other\n\nconst Needed = 42\n", trialTarget: "package example\n\nconst Value = 0\n"})
	pin := workspace.Source{Repository: githubtest.Name, Base: hub.Base, Head: hub.Base, LocalRepositories: hub.Repositories}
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
		source := work.Step(p, "source", worktest.Look, &testingv1.LookRequest{Topic: need.Text})
		if _, err = work.Outcome(p, source); err != nil {
			return work.Result[*testingv1.Note]{}, err
		}
		next := work.Step(p, "resume", worktest.Draft, &testingv1.DraftRequest{Style: in.Topic}, work.Bind("subject", source))
		return work.HandOff(next, p.Err)
	})
	o.Worker("planner", plan).Start()
	first := o.Worker("first", work.Implement(worktest.Draft, "first", "1", func(_ context.Context, _ *work.Task, _ *testingv1.DraftRequest) (work.Result[*testingv1.Note], error) {
		need, err := json.Marshal(sourceNeed{trialSource, hub.Base, "Check the value of Needed"})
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
	o.Worker("reader", work.Implement(worktest.Look, "read", "1", func(ctx context.Context, _ *work.Task, in *testingv1.LookRequest) (work.Result[*testingv1.Note], error) {
		var need sourceNeed
		if err := json.Unmarshal([]byte(in.Topic), &need); err != nil {
			return work.Result[*testingv1.Note]{}, err
		}
		text, err := need.read(ctx, pin)
		if err != nil {
			return work.Result[*testingv1.Note]{}, err
		}
		return work.Return(tt.Note(text))
	})).Start()
	o.Until(h.ID+"/resume", "ready after lost reply", ready)
	o.Until(h.ID, "replayed handoff", func(task *taskv1.Task) bool { return task.State == tt.HandedOff })
	o.Worker("replacement", work.Implement(worktest.Draft, "replacement", "1", func(ctx context.Context, task *work.Task, in *testingv1.DraftRequest) (work.Result[*testingv1.Note], error) {
		w := develop.Writer{Answerer: trialAnswer{hub.Base}, LocalRepositories: hub.Repositories}
		pinned := new(changev1.ChangeRequest)
		if err := protojson.Unmarshal([]byte(in.Style), pinned); err != nil {
			return work.Result[*testingv1.Note]{}, err
		}
		patch, err := w.TrialEdit(ctx, task, pinned, trialSource, in.GetSubject().GetText())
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
	if o.Tasks.Calls("Submit") < 5 {
		t.Error("lost submission was not retried")
	}
}

func TestSourceTrialRejectsUntrustedRequests(t *testing.T) {
	hub := githubtest.New(t, map[string]string{trialSource: "package other\n", trialTarget: "package example\n"})
	pin := workspace.Source{Repository: githubtest.Name, Base: hub.Base, Head: hub.Base, LocalRepositories: hub.Repositories}
	for _, need := range []sourceNeed{
		{trialTarget, hub.Base, "not authorized"},
		{trialSource, hub.Base, " "},
		{trialSource, "HEAD", "wrong revision"},
		{"../" + trialSource, hub.Base, "outside scope"},
	} {
		if text, err := need.read(t.Context(), pin); err == nil || text != "" {
			t.Errorf("accepted %v", need)
		}
	}
	huge := githubtest.New(t, map[string]string{trialSource: strings.Repeat("x", trialLimit+1)})
	need := sourceNeed{trialSource, huge.Base, "too large"}
	text, err := need.read(t.Context(), workspace.Source{Repository: githubtest.Name, Base: huge.Base, Head: huge.Base, LocalRepositories: huge.Repositories})
	var refused *workspace.Refusal
	if !errors.As(err, &refused) || text != "" {
		t.Fatalf("oversized lookup: %v", err)
	}
}
