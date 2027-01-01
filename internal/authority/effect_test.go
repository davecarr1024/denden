package authority_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/drift"
)

// stored are attempts at real contracts, of which Remember alone declares that it writes
// knowledge.
type stored struct{}

func (stored) Get(_ context.Context, r *connect.Request[taskv1.GetRequest]) (*connect.Response[taskv1.GetResponse], error) {
	over := &taskv1.Attempt{Number: 1, Implementation: "program", State: taskv1.AttemptState_ATTEMPT_STATE_EXPIRED}
	active := &taskv1.Attempt{Number: 2, Implementation: "program", State: taskv1.AttemptState_ATTEMPT_STATE_ACTIVE}
	task := &taskv1.Task{Contract: drift.Remember.Name, ContractVersion: drift.Remember.Version, Attempts: []*taskv1.Attempt{over, active}}
	switch r.Msg.Id {
	case "remember":
	case "compare":
		task.Contract, task.ContractVersion = drift.Compare.Name, drift.Compare.Version
	case "newer":
		task.ContractVersion++
	default:
		return nil, connect.NewError(connect.CodeNotFound, errors.New("no such task"))
	}
	return connect.NewResponse(&taskv1.GetResponse{Task: task}), nil
}

func TestAnEffectNeedsARunningAttemptThatDeclaresIt(t *testing.T) {
	t.Parallel()
	writes := []string{knowledgev1connect.KnowledgeServicePutVersionProcedure}
	guard, mux := authority.Require(authority.Workers{Secret: secret, Tasks: stored{}, Kinds: []authority.Kind{
		{Name: "worker", Programs: []string{drift.Remember.Name, drift.Compare.Name}, Calls: writes},
		{Name: "publisher", Programs: []string{"land"}, Calls: writes},
		{Name: "reviewer", Programs: []string{drift.Remember.Name}},
	}}, nothing), http.NewServeMux()
	mux.Handle(knowledgev1connect.NewKnowledgeServiceHandler(knowledgev1connect.UnimplementedKnowledgeServiceHandler{}, guard))
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)

	const through, refused, gone = connect.CodeUnimplemented, connect.CodePermissionDenied, connect.CodeFailedPrecondition
	in := func(task string, attempt int32) string {
		lease, err := proto.Marshal(&taskv1.Lease{Task: task, Attempt: attempt})
		if err != nil {
			t.Fatal(err)
		}
		return connect.EncodeBinaryHeader(lease)
	}
	for name, test := range map[string]struct {
		kind, attempt string
		want          connect.Code
	}{
		"declared":                       {"worker", in("remember", 2), through},
		"not declared":                   {"worker", in("compare", 2), refused},
		"a version that nobody knows":    {"worker", in("newer", 2), connect.CodeUnavailable},
		"an attempt that is over":        {"worker", in("remember", 1), gone},
		"an attempt yet to come":         {"worker", in("remember", 3), gone},
		"a task that is not there":       {"worker", in("none", 1), connect.CodeNotFound},
		"outside of an attempt":          {"worker", "", gone},
		"no lease":                       {"worker", connect.EncodeBinaryHeader([]byte("?")), gone},
		"no encoding":                    {"worker", "?", gone},
		"another kind's attempt":         {"publisher", in("remember", 2), refused},
		"a kind that never writes":       {"reviewer", in("remember", 2), refused},
		"development, declared":          {"", in("remember", 2), through},
		"development, not declared":      {"", in("compare", 2), refused},
		"development, over":              {"", in("remember", 1), gone},
		"development, out of an attempt": {"", "", through},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			shown := secret
			if test.kind != "" {
				shown = authority.SecretOf(test.kind, secret)
			}
			request := connect.NewRequest(&knowledgev1.PutVersionRequest{})
			if test.attempt != "" {
				request.Header().Set("Denden-Attempt-Bin", test.attempt)
			}
			_, err := knowledgev1connect.NewKnowledgeServiceClient(http.DefaultClient, server.URL, authority.Show(shown)).PutVersion(t.Context(), request)
			if connect.CodeOf(err) != test.want {
				t.Errorf("got %v, want %v", err, test.want)
			}
		})
	}
}
