package authority_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"

	planv1 "github.com/davecarr1024/denden/gen/denden/plan/v1"
	"github.com/davecarr1024/denden/gen/denden/plan/v1/planv1connect"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/authority"
)

// kinds are two kinds with a model, of which one also runs a program, and one without.
var kinds = []authority.Kind{
	{Name: "writer", Provider: "ann", Plan: "ann-plan", Models: []string{"write", "judge"}, Calls: []string{planv1connect.PlanServiceReportReadingProcedure}},
	{Name: "reviewer", Provider: "bob", Plan: "bob-plan", Models: []string{"review"}, Programs: []string{"prepare"}},
	{Name: "publisher", Programs: []string{"land"}, Calls: []string{taskv1connect.TaskServiceSubmitProcedure, taskv1connect.TaskServiceCancelProcedure}},
}

// attempts are the tasks that a lease can be about.
type attempts struct{}

func (attempts) Get(_ context.Context, r *connect.Request[taskv1.GetRequest]) (*connect.Response[taskv1.GetResponse], error) {
	made := map[string]*taskv1.Task{
		"a-review":   {Contract: "review", Attempts: []*taskv1.Attempt{{Number: 1, Implementation: "bob/large"}}},
		"a-material": {Contract: "prepare", Attempts: []*taskv1.Attempt{{Number: 1, Implementation: "git"}}},
		"a-write": {Contract: "write", Attempts: []*taskv1.Attempt{
			{Number: 1, Implementation: "bob/large"}, {Number: 2, Implementation: "ann/large"},
		}},
	}[r.Msg.Id]
	if made == nil {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("no such task"))
	}
	return connect.NewResponse(&taskv1.GetResponse{Task: made}), nil
}

