//go:build integration

package passkeytest

import (
	"strings"
	"testing"

	"connectrpc.com/connect"

	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/decision"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

// Ask has a worker submit a question as root/approve. The single hex digit
// naming the root also names the commit in this test repository.
func Ask(t *testing.T, tasks taskv1connect.TaskServiceClient, root string, q *decisionv1.ApproveRequest) {
	t.Helper()
	q.Repository, q.Head = "owner/project", strings.Repeat(root, 40)
	AskForHead(t, tasks, root, q)
}

// AskForHead opens a question for the repository and commit already in q.
func AskForHead(t *testing.T, tasks taskv1connect.TaskServiceClient, root string, q *decisionv1.ApproveRequest) {
	t.Helper()
	parent := tt.Look(root).Request(root, nil)
	if _, err := tasks.Submit(t.Context(), connect.NewRequest(parent)); err != nil {
		t.Fatal(err)
	}
	claimed, err := tasks.Claim(t.Context(), connect.NewRequest(&taskv1.ClaimRequest{
		Worker: "worker", Offers: []*taskv1.Offer{{
			Contract: parent.Contract, ContractVersion: parent.ContractVersion, Implementation: "pen", ImplementationVersion: "1",
		}},
	}))
	if err != nil || claimed.Msg.Task.GetId() != root {
		t.Fatalf("claim %s: %v", root, err)
	}
	ask := tt.Any(decision.Approve.Name, q).Request("approve", claimed.Msg.Lease)
	if _, err := tasks.Submit(t.Context(), connect.NewRequest(ask)); err != nil {
		t.Fatal(err)
	}
}
