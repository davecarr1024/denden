package task

import (
	"fmt"
	"slices"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/known/anypb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/value"
)

// checkBindings makes sure that every binding names an existing sibling and
// that its value will fit the field. It runs before any work is done, so a
// miswired plan fails at once.
func (s *step) checkBindings(task *taskv1.Task, wanted contract.Definition) error {
	if len(task.Bindings) == 0 {
		return nil
	}
	if Owner(task.Id) == "" {
		return refuse(Invalid, "a root task has no siblings to depend on")
	}
	unpacked, _ := task.Input.UnmarshalNew() // Submit has already decoded it once.
	input := unpacked.ProtoReflect()
	for _, binding := range task.Bindings {
		dependency := s.tree.Task(sibling(task.Id, binding.From))
		if dependency == nil || Owner(dependency.Id) != Owner(task.Id) {
			return refuse(Invalid, "%s depends on %q, which its owner has not submitted", task.Id, binding.From)
		}
		source, err := contractOf(dependency)
		if err != nil {
			return refuse(Conflict, "%v", err)
		}
		field := input.Descriptor().Fields().ByName(protoreflect.Name(binding.Field))
		if field == nil || field.Kind() != protoreflect.MessageKind || field.Message().FullName() != source.Output {
			return refuse(Invalid, "field %q of %s cannot hold the %s that %s returns", binding.Field, wanted.Input, source.Output, dependency.Id)
		}
		if !field.IsList() && filled(input, field) {
			return refuse(Invalid, "field %q of %s is filled in twice", binding.Field, wanted.Input)
		}
		input.Mutable(field) // This marks a singular field as filled in.
	}
	return nil
}

// filled reports whether a field, or another choice in its oneof, has a value.
func filled(input protoreflect.Message, field protoreflect.FieldDescriptor) bool {
	if choice := field.ContainingOneof(); choice != nil {
		return input.WhichOneof(choice) != nil
	}
	return input.Has(field)
}

// completeInput fills in a task's input from its dependencies, all of which
// have succeeded. Each value is appended to the encoded input as one more
// field. checkBindings has already matched the types, so what can still fail is
// the size of the result, or a type that this program no longer has.
func (s *step) completeInput(task *taskv1.Task) (*anypb.Any, error) {
	if len(task.Bindings) == 0 {
		return task.Input, nil
	}
	encoded := slices.Clone(task.Input.Value)
	for _, binding := range task.Bindings {
		name := task.Input.MessageName().Append(protoreflect.Name(binding.Field))
		field, err := protoregistry.GlobalFiles.FindDescriptorByName(name)
		if err != nil {
			return nil, fmt.Errorf("find field %s: %w", name, err)
		}
		part := s.tree.Task(sibling(task.Id, binding.From)).Outcome.GetValue()
		number := field.(protoreflect.FieldDescriptor).Number()
		// Checked before it is added, because many bindings may use one value.
		if size := len(encoded) + protowire.SizeTag(number) + protowire.SizeBytes(len(part.Value)); size > value.MaxSize {
			return nil, fmt.Errorf("the complete input must encode to at most %d bytes", value.MaxSize)
		}
		encoded = protowire.AppendTag(encoded, number, protowire.BytesType)
		encoded = protowire.AppendBytes(encoded, part.Value)
	}
	return value.Canonical(&anypb.Any{TypeUrl: task.Input.TypeUrl, Value: encoded})
}
