package authority_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/structpb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	planv1 "github.com/davecarr1024/denden/gen/denden/plan/v1"
	"github.com/davecarr1024/denden/gen/denden/plan/v1/planv1connect"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	testingv1 "github.com/davecarr1024/denden/gen/denden/testing/v1"
	viewv1 "github.com/davecarr1024/denden/gen/denden/view/v1"
	"github.com/davecarr1024/denden/gen/denden/view/v1/viewv1connect"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/trouble"
)

// oneTask answers every request for a task with this one.
type oneTask struct {
	taskv1connect.TaskServiceClient
	task *taskv1.Task
}

func (o oneTask) Get(context.Context, *connect.Request[taskv1.GetRequest]) (*connect.Response[taskv1.GetResponse], error) {
	if o.task == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("no such task"))
	}
	return connect.NewResponse(&taskv1.GetResponse{Task: proto.CloneOf(o.task)}), nil
}

// comesIn is the context of a request by somebody at the entrance, where ann may act.
func comesIn(t *testing.T, login string) (ctx context.Context) {
	t.Helper()
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", http.NoBody)
	r.Header.Set("Tailscale-User-Login", login)
	authority.Entrance(authority.Only([]string{"ann"}))(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		ctx = r.Context()
	})).ServeHTTP(httptest.NewRecorder(), r)
	return ctx
}

func pack(t *testing.T, m proto.Message) *anypb.Any {
	t.Helper()
	packed, err := anypb.New(m)
	if err != nil {
		t.Fatal(err)
	}
	return packed
}

func TestAReaderGetsTheFormOfATaskWithoutItsTexts(t *testing.T) {
	t.Parallel()
	list, err := structpb.NewValue([]any{"private", 4711.0, true})
	if err != nil {
		t.Fatal(err)
	}
	named := pack(t, &testingv1.Note{Text: "x"})
	named.TypeUrl = "private/" + string(named.MessageName())
	named.ProtoReflect().SetUnknown(protowire.AppendString(protowire.AppendTag(nil, 99, protowire.BytesType), "private"))
	odd := structpb.NewBoolValue(true)
	odd.ProtoReflect().SetUnknown(protowire.AppendString(protowire.AppendTag(nil, 99, protowire.BytesType), "private"))
	free := &structpb.Struct{Fields: map[string]*structpb.Value{"private": list}}
	later := &taskv1.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "private", Cause: "ask-1/write"}
	later.ProtoReflect().SetUnknown(protowire.AppendString(protowire.AppendTag(nil, 99, protowire.BytesType), "private"))
	at := strings.Repeat("a1", 20)
	whole := &taskv1.Task{
		Id: "ask-1", Contract: "a.Contract", WaitingFor: "private", Unlike: []string{"b"},
		Origin: &taskv1.Origin{Kind: "github", Link: "https://example.invalid/private"},
		Input: pack(t, &changev1.DevelopChangeRequest{Request: &changev1.ChangeRequest{
			Text: "private", MayChange: []string{"private", "private"}, Repository: &changev1.Repository{Name: "a/b", Commit: at},
		}}),
		CompleteInput: &anypb.Any{TypeUrl: "type.googleapis.com/not.Known", Value: []byte("private")},
		Outcome:       &taskv1.Outcome{Kind: &taskv1.Outcome_Failure{Failure: later}},
		Attempts:      []*taskv1.Attempt{{Worker: "w", Explanation: "private", FinishedBy: []byte("private"), Models: []string{"m"}, Usage: &taskv1.Usage{Microdollars: 5}}},
	}
	get := func(ctx context.Context) *taskv1.Task {
		got, err := authority.ReadTasks{TaskServiceClient: oneTask{task: whole}}.Get(ctx, connect.NewRequest(&taskv1.GetRequest{}))
		if err != nil {
			t.Fatal(err)
		}
		return got.Msg.Task
	}
	// Workers read by their own address, and are nobody at the entrance.
	for who, ctx := range map[string]context.Context{"ann": comesIn(t, "ann"), "a worker": t.Context()} {
		if got := get(ctx); !proto.Equal(got, whole) {
			t.Errorf("%s does not get the whole task: %v", who, got)
		}
	}
	for _, login := range []string{"eve", ""} {
		want := &taskv1.Task{
			Id: "ask-1", Contract: "a.Contract", WaitingFor: "…", Unlike: []string{"b"},
			Origin: &taskv1.Origin{Kind: "github", Link: "…"},
			Input: pack(t, &changev1.DevelopChangeRequest{Request: &changev1.ChangeRequest{
				Text: "…", MayChange: []string{"…", "…"}, Repository: &changev1.Repository{Name: "a/b", Commit: at},
			}}),
			CompleteInput: &anypb.Any{},
			Outcome: &taskv1.Outcome{Kind: &taskv1.Outcome_Failure{Failure: &taskv1.Failure{
				Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "…", Cause: "ask-1/write",
			}}},
			Attempts: []*taskv1.Attempt{{Worker: "…", Explanation: "…", Models: []string{"m"}, Usage: &taskv1.Usage{Microdollars: 5}}},
		}
		if got := get(comesIn(t, login)); !proto.Equal(got, want) {
			t.Errorf("%q gets %s\nwant %s", login, protojson.Format(got), protojson.Format(want))
		}
	}

	for name, value := range map[string]proto.Message{
		"a map":          &testingv1.DraftRequest{Style: "private"},
		"a free value":   list,
		"an odd value":   odd,
		"a free list":    list.GetListValue(),
		"a free form":    free,
		"the address":    named,
		"a revision":     &knowledgev1.Source{Revision: "private"},
		"a repository":   &changev1.Repository{Name: "private", Commit: "private " + at},
		"an address":     &changev1.PullRequest{Url: "https://github.com/a/b/pull/1?private"},
		"a landing":      &changev1.Landing{Commit: "private"},
		"a list of many": &decisionv1.Brief{Title: "private", Options: []*decisionv1.Option{{Key: "private", Label: "private"}, {Label: "private"}}},
	} {
		whole = &taskv1.Task{Input: pack(t, value)}
		got := get(comesIn(t, "eve"))
		if strings.Contains(string(got.Input.Value), "private") {
			t.Errorf("%s keeps a text that has no field", name)
		}
		inner, err := got.Input.UnmarshalNew()
		if err != nil {
			t.Fatal(err)
		}
		if text := protojson.Format(inner); strings.Contains(text, "private") || strings.Contains(text, "4711") || strings.Contains(text, "true") {
			t.Errorf("%s keeps what it says: %s", name, text)
		}
	}
	whole = &taskv1.Task{Input: pack(t, &knowledgev1.Source{Uri: "private", Revision: at})}
	source := &knowledgev1.Source{}
	if err := get(comesIn(t, "eve")).Input.UnmarshalTo(source); err != nil || source.Revision != at {
		t.Errorf("a commit is hidden: %v, %v", source, err)
	}
	pull := &changev1.PullRequest{}
	const url = "https://github.com/a/b/pull/12"
	whole = &taskv1.Task{Input: pack(t, &changev1.PullRequest{Url: url})}
	if err := get(comesIn(t, "eve")).Input.UnmarshalTo(pull); err != nil || pull.Url != url {
		t.Errorf("a pull request is hidden: %v, %v", pull, err)
	}
	missing := authority.ReadTasks{TaskServiceClient: oneTask{}}
	if _, err := missing.Get(comesIn(t, "eve"), connect.NewRequest(&taskv1.GetRequest{})); connect.CodeOf(err) != connect.CodeNotFound || strings.Contains(err.Error(), "such") {
		t.Errorf("a task that is not there = %v", err)
	}
	if _, err := missing.Get(comesIn(t, "ann"), connect.NewRequest(&taskv1.GetRequest{})); err == nil || !strings.Contains(err.Error(), "no such task") {
		t.Errorf("ann is told %v", err)
	}
}