func TestAWorkerDoesOnlyTheWorkOfItsKind(t *testing.T) {
	t.Parallel()
	guard, mux := authority.Require(authority.Workers{Secret: secret, Kinds: kinds, Tasks: attempts{}}, nothing), http.NewServeMux()
	mux.Handle(taskv1connect.NewTaskServiceHandler(taskv1connect.UnimplementedTaskServiceHandler{}, guard))
	mux.Handle(planv1connect.NewPlanServiceHandler(planv1connect.UnimplementedPlanServiceHandler{}, guard))
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	// through is how nothing answers a call that was let through.
	const through, other = connect.CodeUnimplemented, connect.CodePermissionDenied
	onPlan := func(contract, implementation, plan string) *taskv1.ClaimRequest {
		return &taskv1.ClaimRequest{Offers: []*taskv1.Offer{{Contract: contract, Implementation: implementation, Quota: plan}}}
	}
	// claim draws on the plan of whoever the implementation is named after.
	claim := func(contract, implementation string) *taskv1.ClaimRequest {
		plan := ""
		if provider, _, ok := strings.Cut(implementation, "/"); ok {
			plan = provider + "-plan"
		}
		return onPlan(contract, implementation, plan)
	}
	lease := func(task string, attempt int32) *taskv1.Lease { return &taskv1.Lease{Task: task, Attempt: attempt} }
	for name, test := range map[string]struct {
		kind    string
		request any
		want    connect.Code
	}{
		"its model's work":              {"writer", claim("write", "ann/small"), through},
		"another model's work":          {"writer", claim("review", "ann/small"), other},
		"the name of another provider":  {"writer", claim("write", "bob/small"), other},
		"no provider's name":            {"writer", claim("write", "somebody"), other},
		"a program's work":              {"reviewer", claim("prepare", "git"), through},
		"a program's work, by a model":  {"reviewer", claim("prepare", "bob/small"), other},
		"a model's work, by a program":  {"reviewer", claim("review", "git"), other},
		"a registration":                {"writer", &taskv1.ClaimRequest{Registrations: claim("land", "x").Offers}, other},
		"a landing":                     {"publisher", claim("land", "github"), through},
		"a model's name, without one":   {"publisher", claim("land", "ann/small"), other},
		"a kind that is not there":      {"nobody", claim("write", "ann/small"), connect.CodeUnauthenticated},
		"its own attempt":               {"writer", &taskv1.RenewRequest{Lease: lease("a-write", 2)}, through},
		"finishing its attempt":         {"reviewer", &taskv1.FinishRequest{Lease: lease("a-review", 1)}, through},
		"finishing a review of others":  {"writer", &taskv1.FinishRequest{Lease: lease("a-review", 1)}, other},
		"another's attempt at its work": {"writer", &taskv1.ReportUsageRequest{Lease: lease("a-write", 1)}, other},
		"a child of its attempt":        {"writer", &taskv1.SubmitRequest{Owner: lease("a-write", 2), Contract: "write"}, through},
		"a landing as its child":        {"writer", &taskv1.SubmitRequest{Owner: lease("a-write", 2), Contract: "land"}, other},
		"other work of its kind":        {"writer", &taskv1.SubmitRequest{Owner: lease("a-write", 2), Contract: "judge"}, other},
		"a child of a program":          {"reviewer", &taskv1.SubmitRequest{Owner: lease("a-material", 1), Contract: "review"}, through},
		"on another plan":               {"writer", onPlan("write", "ann/small", "bob-plan"), other},
		"for money":                     {"writer", onPlan("write", "ann/small", ""), other},
		"a program on a plan":           {"reviewer", onPlan("prepare", "git", "bob-plan"), other},
		"a child of another's":          {"publisher", &taskv1.SubmitRequest{Owner: lease("a-review", 1)}, other},
		"an attempt yet to come":        {"writer", &taskv1.FinishRequest{Lease: lease("a-write", 3)}, connect.CodeFailedPrecondition},
		"no attempt":                    {"writer", &taskv1.FinishRequest{}, connect.CodeFailedPrecondition},
		"a task that is not there":      {"writer", &taskv1.FinishRequest{Lease: lease("none", 1)}, connect.CodeNotFound},
		"a request from GitHub":         {"publisher", &taskv1.SubmitRequest{Key: "a"}, through},
		"a request by a model's worker": {"writer", &taskv1.SubmitRequest{Key: "a"}, other},
		"a cancellation":                {"publisher", &taskv1.CancelRequest{Id: "a"}, through},
		"another's cancellation":        {"reviewer", &taskv1.CancelRequest{Id: "a"}, other},
		"a reading of its plan":         {"writer", &planv1.ReportReadingRequest{Reading: &planv1.Reading{Plan: "ann-plan"}}, through},
		"a reading of another's plan":   {"writer", &planv1.ReportReadingRequest{Reading: &planv1.Reading{Plan: "bob-plan"}}, other},
		"a reading without a plan":      {"publisher", &planv1.ReportReadingRequest{}, other},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			show := authority.Show(authority.SecretOf(test.kind, secret))
			tasks, err := taskv1connect.NewTaskServiceClient(http.DefaultClient, server.URL, show), error(nil)
			switch r := test.request.(type) {
			case *taskv1.ClaimRequest:
				_, err = tasks.Claim(t.Context(), connect.NewRequest(r))
			case *taskv1.RenewRequest:
				_, err = tasks.Renew(t.Context(), connect.NewRequest(r))
			case *taskv1.FinishRequest:
				_, err = tasks.Finish(t.Context(), connect.NewRequest(r))
			case *taskv1.ReportUsageRequest:
				_, err = tasks.ReportUsage(t.Context(), connect.NewRequest(r))
			case *taskv1.SubmitRequest:
				_, err = tasks.Submit(t.Context(), connect.NewRequest(r))
			case *taskv1.CancelRequest:
				_, err = tasks.Cancel(t.Context(), connect.NewRequest(r))
			case *planv1.ReportReadingRequest:
				_, err = planv1connect.NewPlanServiceClient(http.DefaultClient, server.URL, show).ReportReading(t.Context(), connect.NewRequest(r))
			}
			if connect.CodeOf(err) != test.want {
				t.Errorf("got %v, want %v", err, test.want)
			}
		})
	}
}

// scripts/den.sh makes the same with sha256sum.
func TestTheSecretOfAKindStaysAsScriptsMakeIt(t *testing.T) {
	t.Parallel()
	if got, want := authority.SecretOf("writer", "abc"), "3a0d0943facfe2225dbc83a12e87b7d30641bb1bc020a0ab29c6989cda165f94"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestTheSecretTellsTheKind(t *testing.T) {
	t.Parallel()
	kindOf := authority.Workers{Secret: secret, Kinds: kinds}.KindOf()
	for shown, want := range map[string]string{authority.SecretOf("reviewer", secret): "reviewer", secret: "any", "made up": ""} {
		if got := kindOf(http.Header{"Authorization": {"Bearer " + shown}}); got != want {
			t.Errorf("the kind is %q, want %q", got, want)
		}
	}
}
