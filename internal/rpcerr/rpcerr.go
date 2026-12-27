// Package rpcerr turns internal failures into errors that are safe to return
// to a caller.
package rpcerr

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"connectrpc.com/connect"
)

// Storage logs the real cause and tells the caller only that storage failed,
// because database errors can reveal internal details. If the caller has given
// up, that is why the action failed, and nothing is wrong with storage.
func Storage(ctx context.Context, log *slog.Logger, action string, cause error) error {
	if err := ctx.Err(); err != nil {
		code := connect.CodeCanceled
		if errors.Is(err, context.DeadlineExceeded) {
			code = connect.CodeDeadlineExceeded
		}
		log.InfoContext(ctx, "caller gave up", "action", action, "error", cause)
		return connect.NewError(code, err)
	}
	log.ErrorContext(ctx, "storage failed", "action", action, "error", cause)
	return connect.NewError(connect.CodeUnavailable, errors.New("storage is unavailable"))
}

// Invalid explains what is wrong with a request.
func Invalid(format string, args ...any) error {
	return connect.NewError(connect.CodeInvalidArgument, fmt.Errorf(format, args...))
}
