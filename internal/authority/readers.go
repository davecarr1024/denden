package authority

import (
	"context"
	"errors"
	"regexp"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/structpb"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	planv1 "github.com/davecarr1024/denden/gen/denden/plan/v1"
	"github.com/davecarr1024/denden/gen/denden/plan/v1/planv1connect"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	viewv1 "github.com/davecarr1024/denden/gen/denden/view/v1"
	"github.com/davecarr1024/denden/gen/denden/view/v1/viewv1connect"
	"github.com/davecarr1024/denden/internal/trouble"
)

// Hidden is what a reader sees where a text is.
const Hidden = "…"

// plain are the fields with letters that a reader sees: names of programs, contracts, and
// items, and the IDs that pages link and count by. Every other one may hold what somebody
// wrote, or who did it: a person who answers is the worker of that task. So a new field is
// hidden until somebody decides otherwise.
var plain = fields(map[protoreflect.FullName][]protoreflect.Name{
	"denden.task.v1.Task":       {"id", "contract", "handed_off_to", "unlike"},
	"denden.task.v1.Binding":    {"field", "from"},
	"denden.task.v1.Origin":     {"kind"},
	"denden.task.v1.Attempt":    {"implementation", "implementation_version", "build", "models", "quota", "stands_in_for"},
	"denden.task.v1.Transition": {"task"},
	"denden.task.v1.Failure":    {"cause"},

	"denden.knowledge.v1.Ref":            {"item"},
	"denden.knowledge.v1.Link":           {"relation", "item"},
	"denden.knowledge.v1.VersionSummary": {"type"},

	"denden.view.v1.View":        {"contract"},
	"denden.view.v1.ViewSummary": {"contract"},
	"denden.view.v1.Producer":    {"implementation", "version"},
})

var commit = regexp.MustCompile(`^[0-9a-f]{40}$`)

// formed are the fields that a reader sees only if they look as they should, because whoever
// writes an item or reports a reading can put any text there.
var formed = map[protoreflect.FullName]*regexp.Regexp{
	"denden.change.v1.Repository.name":    regexp.MustCompile(`^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$`),
	"denden.change.v1.Repository.commit":  commit,
	"denden.change.v1.PullRequest.url":    regexp.MustCompile(`^https://github\.com/[A-Za-z0-9-]+/[A-Za-z0-9._-]+/pull/[0-9]+$`),
	"denden.change.v1.Landing.commit":     commit,
	"denden.knowledge.v1.Source.revision": commit,
	"denden.plan.v1.Reading.plan":         regexp.MustCompile(`^(claude|codex)-plan$`),
	"denden.plan.v1.Window.name":          regexp.MustCompile(`^(5-hour|weekly)$`),
}

func fields(of map[protoreflect.FullName][]protoreflect.Name) map[protoreflect.FullName]bool {
	all := map[protoreflect.FullName]bool{}
	for message, names := range of {
		for _, name := range names {
			all[message.Append(name)] = true
		}
	}
	return all
}

// Reader reports whether a request came in by the entrance for people from somebody who may
// only read.
func Reader(ctx context.Context) bool {
	who, acts := Person(ctx)
	return who != "" && !acts
}

// hide takes the texts out of an answer to a reader. What is left keeps its form, so that a
// page still counts and links. The answer is the caller's own: every service makes a new one.
func hide[T any](ctx context.Context, response *connect.Response[T], err error) (*connect.Response[T], error) {
	if !Reader(ctx) {
		return response, err
	}
	if err != nil {
		return nil, wordless(err)
	}
	if message, ok := response.Any().(proto.Message); ok {
		hideIn(message.ProtoReflect())
	}
	return response, nil
}

// wordless is an error of the same kind, without what a service says about it, which can
// quote what was asked or stored.
func wordless(err error) error {
	return connect.NewError(connect.CodeOf(err), errors.New("this cannot be shown"))
}

func hideIn(m protoreflect.Message) {
	switch free := m.Interface().(type) {
	case *anypb.Any:
		inner, err := free.UnmarshalNew()
		// Packed anew, because the address of a type and unknown fields can hold a text too.
		// What this program cannot read goes whole.
		proto.Reset(free)
		if err == nil {
			hideIn(inner.ProtoReflect())
			_ = free.MarshalFrom(inner) // It has just been read, so it can be written.
		}
		return
	case *structpb.Value:
		proto.Reset(free)
		free.Kind = &structpb.Value_StringValue{StringValue: Hidden}
		return
	case *structpb.ListValue:
		proto.Reset(free)
		return
	}
	m.SetUnknown(nil)
	m.Range(func(field protoreflect.FieldDescriptor, value protoreflect.Value) bool {
		switch {
		case plain[field.FullName()]:
		case formed[field.FullName()] != nil && formed[field.FullName()].MatchString(value.String()):
		case field.IsMap(), field.Kind() == protoreflect.BytesKind:
			m.Clear(field) // The keys of a map are texts too.
		case field.Kind() == protoreflect.StringKind && field.IsList():
			for i := range value.List().Len() {
				value.List().Set(i, protoreflect.ValueOfString(Hidden))
			}
		case field.Kind() == protoreflect.StringKind:
			m.Set(field, protoreflect.ValueOfString(Hidden))
		case field.Message() != nil && field.IsList():
			for i := range value.List().Len() {
				hideIn(value.List().Get(i).Message())
			}
		case field.Message() != nil:
			hideIn(value.Message())
		}
		return true
	})
}

