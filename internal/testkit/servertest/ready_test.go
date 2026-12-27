//go:build integration

package servertest_test

import (
	"testing"

	"connectrpc.com/connect"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	viewv1 "github.com/davecarr1024/denden/gen/denden/view/v1"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

func TestReadyServerAnswersItsClients(t *testing.T) {
	t.Parallel()
	server := servertest.Start(t, dbtest.URL(dbtest.New(t)))
	server.WaitReady()

	_, knowledgeErr := server.Knowledge.GetVersion(t.Context(), connect.NewRequest(&knowledgev1.GetVersionRequest{Item: "missing"}))
	_, viewErr := server.Views.RetireView(t.Context(), connect.NewRequest(&viewv1.RetireViewRequest{Id: 1, Reason: "missing"}))
	_, taskErr := server.Tasks.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: "missing"}))

	if connect.CodeOf(knowledgeErr) != connect.CodeNotFound {
		t.Errorf("get version = %v, want not found", knowledgeErr)
	}
	if connect.CodeOf(viewErr) != connect.CodeNotFound {
		t.Errorf("retire view = %v, want not found", viewErr)
	}
	if connect.CodeOf(taskErr) != connect.CodeNotFound {
		t.Errorf("get task = %v, want not found", taskErr)
	}
}
