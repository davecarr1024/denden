package authority_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	planv1 "github.com/davecarr1024/denden/gen/denden/plan/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	viewv1 "github.com/davecarr1024/denden/gen/denden/view/v1"

	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	"github.com/davecarr1024/denden/gen/denden/plan/v1/planv1connect"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/gen/denden/view/v1/viewv1connect"
	"github.com/davecarr1024/denden/internal/authority"
)

const secret = "the workers' secret"

// workersOnly is every call of a worker's job. All others are open.
var workersOnly = map[string]bool{
	"Claim": true, "Renew": true, "Finish": true, "ReportUsage": true,
	"PutVersion": true, "PutView": true, "ReportReading": true,
}

// start serves every service with nothing behind it, so a call that is let
// through is answered with "unimplemented".
func start(t *testing.T) string {
	t.Helper()
	guard, mux := authority.Require(secret), http.NewServeMux()
	mux.Handle(taskv1connect.NewTaskServiceHandler(taskv1connect.UnimplementedTaskServiceHandler{}, guard))
	mux.Handle(knowledgev1connect.NewKnowledgeServiceHandler(knowledgev1connect.UnimplementedKnowledgeServiceHandler{}, guard))
	mux.Handle(viewv1connect.NewViewServiceHandler(viewv1connect.UnimplementedViewServiceHandler{}, guard))
	mux.Handle(planv1connect.NewPlanServiceHandler(planv1connect.UnimplementedPlanServiceHandler{}, guard))
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server.URL
}

// call sends a request that may hold anything to a method, as any client could.
func call(t *testing.T, url string, method protoreflect.MethodDescriptor, request proto.Message, options ...connect.ClientOption) error {
	t.Helper()
	path := url + "/" + string(method.Parent().FullName()) + "/" + string(method.Name())
	options = append(options, connect.WithSchema(method), connect.WithResponseInitializer(func(_ connect.Spec, message any) error {
		*message.(*dynamicpb.Message) = *dynamicpb.NewMessage(method.Output())
		return nil
	}))
	_, err := connect.NewClient[dynamicpb.Message, dynamicpb.Message](http.DefaultClient, path, options...).
		CallUnary(t.Context(), connect.NewRequest(dynamic(t, method, request)))
	return err
}

func dynamic(t *testing.T, method protoreflect.MethodDescriptor, request proto.Message) *dynamicpb.Message {
	t.Helper()
	message := dynamicpb.NewMessage(method.Input())
	if request != nil {
		packed, err := proto.Marshal(request)
		if err != nil {
			t.Fatal(err)
		}
		if err := proto.Unmarshal(packed, message); err != nil {
			t.Fatal(err)
		}
	}
	return message
}

func TestOnlyWorkersDoAWorkersJob(t *testing.T) {
	t.Parallel()
	url, seen := start(t), map[string]bool{}
	for _, file := range []protoreflect.FileDescriptor{
		taskv1.File_denden_task_v1_service_proto, knowledgev1.File_denden_knowledge_v1_knowledge_proto,
		viewv1.File_denden_view_v1_view_proto, planv1.File_denden_plan_v1_plan_proto,
	} {
		methods := file.Services().Get(0).Methods()
		for i := range methods.Len() {
			method := methods.Get(i)
			name := string(method.Name())
			seen[name] = true
			if method.IsStreamingClient() || method.IsStreamingServer() {
				t.Errorf("%s streams, and nothing guards that", name)
			}
			want := connect.CodeUnimplemented
			if workersOnly[name] {
				want = connect.CodeUnauthenticated
			}
			for as, options := range map[string][]connect.ClientOption{
				"nobody":                nil,
				"one who guesses":       {authority.Show("a guess")},
				"one who shows none":    {authority.Show("")},
				"nobody, over gRPC-Web": {connect.WithGRPCWeb()},
			} {
				if err := call(t, url, method, nil, options...); connect.CodeOf(err) != want {
					t.Errorf("%s as %s = %v, want %v", name, as, err, want)
				} else if strings.Contains(err.Error(), secret) {
					t.Errorf("%s tells the secret: %v", name, err)
				}
			}
			if err := call(t, url, method, nil, authority.Show(secret)); connect.CodeOf(err) != connect.CodeUnimplemented {
				t.Errorf("%s as a worker = %v, want it let through", name, err)
			}
		}
	}
	for name := range workersOnly {
		if !seen[name] {
			t.Errorf("there is no call %s", name)
		}
	}
}

func TestOnlyWorkersSubmitChildren(t *testing.T) {
	t.Parallel()
	url := start(t)
	// Even an owner that names no attempt makes it a child.
	child := connect.NewRequest(&taskv1.SubmitRequest{Owner: &taskv1.Lease{}, Key: "child"})
	anyone := taskv1connect.NewTaskServiceClient(http.DefaultClient, url)
	worker := taskv1connect.NewTaskServiceClient(http.DefaultClient, url, authority.Show(secret))

	_, refused := anyone.Submit(t.Context(), child)
	_, accepted := worker.Submit(t.Context(), child)

	if connect.CodeOf(refused) != connect.CodeUnauthenticated {
		t.Errorf("a child from anyone = %v, want a refusal", refused)
	}
	if connect.CodeOf(accepted) != connect.CodeUnimplemented {
		t.Errorf("a child from a worker = %v, want it let through", accepted)
	}
}
