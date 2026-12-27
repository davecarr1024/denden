//go:build integration

package servertest_test

import (
	"testing"

	"connectrpc.com/connect"

	platformv1 "github.com/davecarr1024/denden/gen/denden/platform/v1"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

func TestReadyServerAnswersItsClient(t *testing.T) {
	t.Parallel()
	server := servertest.Start(t, dbtest.URL(dbtest.New(t)))
	server.WaitReady()

	_, err := server.Notes.GetNote(t.Context(), connect.NewRequest(&platformv1.GetNoteRequest{Key: "missing"}))

	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Errorf("get = %v, want not found", err)
	}
}
