// Package contract reads the contracts declared in Protocol Buffers. A
// contract is a method with the denden.contract.v1.contract option.
package contract

import (
	"fmt"
	"slices"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/known/anypb"

	contractv1 "github.com/davecarr1024/denden/gen/denden/contract/v1"
	"github.com/davecarr1024/denden/internal/value"
)

// Definition is a contract whose types are known only at run time.
type Definition struct {
	Name     string
	Version  int32
	Input    protoreflect.FullName
	Output   protoreflect.FullName
	Reusable bool
	Effects  []contractv1.Effect
}

// Find returns the contract with the given full method name.
func Find(name string) (Definition, error) {
	descriptor, err := protoregistry.GlobalFiles.FindDescriptorByName(protoreflect.FullName(name))
	if err != nil {
		return Definition{}, fmt.Errorf("no contract named %q", name)
	}
	method, ok := descriptor.(protoreflect.MethodDescriptor)
	if !ok || !proto.HasExtension(method.Options(), contractv1.E_Contract) {
		return Definition{}, fmt.Errorf("%q is not a contract", name)
	}
	declared := proto.GetExtension(method.Options(), contractv1.E_Contract).(*contractv1.Contract)
	return Definition{
		Name:     name,
		Version:  declared.Version,
		Input:    method.Input().FullName(),
		Output:   method.Output().FullName(),
		Reusable: declared.Reusable,
		Effects:  slices.Clone(declared.Effects),
	}, nil
}

// CheckInput returns the canonical form of an input to this contract.
func (d Definition) CheckInput(input *anypb.Any) (*anypb.Any, error) {
	return check("input", d.Input, input)
}

// CheckOutput returns the canonical form of a value this contract promises.
func (d Definition) CheckOutput(output *anypb.Any) (*anypb.Any, error) {
	return check("output", d.Output, output)
}

func check(role string, want protoreflect.FullName, v *anypb.Any) (*anypb.Any, error) {
	if got := v.MessageName(); got != want {
		return nil, fmt.Errorf("the %s is %q, but the contract needs %q", role, got, want)
	}
	return value.Canonical(v)
}

// Contract is a contract whose types the compiler knows.
type Contract[In, Out proto.Message] struct{ Definition }

// Must returns the named contract with Go types. It panics if they are not the
// contract's types, so contracts are declared as package variables, where a
// mistake stops the program at once.
func Must[In, Out proto.Message](name string) Contract[In, Out] {
	d, err := Find(name)
	if err != nil {
		panic(err)
	}
	var in In
	var out Out
	if got := in.ProtoReflect().Descriptor().FullName(); got != d.Input {
		panic(fmt.Sprintf("contract %s takes %s, not %s", name, d.Input, got))
	}
	if got := out.ProtoReflect().Descriptor().FullName(); got != d.Output {
		panic(fmt.Sprintf("contract %s returns %s, not %s", name, d.Output, got))
	}
	return Contract[In, Out]{d}
}
