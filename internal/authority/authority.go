// Package authority says who may do what. Whoever reaches the server may read. A worker's
// job is for those who know the secret of its kind, and what a person decides is for those who
// come in by the entrance for people, which records them.
package authority

import (
	"context"
	"errors"
	"path"
	"strconv"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	"github.com/davecarr1024/denden/gen/denden/knowledge/v1/knowledgev1connect"
	"github.com/davecarr1024/denden/gen/denden/plan/v1/planv1connect"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/gen/denden/view/v1/viewv1connect"
	"github.com/davecarr1024/denden/internal/work"
)

// header carries the secret, and attemptHeader the attempt that a call is made in.
const (
	header        = "Authorization"
	attemptHeader = "Denden-Attempt-Bin"
)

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
func Require(workers Workers, record Recorder) connect.HandlerOption {
	guard := workers.guard()
	return connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, request connect.AnyRequest) (connect.AnyResponse, error) {
			call := request.Spec().Procedure
			if reads[call] {
				return next(ctx, request)
			}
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
			}
			if err := guard.refuse(ctx, request.Header(), call, request.Any()); err != nil {
				return nil, err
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

// Show has a client show the secret with every call, and say in which attempt it makes it.
func Show(secret string) connect.ClientOption {
	return connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, request connect.AnyRequest) (connect.AnyResponse, error) {
			request.Header().Set(header, value(secret))
			if attempt := work.Attempt(ctx); attempt != nil {
				// It fails only for a name that is not text, which no task has.
				lease, _ := proto.Marshal(attempt)
				request.Header().Set(attemptHeader, connect.EncodeBinaryHeader(lease))
			}
			return next(ctx, request)
		}
	}))
}

func value(secret string) string { return "Bearer " + secret }
