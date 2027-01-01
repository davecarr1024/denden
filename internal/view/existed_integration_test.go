//go:build integration

package view_test

import (
	"testing"

	"connectrpc.com/connect"
)

func TestPutViewSaysWhetherAViewWasStoredFirst(t *testing.T) {
	t.Parallel()
	views := start(t)
	put := func(value int64, existed bool) {
		t.Helper()
		response, err := views.client.PutView(t.Context(), connect.NewRequest(putSum(t, terms(1, 2), value)))
		if err != nil {
			t.Fatalf("put view: %v", err)
		}
		if response.Msg.Existed != existed {
			t.Errorf("storing %d says that a view existed: %t, want %t", value, response.Msg.Existed, existed)
		}
	}

	put(3, false)
	put(100, true)
	// Even an equal value belongs to whoever stored it.
	put(3, true)
}
