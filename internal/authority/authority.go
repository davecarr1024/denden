// Package authority keeps the calls that do a worker's job for those who know the
// workers' secret. Everyone who reaches the server may make the others.
package authority

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"

	"connectrpc.com/connect"

	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	"github.com/davecarr1024/denden/gen/denden/plan/v1/planv1connect"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/gen/denden/view/v1/viewv1connect"
)

// header carries the secret.
const header = "Authorization"

// open are the calls that need no secret. One that is missing here needs it, so
// that a new call is guarded until somebody decides otherwise. Submit is open for
// root tasks only.
var open = map[string]bool{
	taskv1connect.TaskServiceSubmitProcedure:                 true,
	taskv1connect.TaskServiceGetProcedure:                    true,
	taskv1connect.TaskServiceListProcedure:                   true,
	taskv1connect.TaskServiceHistoryProcedure:                true,
	taskv1connect.TaskServiceCancelProcedure:                 true,
	taskv1connect.TaskServiceAnswerProcedure:                 true,
	knowledgev1connect.KnowledgeServiceGetVersionProcedure:   true,
	knowledgev1connect.KnowledgeServiceListVersionsProcedure: true,
	knowledgev1connect.KnowledgeServiceListItemsProcedure:    true,
	viewv1connect.ViewServiceFindViewProcedure:               true,
	viewv1connect.ViewServiceGetViewProcedure:                true,
	viewv1connect.ViewServiceListViewsProcedure:              true,
	viewv1connect.ViewServiceRetireViewProcedure:             true,
	planv1connect.PlanServiceListReadingsProcedure:           true,
}

// Require has a server refuse the calls of a worker's job without the secret. It
// covers calls with one request and one answer, which all of Denden's are.
func Require(secret string) connect.HandlerOption {
	want := sha256.Sum256([]byte(value(secret)))
	return connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, request connect.AnyRequest) (connect.AnyResponse, error) {
			if !needsSecret(request) {
				return next(ctx, request)
			}
			// Of equal length, so that the time it takes tells nothing.
			got := sha256.Sum256([]byte(request.Header().Get(header)))
			if subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
				return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("only a worker that knows the server's secret may do this"))
			}
			return next(ctx, request)
		}
	}))
}

func needsSecret(request connect.AnyRequest) bool {
	submit, ok := request.Any().(*taskv1.SubmitRequest)
	return !open[request.Spec().Procedure] || ok && submit.Owner != nil
}

// Show has a client show the secret with every call.
func Show(secret string) connect.ClientOption {
	return connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, request connect.AnyRequest) (connect.AnyResponse, error) {
			request.Header().Set(header, value(secret))
			return next(ctx, request)
		}
	}))
}

func value(secret string) string { return "Bearer " + secret }
