package contract_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	// Importing the package also registers its contracts.
	contractv1 "github.com/davecarr1024/denden/gen/denden/contract/v1"
	_ "github.com/davecarr1024/denden/gen/denden/drift/v1" // Contracts with effects.
	testingv1 "github.com/davecarr1024/denden/gen/denden/testing/v1"
	"github.com/davecarr1024/denden/internal/contract"
)

const (
	service = "denden.testing.v1.ArithmeticService"
	sum     = service + ".Sum"
	roll    = service + ".Roll"
)

func pack(t *testing.T, message proto.Message) *anypb.Any {
	t.Helper()
	packed, err := anypb.New(message)
	if err != nil {
		t.Fatal(err)
	}
	return packed
}

func expectError(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("error = %v, want %q", err, want)
	}
}

func TestFindReadsTheDeclaration(t *testing.T) {
	t.Parallel()
	for _, want := range []contract.Definition{
		{Name: sum, Version: 1, Input: "denden.testing.v1.SumRequest", Output: "denden.testing.v1.SumResponse", Reusable: true},
		{Name: roll, Version: 1, Input: "denden.testing.v1.RollRequest", Output: "denden.testing.v1.RollResponse"},
	} {
		t.Run(want.Name, func(t *testing.T) {
			t.Parallel()
			if got, err := contract.Find(want.Name); err != nil || !reflect.DeepEqual(got, want) {
				t.Errorf("got %+v, %v; want %+v", got, err, want)
			}
		})
	}
}

func TestFindRejects(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ name, contract, want string }{
		{"an empty name", "", "no contract named"},
		{"an unknown name", service + ".Divide", "no contract named"},
		{"a message", "denden.testing.v1.SumRequest", "is not a contract"},
		{"a service", service, "is not a contract"},
		{"a method that is not declared as one", service + ".Undeclared", "is not a contract"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := contract.Find(test.contract)
			expectError(t, err, test.want)
		})
	}
}

func TestOnlyWhatAKnownVersionDeclaresIsPermitted(t *testing.T) {
	t.Parallel()
	const name = "denden.drift.v1.DriftService.ExtractFacts"
	reads, spends := contractv1.Effect_EFFECT_READ_NETWORK, contractv1.Effect_EFFECT_SPEND_MONEY
	for _, test := range []struct {
		contract string
		version  int32
		effect   contractv1.Effect
		want     bool
	}{{name, 1, reads, true}, {name, 1, spends, false}, {name, 2, reads, false}, {"unknown", 1, reads, false}} {
		if got := contract.Permits(test.contract, test.version, test.effect); got != test.want {
			t.Errorf("%s version %d permits %s = %t, want %t", test.contract, test.version, test.effect, got, test.want)
		}
	}
}

func TestADefinitionBelongsToItsCaller(t *testing.T) {
	t.Parallel()
	const name = "denden.drift.v1.DriftService.ExtractFacts"
	first, err := contract.Find(name)
	if err != nil {
		t.Fatal(err)
	}
	want := first.Effects[0]
	first.Effects[0]++

	if second, err := contract.Find(name); err != nil || second.Effects[0] != want {
		t.Errorf("effects are %v, %v after another caller changed its copy, want %v", second.Effects, err, want)
	}
}

func TestInputAndOutputMustHaveTheDeclaredTypes(t *testing.T) {
	t.Parallel()
	definition, err := contract.Find(sum)
	if err != nil {
		t.Fatal(err)
	}
	input, output := pack(t, &testingv1.SumRequest{Terms: []int64{1, 2}}), pack(t, &testingv1.SumResponse{Total: 3})

	if got, err := definition.CheckInput(input); err != nil || !proto.Equal(got, input) {
		t.Errorf("input = {%v}, %v; want {%v}", got, err, input)
	}
	if got, err := definition.CheckOutput(input, output); err != nil || !proto.Equal(got, output) {
		t.Errorf("output = {%v}, %v; want {%v}", got, err, output)
	}

	_, err = definition.CheckInput(output)
	expectError(t, err, `the input is "denden.testing.v1.SumResponse", but the contract needs "denden.testing.v1.SumRequest"`)
	_, err = definition.CheckOutput(input, input)
	expectError(t, err, `the output is "denden.testing.v1.SumRequest", but the contract needs "denden.testing.v1.SumResponse"`)
	_, err = definition.CheckInput(nil)
	expectError(t, err, `the input is ""`)
	_, err = definition.CheckInput(&anypb.Any{TypeUrl: input.TypeUrl, Value: []byte{0xff}})
	expectError(t, err, "cannot be read")
}

