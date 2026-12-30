// Package authority says who may do what. Whoever reaches the server may read. A worker's
// job is for those who know the workers' secret, and what a person decides is for those who
// come in by the entrance for people, which records them.
package authority

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"path"
	"strconv"

	"connectrpc.com/connect"

	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	"github.com/davecarr1024/denden/gen/denden/plan/v1/planv1connect"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/gen/denden/view/v1/viewv1connect"
)

// header carries the secret.
const header = "Authorization"

// reads are the calls that change nothing, which anyone may make. One that is missing here
// and in ofPeople needs the secret, so that a new call is guarded until somebody decides
// otherwise.
var reads = map[string]bool{
	taskv1connect.TaskServiceGetProcedure:                    true,
	taskv1connect.TaskServiceListProcedure:                   true,
	taskv1connect.TaskServiceHistoryProcedure:                true,
	knowledgev1connect.KnowledgeServiceGetVersionProcedure:   true,
	knowledgev1connect.KnowledgeServiceListVersionsProcedure: true,
	knowledgev1connect.KnowledgeServiceListItemsProcedure:    true,
	viewv1connect.ViewServiceFindViewProcedure:               true,
	viewv1connect.ViewServiceGetViewProcedure:                true,
	viewv1connect.ViewServiceListViewsProcedure:              true,
	planv1connect.PlanServiceListReadingsProcedure:           true,
}

// ofPeople are the calls that people make, and whether a worker may make them too. The
// worker that takes requests from GitHub submits and cancels. None answers for a person.
var ofPeople = map[string]bool{
	taskv1connect.TaskServiceSubmitProcedure:     true,
	taskv1connect.TaskServiceCancelProcedure:     true,
	taskv1connect.TaskServiceAnswerProcedure:     false,
	viewv1connect.ViewServiceRetireViewProcedure: false,
}

// Require has a server refuse the calls that are not the caller's to make, and record what
// people did. It covers calls with one request and one answer, which all of Denden's are.
func Require(secret string, record Recorder) connect.HandlerOption {
	want := sha256.Sum256([]byte(value(secret)))
	return connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, request connect.AnyRequest) (connect.AnyResponse, error) {
			call := request.Spec().Procedure
			if reads[call] {
				return next(ctx, request)
			}
			// Of equal length, so that the time it takes tells nothing.
			got := sha256.Sum256([]byte(request.Header().Get(header)))
			worker := subtle.ConstantTimeCompare(got[:], want[:]) == 1
			forWorkers, forPeople := ofPeople[call]
			if submit, ok := request.Any().(*taskv1.SubmitRequest); ok && submit.Owner != nil {
				forPeople = false // A child is for the worker of its parent to submit.
			}
			who, acts := Person(ctx)
			switch {
			case forPeople && acts:
				response, err := next(ctx, request)
				if err == nil {
					record(ctx, Act{Who: who, What: path.Base(call), Subject: subject(request.Any())})
				}
				return response, err
			case forPeople && !forWorkers:
				return nil, connect.NewError(connect.CodePermissionDenied, errors.New("only a person whom Den knows may do this, by the entrance for people"))
			case !worker:
				return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("only a worker that knows the server's secret may do this"))
			}
			return next(ctx, request)
		}
	}))
}

// subject names what a call is about: a task, or a view.
func subject(request any) (about string) {
	switch r := request.(type) {
	case *taskv1.SubmitRequest:
		about = r.Key
	case interface{ GetId() string }:
		about = r.GetId()
	case interface{ GetId() int64 }:
		about = strconv.FormatInt(r.GetId(), 10)
	}
	return about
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
