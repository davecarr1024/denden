package rpcerr_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/davecarr1024/denden/internal/rpcerr"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

func TestStorageLogsTheCauseButDoesNotReturnIt(t *testing.T) {
	t.Parallel()
	logs := &servertest.Logs{}

	err := rpcerr.Storage(t.Context(), logs.Logger(), "put version", errors.New("secret database detail"))

	if got, want := err.Error(), "unavailable: storage is unavailable"; got != want {
		t.Errorf("error = %q, want %q", got, want)
	}
	logs.Wait(t, "storage failed", servertest.Fields{
		"level": "ERROR", "action": "put version", "error": "secret database detail",
	})
}

func TestACallerWhoGaveUpIsNotAStorageFailure(t *testing.T) {
	t.Parallel()
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	late, cancel := context.WithDeadline(t.Context(), time.Now())
	defer cancel()
	for want, ctx := range map[connect.Code]context.Context{
		connect.CodeCanceled: cancelled, connect.CodeDeadlineExceeded: late,
	} {
		logs := &servertest.Logs{}
		err := rpcerr.Storage(ctx, logs.Logger(), "find view", errors.New("query was cancelled"))
		if connect.CodeOf(err) != want || len(logs.Find("storage failed", nil)) != 0 {
			t.Errorf("error = %v, want %v and no logged failure; logs:\n%s", err, want, logs)
		}
	}
}

func TestInvalidExplainsTheMistake(t *testing.T) {
	t.Parallel()
	cause := errors.New("too long")

	err := rpcerr.Invalid("item %q: %w", "a", cause)

	if got, want := err.Error(), `invalid_argument: item "a": too long`; got != want {
		t.Errorf("error = %q, want %q", got, want)
	}
	if connect.CodeOf(err) != connect.CodeInvalidArgument || !errors.Is(err, cause) {
		t.Errorf("error = %v, want an invalid argument that wraps its cause", err)
	}
}