func TestAReaderSeesThatSomethingIsWrongAndNotItsWords(t *testing.T) {
	t.Parallel()
	report := authority.ReadTrouble(func(context.Context) (trouble.Report, error) {
		return trouble.Report{
			Cases: []trouble.Open{{Key: "ended|private", Title: "private", Task: "ask-1", NeedsOwner: true, Do: "private"}},
			Over:  []trouble.Open{{Key: "ended|private", Title: "private", Task: "ask-1", NeedsOwner: true, Do: "private"}},
		}, nil
	})
	for login, want := range map[string]trouble.Open{
		"ann": {Key: "ended|private", Title: "private", Task: "ask-1", NeedsOwner: true, Do: "private"},
		"eve": {Title: "…", Task: "ask-1", NeedsOwner: true},
	} {
		if got, err := report(comesIn(t, login)); err != nil || got.Cases[0] != want || got.Over[0] != want {
			t.Errorf("%s sees %+v, %v", login, got, err)
		}
	}
}

func TestAReaderIsNotToldWhyTroubleCannotBeRead(t *testing.T) {
	t.Parallel()
	report := authority.ReadTrouble(func(context.Context) (trouble.Report, error) {
		return trouble.Report{Cases: []trouble.Open{{Title: "private"}}}, errors.New("private")
	})
	if got, err := report(comesIn(t, "eve")); err == nil || strings.Contains(err.Error(), "private") || len(got.Cases) != 0 {
		t.Errorf("eve sees %+v, %v", got, err)
	}
	if _, err := report(comesIn(t, "ann")); err == nil || err.Error() != "private" {
		t.Errorf("ann is told %v", err)
	}
}

func TestAReaderSeesOnlyThePlansThatDendenKnows(t *testing.T) {
	t.Parallel()
	got := said(t, "eve", authority.ReadPlans{PlanServiceClient: written{}}.ListReadings)
	for _, name := range []string{"claude-plan", "codex-plan", "5-hour", "weekly"} {
		if !strings.Contains(got, name) {
			t.Errorf("%s is hidden: %s", name, got)
		}
	}
}

// written answers every reading call with a text.
type written struct {
	taskv1connect.TaskServiceClient
	knowledgev1connect.KnowledgeServiceClient
	viewv1connect.ViewServiceClient
	planv1connect.PlanServiceClient
}