func TestMustReturnsTheNamedContract(t *testing.T) {
	t.Parallel()
	c := contract.Must[*testingv1.SumRequest, *testingv1.SumResponse](sum)
	if c.Name != sum || c.Version != 1 || !c.Reusable {
		t.Errorf("got %+v, want the declaration of %s", c, sum)
	}
}

func TestMustPanicsOnAMistake(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		declare func()
		want    string
	}{
		{
			"unknown contract",
			func() { contract.Must[*testingv1.SumRequest, *testingv1.SumResponse](service + ".Divide") },
			"no contract named",
		},
		{
			"wrong input",
			func() { contract.Must[*testingv1.RollRequest, *testingv1.SumResponse](sum) },
			"takes denden.testing.v1.SumRequest, not denden.testing.v1.RollRequest",
		},
		{
			"wrong output",
			func() { contract.Must[*testingv1.SumRequest, *testingv1.RollResponse](sum) },
			"returns denden.testing.v1.SumResponse, not denden.testing.v1.RollResponse",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			defer func() {
				if got := fmt.Sprint(recover()); !strings.Contains(got, test.want) {
					t.Errorf("panicked with %q, want %q", got, test.want)
				}
			}()
			test.declare()
		})
	}
}

// A roll here is never more than the die has sides. Contracts are declared before
// any test runs.
var fairRoll = contract.Must[*testingv1.RollRequest, *testingv1.RollResponse](roll).
	Promising(func(in *testingv1.RollRequest, out *testingv1.RollResponse) error {
		if out.Result > in.Sides {
			return fmt.Errorf("%d is more than %d", out.Result, in.Sides)
		}
		return nil
	})

func TestAContractCanPromiseMoreThanItsType(t *testing.T) {
	t.Parallel()
	in := pack(t, &testingv1.RollRequest{Sides: 6})
	found, err := contract.Find(roll) // Whoever looks it up is held to the promise.
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []contract.Definition{found, fairRoll.Definition} {
		if _, err := d.CheckOutput(in, pack(t, &testingv1.RollResponse{Result: 6})); err != nil {
			t.Error(err)
		}
		_, err := d.CheckOutput(in, pack(t, &testingv1.RollResponse{Result: 7}))
		expectError(t, err, roll+" promises more: 7 is more than 6")
		_, err = d.CheckOutput(&anypb.Any{TypeUrl: "x/unknown.Type"}, pack(t, &testingv1.RollResponse{Result: 6}))
		expectError(t, err, "not found")
	}
}

func TestExclusiveQuestionKeys(t *testing.T) {
	c := contract.Must[*testingv1.RollRequest, *testingv1.RollResponse](roll).Exclusive(func(*testingv1.RollRequest) (string, error) {
		return "", nil
	})
	_, err := c.OpenKey(pack(t, &testingv1.RollRequest{}))
	expectError(t, err, "needs a key")
	_, err = c.OpenKey(&anypb.Any{TypeUrl: "type.googleapis.com/denden.testing.v1.RollRequest", Value: []byte{0xff}})
	if err == nil {
		t.Fatal("malformed input was accepted")
	}
	other, err := contract.Find(sum)
	if err != nil {
		t.Fatal(err)
	}
	if k, err := other.OpenKey(pack(t, &testingv1.SumRequest{})); k != "" || err != nil {
		t.Errorf("unrestricted key %q, %v", k, err)
	}
}
