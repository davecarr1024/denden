package authority_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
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

// call sends an empty request to a method, as any client could.
func call(t *testing.T, url string, method protoreflect.MethodDescriptor, options ...connect.ClientOption) error {
	t.Helper()
	path := url + "/" + string(method.Parent().FullName()) + "/" + string(method.Name())
	options = append(options, connect.WithSchema(method), connect.WithResponseInitializer(func(_ connect.Spec, message any) error {
		*message.(*dynamicpb.Message) = *dynamicpb.NewMessage(method.Output())
		return nil
	}))
	_, err := connect.NewClient[dynamicpb.Message, dynamicpb.Message](http.DefaultClient, path, options...).
		CallUnary(t.Context(), connect.NewRequest(dynamicpb.NewMessage(method.Input())))
	return err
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
			if err := call(t, url, method); connect.CodeOf(err) != want {
				t.Errorf("%s without the secret = %v, want %v", name, err, want)
			}
			if err := call(t, url, method, authority.Show(secret)); connect.CodeOf(err) != connect.CodeUnimplemented {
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

func TestNothingButTheSecretWillDo(t *testing.T) {
	t.Parallel()
	url := start(t)
	for as, options := range map[string][]connect.ClientOption{
		"a guess":          {authority.Show("a guess")},
		"nothing":          {authority.Show("")},
		"a prefix":         {authority.Show(secret[:len(secret)-1])},
		"none by gRPC-Web": {connect.WithGRPCWeb()},
	} {
		_, err := taskv1connect.NewTaskServiceClient(http.DefaultClient, url, options...).
			Claim(t.Context(), connect.NewRequest(&taskv1.ClaimRequest{}))
		if connect.CodeOf(err) != connect.CodeUnauthenticated || strings.Contains(err.Error(), secret) {
			t.Errorf("a claim that shows %s = %v, want a refusal that does not tell the secret", as, err)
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