func (written) ListReadings(context.Context, *connect.Request[planv1.ListReadingsRequest]) (*connect.Response[planv1.ListReadingsResponse], error) {
	return connect.NewResponse(&planv1.ListReadingsResponse{Readings: []*planv1.Reading{
		{Plan: "claude-plan", Windows: []*planv1.Window{{Name: "5-hour"}, {Name: "private"}}},
		{Plan: "codex-plan", Windows: []*planv1.Window{{Name: "weekly"}}},
		{Plan: "private", Windows: []*planv1.Window{{Name: "weekly private"}}},
	}}), nil
}

func (written) List(context.Context, *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	return connect.NewResponse(&taskv1.ListResponse{Tasks: []*taskv1.Task{{WaitingFor: "private"}}}), nil
}

func (written) History(context.Context, *connect.Request[taskv1.HistoryRequest]) (*connect.Response[taskv1.HistoryResponse], error) {
	return connect.NewResponse(&taskv1.HistoryResponse{Transitions: []*taskv1.Transition{{Why: "private"}}}), nil
}

func (written) GetVersion(context.Context, *connect.Request[knowledgev1.GetVersionRequest]) (*connect.Response[knowledgev1.GetVersionResponse], error) {
	return connect.NewResponse(&knowledgev1.GetVersionResponse{Version: &knowledgev1.Version{Source: &knowledgev1.Source{Uri: "private"}}}), nil
}

func (written) ListVersions(context.Context, *connect.Request[knowledgev1.ListVersionsRequest]) (*connect.Response[knowledgev1.ListVersionsResponse], error) {
	return connect.NewResponse(&knowledgev1.ListVersionsResponse{Versions: []*knowledgev1.VersionSummary{{Source: &knowledgev1.Source{Uri: "private"}}}}), nil
}

func (written) ListItems(context.Context, *connect.Request[knowledgev1.ListItemsRequest]) (*connect.Response[knowledgev1.ListItemsResponse], error) {
	return connect.NewResponse(&knowledgev1.ListItemsResponse{Items: []*knowledgev1.VersionSummary{{Source: &knowledgev1.Source{Uri: "private"}}}}), nil
}

func (written) FindView(context.Context, *connect.Request[viewv1.FindViewRequest]) (*connect.Response[viewv1.FindViewResponse], error) {
	return connect.NewResponse(&viewv1.FindViewResponse{Retirement: &viewv1.Retirement{Reason: "private"}}), nil
}

func (written) GetView(context.Context, *connect.Request[viewv1.GetViewRequest]) (*connect.Response[viewv1.GetViewResponse], error) {
	return connect.NewResponse(&viewv1.GetViewResponse{View: &viewv1.View{Retirement: &viewv1.Retirement{Reason: "private"}}}), nil
}

func (written) ListViews(context.Context, *connect.Request[viewv1.ListViewsRequest]) (*connect.Response[viewv1.ListViewsResponse], error) {
	return connect.NewResponse(&viewv1.ListViewsResponse{Views: []*viewv1.ViewSummary{{Retirement: &viewv1.Retirement{Reason: "private"}}}}), nil
}

// said is what a call answers a login.
func said[In, Out any](t *testing.T, login string, call func(context.Context, *connect.Request[In]) (*connect.Response[Out], error)) string {
	t.Helper()
	response, err := call(comesIn(t, login), connect.NewRequest(new(In)))
	if err != nil {
		t.Fatal(err)
	}
	message, ok := response.Any().(proto.Message)
	if !ok {
		t.Fatalf("%T is no message", response.Any())
	}
	return protojson.Format(message)
}

func TestNoReadingCallGivesAReaderATextThatItHolds(t *testing.T) {
	t.Parallel()
	tasks, items, views := authority.ReadTasks{TaskServiceClient: written{}}, authority.ReadKnowledge{KnowledgeServiceClient: written{}}, authority.ReadViews{ViewServiceClient: written{}}
	for name, ask := range map[string]func(login string) string{
		"List":         func(login string) string { return said(t, login, tasks.List) },
		"History":      func(login string) string { return said(t, login, tasks.History) },
		"GetVersion":   func(login string) string { return said(t, login, items.GetVersion) },
		"ListVersions": func(login string) string { return said(t, login, items.ListVersions) },
		"ListItems":    func(login string) string { return said(t, login, items.ListItems) },
		"FindView":     func(login string) string { return said(t, login, views.FindView) },
		"GetView":      func(login string) string { return said(t, login, views.GetView) },
		"ListViews":    func(login string) string { return said(t, login, views.ListViews) },
		"ListReadings": func(login string) string {
			return said(t, login, authority.ReadPlans{PlanServiceClient: written{}}.ListReadings)
		},
	} {
		if got := ask("ann"); !strings.Contains(got, "private") {
			t.Errorf("%s keeps the text from ann: %s", name, got)
		}
		if got := ask("eve"); strings.Contains(got, "private") || !strings.Contains(got, authority.Hidden) {
			t.Errorf("%s gives eve %s", name, got)
		}
	}
}
