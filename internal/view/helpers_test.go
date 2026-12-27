package view_test

import (
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	// Importing the package also registers its contracts, for these tests and
	// for the servers they start.
	testingv1 "github.com/davecarr1024/denden/gen/denden/testing/v1"
	viewv1 "github.com/davecarr1024/denden/gen/denden/view/v1"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

const unreachable = "postgres://127.0.0.1:1/denden"

var (
	sum  = contract.Must[*testingv1.SumRequest, *testingv1.SumResponse]("denden.testing.v1.ArithmeticService.Sum")
	roll = contract.Must[*testingv1.RollRequest, *testingv1.RollResponse]("denden.testing.v1.ArithmeticService.Roll")
)

func terms(terms ...int64) *testingv1.SumRequest { return &testingv1.SumRequest{Terms: terms} }

func total(total int64) *testingv1.SumResponse { return &testingv1.SumResponse{Total: total} }

func pack(t *testing.T, message proto.Message) *anypb.Any {
	t.Helper()
	packed, err := anypb.New(message)
	if err != nil {
		t.Fatal(err)
	}
	return packed
}

// putSum is a valid request to store a total, made by the implementation "add".
func putSum(t *testing.T, input *testingv1.SumRequest, value int64) *viewv1.PutViewRequest {
	t.Helper()
	return &viewv1.PutViewRequest{
		Contract: sum.Name, ContractVersion: sum.Version, Input: pack(t, input), Value: pack(t, total(value)),
		Producer: &viewv1.Producer{Implementation: "add", Version: "v1"},
	}
}

func expectError(t *testing.T, err error, code connect.Code, want string) {
	t.Helper()
	if connect.CodeOf(err) != code || !strings.Contains(err.Error(), want) {
		t.Errorf("error = %v, want %v with %q", err, code, want)
	}
}

// expectHiddenFailure checks that the caller learns only that storage failed,
// while the log says why.
func expectHiddenFailure(t *testing.T, server *servertest.Server, action string, err error) {
	t.Helper()
	expectError(t, err, connect.CodeUnavailable, "unavailable: storage is unavailable")
	if err != nil && strings.Contains(err.Error(), "connect") {
		t.Errorf("error = %v, which reveals the cause", err)
	}
	record := server.Logs.Wait(t, "storage failed", servertest.Fields{"level": "ERROR", "action": action})
	if logged, _ := record["error"].(string); !strings.Contains(logged, "connect") {
		t.Errorf("logged %q, want the cause", logged)
	}
}