// ReadTasks gives the tasks to whoever asks, and a reader no texts.
type ReadTasks struct {
	taskv1connect.TaskServiceClient
}

// Get returns a task.
func (t ReadTasks) Get(ctx context.Context, r *connect.Request[taskv1.GetRequest]) (*connect.Response[taskv1.GetResponse], error) {
	response, err := t.TaskServiceClient.Get(ctx, r)
	return hide(ctx, response, err)
}

// List returns tasks.
func (t ReadTasks) List(ctx context.Context, r *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	response, err := t.TaskServiceClient.List(ctx, r)
	return hide(ctx, response, err)
}

// History returns what happened to the tasks of a request.
func (t ReadTasks) History(ctx context.Context, r *connect.Request[taskv1.HistoryRequest]) (*connect.Response[taskv1.HistoryResponse], error) {
	response, err := t.TaskServiceClient.History(ctx, r)
	return hide(ctx, response, err)
}

// ReadKnowledge gives what is known to whoever asks, and a reader no texts.
type ReadKnowledge struct {
	knowledgev1connect.KnowledgeServiceClient
}

// GetVersion returns a version of an item.
func (k ReadKnowledge) GetVersion(ctx context.Context, r *connect.Request[knowledgev1.GetVersionRequest]) (*connect.Response[knowledgev1.GetVersionResponse], error) {
	response, err := k.KnowledgeServiceClient.GetVersion(ctx, r)
	return hide(ctx, response, err)
}

// ListVersions returns the versions of an item.
func (k ReadKnowledge) ListVersions(ctx context.Context, r *connect.Request[knowledgev1.ListVersionsRequest]) (*connect.Response[knowledgev1.ListVersionsResponse], error) {
	response, err := k.KnowledgeServiceClient.ListVersions(ctx, r)
	return hide(ctx, response, err)
}

// ListItems returns items.
func (k ReadKnowledge) ListItems(ctx context.Context, r *connect.Request[knowledgev1.ListItemsRequest]) (*connect.Response[knowledgev1.ListItemsResponse], error) {
	response, err := k.KnowledgeServiceClient.ListItems(ctx, r)
	return hide(ctx, response, err)
}

// ReadViews gives the stored results to whoever asks, and a reader no texts.
type ReadViews struct {
	viewv1connect.ViewServiceClient
}

// FindView returns the view of an input.
func (v ReadViews) FindView(ctx context.Context, r *connect.Request[viewv1.FindViewRequest]) (*connect.Response[viewv1.FindViewResponse], error) {
	response, err := v.ViewServiceClient.FindView(ctx, r)
	return hide(ctx, response, err)
}

// GetView returns a view.
func (v ReadViews) GetView(ctx context.Context, r *connect.Request[viewv1.GetViewRequest]) (*connect.Response[viewv1.GetViewResponse], error) {
	response, err := v.ViewServiceClient.GetView(ctx, r)
	return hide(ctx, response, err)
}

// ListViews returns views.
func (v ReadViews) ListViews(ctx context.Context, r *connect.Request[viewv1.ListViewsRequest]) (*connect.Response[viewv1.ListViewsResponse], error) {
	response, err := v.ViewServiceClient.ListViews(ctx, r)
	return hide(ctx, response, err)
}

// ReadPlans gives the readings of the plans to whoever asks, and a reader no name that Denden
// does not know.
type ReadPlans struct {
	planv1connect.PlanServiceClient
}

// ListReadings returns the latest reading of each plan.
func (p ReadPlans) ListReadings(ctx context.Context, r *connect.Request[planv1.ListReadingsRequest]) (*connect.Response[planv1.ListReadingsResponse], error) {
	response, err := p.PlanServiceClient.ListReadings(ctx, r)
	return hide(ctx, response, err)
}

// ReadTrouble gives what is wrong to whoever asks, and a reader no titles, which quote tasks,
// nor what to do about them.
func ReadTrouble(report func(context.Context) (trouble.Report, error)) func(context.Context) (trouble.Report, error) {
	return func(ctx context.Context) (trouble.Report, error) {
		found, err := report(ctx)
		if Reader(ctx) {
			if err != nil {
				return trouble.Report{}, wordless(err)
			}
			for _, cases := range [][]trouble.Open{found.Cases, found.Over} {
				for i := range cases {
					cases[i].Key, cases[i].Title, cases[i].Do = "", Hidden, ""
				}
			}
		}
		return found, err
	}
}
