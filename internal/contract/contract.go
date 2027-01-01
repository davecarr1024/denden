// Package contract reads the contracts declared in Protocol Buffers. A
// contract is a method with the denden.contract.v1.contract option.
package contract

import (
	"errors"
	"fmt"
	"slices"
	"time"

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

// Permits reports whether a version of a contract permits an effect. The effects can differ
// between versions, so it is false for one that this program does not know, whatever that
// version permits.
func Permits(name string, version int32, effect contractv1.Effect) bool {
	d, err := Find(name)
	return err == nil && d.Takes(version) && slices.Contains(d.Effects, effect)
}

// CheckInput returns the canonical form of an input to this contract.
func (d Definition) CheckInput(input *anypb.Any) (*anypb.Any, error) {
	return check("input", d.Input, input)
}

// CheckOutput returns the canonical form of a value that this contract promises
// for an input, which CheckInput has accepted.
func (d Definition) CheckOutput(input, output *anypb.Any) (*anypb.Any, error) {
	return d.CheckTaskOutput("", input, output)
}

// CheckTaskOutput also supplies the scheduler's task ID for promises that
// depend on it. A caller outside execution has no task ID.
func (d Definition) CheckTaskOutput(id string, input, output *anypb.Any) (*anypb.Any, error) {
	canonical, err := check("output", d.Output, output)
	if rule := rules[d.Name]; err == nil && rule != nil {
		err = rule(id, input, canonical)
	}
	return canonical, err
}

// rules are what contracts promise beyond their types. They are only added
// while a program starts, so reading them needs no lock.
var rules = map[string]func(string, *anypb.Any, *anypb.Any) error{}

// Promising adds a rule that ties every value of the contract to its input,
// whoever or whatever made the value. Use it where the contract is declared.
func (c Contract[In, Out]) Promising(rule func(In, Out) error) Contract[In, Out] {
	return c.PromisingForTask(func(_ string, in In, out Out) error { return rule(in, out) })
}

// PromisingForTask ties an answer to the exact task that asked for it.
// This is for non-reusable work such as a signed decision.
func (c Contract[In, Out]) PromisingForTask(rule func(string, In, Out) error) Contract[In, Out] {
	rules[c.Name] = func(id string, input, output *anypb.Any) error {
		in, inErr := input.UnmarshalNew()
		out, outErr := output.UnmarshalNew()
		if err := errors.Join(inErr, outErr); err != nil {
			return err
		}
		if err := rule(id, in.(In), out.(Out)); err != nil {
			return fmt.Errorf("%s promises more: %w", c.Name, err)
		}
		return nil
	}
	return c
}

// Like rules, these are registered during initialization.
var waits = map[string]func(*anypb.Any) time.Duration{}

// Lapsing limits how long a task of the contract waits for a person, from its
// complete input. Zero is no limit.
func (c Contract[In, Out]) Lapsing(wait func(In) time.Duration) Contract[In, Out] {
	waits[c.Name] = func(input *anypb.Any) time.Duration {
		// The input was checked, so it unpacks.
		message, _ := input.UnmarshalNew()
		in, _ := message.(In)
		return wait(in)
	}
	return c
}

// Wait takes a checked input, and returns how long a person's task with it waits
// for an answer. Zero is no limit.
func (d Definition) Wait(input *anypb.Any) time.Duration {
	if wait := waits[d.Name]; wait != nil {
		return wait(input)
	}
	return 0
}

// Like rules, these functions are registered during initialization.
var openKeys = map[string]func(*anypb.Any) (string, error){}

// Exclusive limits a contract to one open question per key across all requests.
// The key comes from the complete, immutable input of a worker's human child.
func (c Contract[In, Out]) Exclusive(key func(In) (string, error)) Contract[In, Out] {
	openKeys[c.Name] = func(input *anypb.Any) (string, error) {
		in, err := input.UnmarshalNew()
		if err != nil {
			return "", err
		}
		k, err := key(in.(In))
		if err == nil && k == "" {
			return "", errors.New("an exclusive question needs a key")
		}
		return k, err
	}
	return c
}

// OpenKey takes a checked input. An empty key means that the contract has no
// limit on questions open together.
func (d Definition) OpenKey(input *anypb.Any) (string, error) {
	if key := openKeys[d.Name]; key != nil {
		return key(input)
	}
	return "", nil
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
