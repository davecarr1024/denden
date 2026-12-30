package authority_test

import (
	"context"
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

// workersOnly is every call of a worker's job.
var workersOnly = map[string]bool{
	"Claim": true, "Renew": true, "Finish": true, "ReportUsage": true,
	"PutVersion": true, "PutView": true, "ReportReading": true,
}

// byPeople is every call that people make, and whether a worker may make it too. All
// others are open.
var byPeople = map[string]bool{"Submit": true, "Cancel": true, "Answer": false, "RetireView": false}

// nothing records nothing.
func nothing(context.Context, authority.Act) {}

// start serves every service with nothing behind it, so a call that is let
// through is answered with "unimplemented".
func start(t *testing.T) string { t.Helper(); return startWith(t, nothing) }

// startWith has people come in with their name, and records what they do.
func startWith(t *testing.T, record authority.Recorder) string {
	t.Helper()
	guard, mux := authority.Require(authority.Workers{Secret: secret}, record), http.NewServeMux()
	mux.Handle(taskv1connect.NewTaskServiceHandler(taskv1connect.UnimplementedTaskServiceHandler{}, guard))
	mux.Handle(knowledgev1connect.NewKnowledgeServiceHandler(knowledgev1connect.UnimplementedKnowledgeServiceHandler{}, guard))
	mux.Handle(viewv1connect.NewViewServiceHandler(viewv1connect.UnimplementedViewServiceHandler{}, guard))
	mux.Handle(planv1connect.NewPlanServiceHandler(planv1connect.UnimplementedPlanServiceHandler{}, guard))
	server := httptest.NewServer(twoDoors(mux))
	t.Cleanup(server.Close)
	return server.URL
}

// twoDoors has whoever names itself come in by the entrance for people.
func twoDoors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Tailscale-User-Login") != "" {
			authority.Entrance(func(name string) bool { return name != "" })(next).ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// as names who makes a call, as Tailscale's proxy does.
func as(name string) connect.ClientOption {
	return connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, request connect.AnyRequest) (connect.AnyResponse, error) {
			request.Header().Set("Tailscale-User-Login", name)
			return next(ctx, request)
		}
	}))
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
			want, asWorker := connect.CodeUnimplemented, connect.CodeUnimplemented
			if workersOnly[name] {
				want = connect.CodeUnauthenticated
			}
			if worker, ok := byPeople[name]; ok && worker {
				want = connect.CodeUnauthenticated
			} else if ok {
				want, asWorker = connect.CodePermissionDenied, connect.CodePermissionDenied
			}
			if err := call(t, url, method); connect.CodeOf(err) != want {
				t.Errorf("%s without the secret = %v, want %v", name, err, want)
			}
			if err := call(t, url, method, authority.Show(secret)); connect.CodeOf(err) != asWorker {
				t.Errorf("%s as a worker = %v, want %v", name, err, asWorker)
			}
			want = connect.CodeUnimplemented
			if workersOnly[name] {
				want = connect.CodeUnauthenticated
			}
			if err := call(t, url, method, as("ann")); connect.CodeOf(err) != want {
				t.Errorf("%s as a person = %v, want %v", name, err, want)
			}
		}
	}
	for name := range byPeople {
		if !seen[name] {
			t.Errorf("there is no call %s", name)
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

	person := taskv1connect.NewTaskServiceClient(http.DefaultClient, url, as("ann"))

	if _, err := person.Submit(t.Context(), child); connect.CodeOf(err) != connect.CodeUnauthenticated {
		t.Errorf("a child from a person = %v, want a refusal", err)
	}
	_, refused := anyone.Submit(t.Context(), child)
	_, accepted := worker.Submit(t.Context(), child)

	if connect.CodeOf(refused) != connect.CodeUnauthenticated {
		t.Errorf("a child from anyone = %v, want a refusal", refused)
	}
	if connect.CodeOf(accepted) != connect.CodeUnimplemented {
		t.Errorf("a child from a worker = %v, want it let through", accepted)
	}
}
