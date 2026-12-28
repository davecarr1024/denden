package view_test

import (
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/anypb"

	viewv1 "github.com/davecarr1024/denden/gen/denden/view/v1"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

// Requests are checked before the database is needed, so the tests in this
// file run without one.

func TestPutViewRejects(t *testing.T) {
	t.Parallel()
	views := servertest.Start(t, unreachable).Views

	for _, test := range []struct {
		name   string
		change func(*viewv1.PutViewRequest)
		code   connect.Code
		want   string
	}{
		{
			"unknown contract", func(r *viewv1.PutViewRequest) { r.Contract = "no.such.Contract" },
			connect.CodeInvalidArgument, `no contract named "no.such.Contract"`,
		},
		{
			"another version of the contract", func(r *viewv1.PutViewRequest) { r.ContractVersion++ },
			connect.CodeFailedPrecondition, "this server has version 1 of denden.testing.v1.ArithmeticService.Sum, not 2",
		},
		{
			"an older version of the contract", func(r *viewv1.PutViewRequest) { r.ContractVersion-- },
			connect.CodeFailedPrecondition, "not 0",
		},
		{
			"no input", func(r *viewv1.PutViewRequest) { r.Input = nil },
			connect.CodeInvalidArgument, `the input is ""`,
		},
		{
			"input of another type", func(r *viewv1.PutViewRequest) { r.Input = r.Value },
			connect.CodeInvalidArgument, `the input is "denden.testing.v1.SumResponse"`,
		},
		{
			"value of another type", func(r *viewv1.PutViewRequest) { r.Value = r.Input },
			connect.CodeInvalidArgument, `the output is "denden.testing.v1.SumRequest"`,
		},
		{
			"malformed value", func(r *viewv1.PutViewRequest) { r.Value = &anypb.Any{TypeUrl: r.Value.TypeUrl, Value: []byte{0xff}} },
			connect.CodeInvalidArgument, "the value cannot be read",
		},
		{
			"no producer", func(r *viewv1.PutViewRequest) { r.Producer = nil },
			connect.CodeInvalidArgument, "needs the implementation that produced it",
		},
		{
			"producer without a version", func(r *viewv1.PutViewRequest) { r.Producer.Version = "" },
			connect.CodeInvalidArgument, "and its version",
		},
		{
			"producer without a name", func(r *viewv1.PutViewRequest) { r.Producer.Implementation = "" },
			connect.CodeInvalidArgument, "needs the implementation that produced it",
		},
		{
			"zero byte in the producer", func(r *viewv1.PutViewRequest) { r.Producer.Implementation = "a\x00" },
			connect.CodeInvalidArgument, "the producer contains a zero byte",
		},
		{
			"zero byte in the producer's version", func(r *viewv1.PutViewRequest) { r.Producer.Version = "a\x00" },
			connect.CodeInvalidArgument, "the producer contains a zero byte",
		},
		{
			"contract that forbids reuse",
			func(r *viewv1.PutViewRequest) {
				r.Contract, r.Input = roll.Name, &anypb.Any{TypeUrl: "/" + string(roll.Input)}
			},
			connect.CodeFailedPrecondition, "does not allow reuse",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			request := putSum(t, terms(1, 2), 3)
			test.change(request)
			_, err := views.PutView(t.Context(), connect.NewRequest(request))
			expectError(t, err, test.code, test.want)
		})
	}
}

func TestOtherRequestsAreChecked(t *testing.T) {
	t.Parallel()
	views := servertest.Start(t, unreachable).Views

	_, err := views.FindView(t.Context(), connect.NewRequest(&viewv1.FindViewRequest{Contract: "no.such.Contract"}))
	expectError(t, err, connect.CodeInvalidArgument, `no contract named "no.such.Contract"`)
	_, err = views.FindView(t.Context(), connect.NewRequest(&viewv1.FindViewRequest{Contract: sum.Name, ContractVersion: sum.Version, Input: pack(t, total(3))}))
	expectError(t, err, connect.CodeInvalidArgument, `the input is "denden.testing.v1.SumResponse"`)
	_, err = views.RetireView(t.Context(), connect.NewRequest(&viewv1.RetireViewRequest{Id: 1}))
	expectError(t, err, connect.CodeInvalidArgument, "retiring a view needs a reason")
	_, err = views.RetireView(t.Context(), connect.NewRequest(&viewv1.RetireViewRequest{Id: 1, Reason: "a\x00"}))
	expectError(t, err, connect.CodeInvalidArgument, "the reason contains a zero byte")
	_, err = views.ListViews(t.Context(), connect.NewRequest(&viewv1.ListViewsRequest{Contract: "a\x00"}))
	expectError(t, err, connect.CodeInvalidArgument, "the contract contains a zero byte")
	_, err = views.ListViews(t.Context(), connect.NewRequest(&viewv1.ListViewsRequest{Limit: -1}))
	expectError(t, err, connect.CodeInvalidArgument, "the limit must not be negative")
}

func TestAnotherContractVersionIsNeverReused(t *testing.T) {
	t.Parallel()
	views := servertest.Start(t, unreachable).Views
	for _, version := range []int32{sum.Version - 1, sum.Version + 1} {
		_, err := views.FindView(t.Context(), connect.NewRequest(&viewv1.FindViewRequest{
			Contract: sum.Name, ContractVersion: version, Input: pack(t, terms(1)),
		}))
		expectError(t, err, connect.CodeFailedPrecondition, "this server has version 1")
	}
}

func TestStorageFailuresHideTheirCause(t *testing.T) {
	t.Parallel()
	server := servertest.Start(t, unreachable)
	for action, call := range map[string]func() error{
		"find view": func() error {
			_, err := server.Views.FindView(t.Context(), connect.NewRequest(&viewv1.FindViewRequest{Contract: sum.Name, ContractVersion: sum.Version, Input: pack(t, terms(1))}))
			return err
		},
		"put view": func() error {
			_, err := server.Views.PutView(t.Context(), connect.NewRequest(putSum(t, terms(1), 1)))
			return err
		},
		"retire view": func() error {
			_, err := server.Views.RetireView(t.Context(), connect.NewRequest(&viewv1.RetireViewRequest{Id: 1, Reason: "wrong"}))
			return err
		},
		"get view": func() error {
			_, err := server.Views.GetView(t.Context(), connect.NewRequest(&viewv1.GetViewRequest{Id: 1}))
			return err
		},
		"list views": func() error {
			_, err := server.Views.ListViews(t.Context(), connect.NewRequest(&viewv1.ListViewsRequest{Contract: sum.Name}))
			return err
		},
	} {
		t.Run(action, func(t *testing.T) { expectHiddenFailure(t, server, action, call()) })
	}
}
