package view_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/anypb"

	knowledgev1 "github.com/davecarr1024/denden/gen/denden/knowledge/v1"
	testingv1 "github.com/davecarr1024/denden/gen/denden/testing/v1"
	viewv1 "github.com/davecarr1024/denden/gen/denden/view/v1"
	"github.com/davecarr1024/denden/gen/denden/view/v1/viewv1connect"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	"github.com/davecarr1024/denden/internal/view"
)

// fakeViews gives the same answers to every request, including answers that a
// real server would never give. A nil found means that nothing was stored.
type fakeViews struct {
	viewv1connect.ViewServiceClient
	found    *viewv1.View
	stored   *viewv1.View
	storeErr error
}

func (f fakeViews) FindView(context.Context, *connect.Request[viewv1.FindViewRequest]) (*connect.Response[viewv1.FindViewResponse], error) {
	if f.found != nil {
		return connect.NewResponse(&viewv1.FindViewResponse{Finding: viewv1.Finding_FINDING_REUSABLE, View: f.found}), nil
	}
	return connect.NewResponse(&viewv1.FindViewResponse{Finding: viewv1.Finding_FINDING_NEVER_STORED}), nil
}

func (f fakeViews) PutView(context.Context, *connect.Request[viewv1.PutViewRequest]) (*connect.Response[viewv1.PutViewResponse], error) {
	return connect.NewResponse(&viewv1.PutViewResponse{View: f.stored}), f.storeErr
}

// add fulfils sum.
var add = view.Implementation[*testingv1.SumRequest, *testingv1.SumResponse]{
	Name: "add", Version: "v1",
	Run: func(_ context.Context, request *testingv1.SumRequest) (*testingv1.SumResponse, error) {
		response := &testingv1.SumResponse{}
		for _, term := range request.Terms {
			response.Total += term
		}
		return response, nil
	},
}

func TestGetReportsWhatWentWrong(t *testing.T) {
	t.Parallel()
	wrongType := &viewv1.View{Id: 7, Value: pack(t, terms(1))}
	unknownType := &viewv1.View{Id: 7, Value: &anypb.Any{TypeUrl: "type.googleapis.com/no.such.Type"}}
	broken := errors.New("broken service")

	for _, test := range []struct {
		name  string
		views fakeViews
		cause error
		want  string
	}{
		{"found view has the wrong type", fakeViews{found: wrongType}, nil, "decode view: view 7 holds denden.testing.v1.SumRequest, not *testingv1.SumResponse"},
		{"found view has an unknown type", fakeViews{found: unknownType}, nil, "decode view: "},
		{"storing fails", fakeViews{storeErr: broken}, broken, "store view: broken service"},
		{"stored view has the wrong type", fakeViews{stored: wrongType}, nil, "decode view: view 7 holds denden.testing.v1.SumRequest"},
		{"stored view has an unknown type", fakeViews{stored: unknownType}, nil, "decode view: "},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			answer, err := view.Get(t.Context(), test.views, sum, add, terms(1, 2))
			expectFailure(t, answer, err, sum.Name+": "+test.want)
			if test.cause != nil && !errors.Is(err, test.cause) {
				t.Errorf("error = %v, want it to wrap %v", err, test.cause)
			}
		})
	}
}

func TestGetDoesNotComputeWhenItCannotLook(t *testing.T) {
	t.Parallel()
	views := servertest.Start(t, unreachable).Views
	unwanted := add
	unwanted.Run = func(context.Context, *testingv1.SumRequest) (*testingv1.SumResponse, error) {
		t.Error("computed a value without knowing whether one was stored")
		return nil, errors.New("unwanted")
	}

	answer, err := view.Get(t.Context(), views, sum, unwanted, terms(1, 2))

	expectFailure(t, answer, err, sum.Name+": find view: ")
	if connect.CodeOf(err) != connect.CodeUnavailable {
		t.Errorf("error = %v, want the caller to see that it may retry", err)
	}
}

func TestGetReportsWhatCannotBeEncoded(t *testing.T) {
	t.Parallel()
	// The contracts for tests hold only numbers, which can always be encoded.
	// Text cannot if it is not valid UTF-8.
	copies := contract.Contract[*knowledgev1.Source, *knowledgev1.Source]{Definition: contract.Definition{Name: "Copy"}}
	spoil := view.Implementation[*knowledgev1.Source, *knowledgev1.Source]{
		Name: "spoil", Version: "v1",
		Run: func(context.Context, *knowledgev1.Source) (*knowledgev1.Source, error) {
			return &knowledgev1.Source{Uri: "\xff"}, nil
		},
	}

	answer, err := view.Get(t.Context(), fakeViews{}, copies, spoil, &knowledgev1.Source{Uri: "\xff"})
	expectFailure(t, answer, err, "Copy: encode input: ")
	answer, err = view.Get(t.Context(), fakeViews{}, copies, spoil, &knowledgev1.Source{Uri: "valid"})
	expectFailure(t, answer, err, "Copy: encode value: ")
}

func expectFailure[Out comparable](t *testing.T, answer Out, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("error = %v, want %q", err, want)
	}
	var none Out
	if answer != none {
		t.Errorf("answered %+v along with an error", answer)
	}
}

func TestGetRejectsAnImplementationThatReturnsNothing(t *testing.T) {
	t.Parallel()
	nothing := add
	nothing.Run = func(context.Context, *testingv1.SumRequest) (*testingv1.SumResponse, error) { return nil, nil }

	_, err := view.Get(t.Context(), fakeViews{stored: &viewv1.View{Id: 1, Value: pack(t, total(0))}}, sum, nothing, terms(1))

	if err == nil || !strings.Contains(err.Error(), "implementation add returned neither a value nor an error") {
		t.Errorf("error = %v, want one that names the implementation", err)
	}
}

func TestGetRejectsAMissingInput(t *testing.T) {
	t.Parallel()
	_, err := view.Get(t.Context(), fakeViews{}, sum, add, nil)
	if err == nil || !strings.Contains(err.Error(), "there is no input") {
		t.Errorf("error = %v, want a complaint about the input", err)
	}
}

func TestGetChecksValuesThatAreNeverStored(t *testing.T) {
	t.Parallel()
	odd := view.Implementation[*testingv1.RollRequest, *testingv1.RollResponse]{
		Name: "odd", Version: "v1",
		Run: func(context.Context, *testingv1.RollRequest) (*testingv1.RollResponse, error) {
			response := &testingv1.RollResponse{}
			response.ProtoReflect().SetUnknown([]byte{0x78, 1}) // Field 15, which does not exist.
			return response, nil
		},
	}
	_, err := view.Get(t.Context(), fakeViews{}, roll, odd, &testingv1.RollRequest{Sides: 6})
	if err == nil || !strings.Contains(err.Error(), "check value") {
		t.Errorf("error = %v, want the value to be refused", err)
	}
}

func TestGetNeedsToKnowWhoComputes(t *testing.T) {
	t.Parallel()
	for _, by := range []view.Implementation[*testingv1.SumRequest, *testingv1.SumResponse]{
		{Name: "add", Run: add.Run}, {Version: "v1", Run: add.Run},
	} {
		_, err := view.Get(t.Context(), fakeViews{}, sum, by, terms(1))
		if err == nil || !strings.Contains(err.Error(), "needs a name and a version") {
			t.Errorf("error = %v, want a complaint about the implementation", err)
		}
	}
}
