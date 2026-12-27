// Package value checks and encodes the typed values that Denden stores.
package value

import (
	"errors"
	"fmt"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protopath"
	"google.golang.org/protobuf/reflect/protorange"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/known/anypb"
)

// MaxSize is the most bytes a value may encode to. It keeps large contents out of the table. They belong in blobs.
const MaxSize = 1 << 20

// Canonical checks that a value is of a type this program knows and returns it
// in the one encoding that Denden stores and compares.
func Canonical(value *anypb.Any) (*anypb.Any, error) {
	if value == nil {
		return nil, errors.New("a value is required")
	}
	message, err := value.UnmarshalNew()
	if err != nil {
		return nil, fmt.Errorf("the value cannot be read as %q: %w", value.MessageName(), err)
	}
	known, err := anypb.UnmarshalNew(value, proto.UnmarshalOptions{DiscardUnknown: true})
	// Unknown fields survive decoding, so dropping them changes the size. The
	// exception is a field inside a map entry, which no real schema can have.
	if err != nil || proto.Size(known) != proto.Size(message) {
		return nil, fmt.Errorf("the value has fields that %s does not", value.MessageName())
	}
	// Clients may read any value as JSON, which cannot express some values,
	// such as a time with negative nanoseconds.
	if _, err := protojson.Marshal(known); err != nil {
		return nil, fmt.Errorf("the value cannot be written as JSON: %w", err)
	}
	if holdsAny(known) {
		return nil, fmt.Errorf("%s holds a google.protobuf.Any, whose content cannot be checked", value.MessageName())
	}
	canonical := &anypb.Any{}
	err = anypb.MarshalFrom(canonical, known, proto.MarshalOptions{Deterministic: true})
	if err != nil || len(canonical.Value) > MaxSize {
		return nil, fmt.Errorf("the value must encode to at most %d bytes", MaxSize)
	}
	return canonical, nil
}

// holdsAny reports whether a message is or contains an Any, at any depth.
func holdsAny(message proto.Message) bool {
	const anyName = "google.protobuf.Any"
	// Range fails only if this function does.
	return protorange.Range(message.ProtoReflect(), func(path protopath.Values) error {
		m, ok := path.Index(-1).Value.Interface().(protoreflect.Message)
		if ok && m.Descriptor().FullName() == anyName {
			return errors.New("found")
		}
		return nil
	}) != nil
}

// ToStored returns the bytes of a canonical value. An empty message encodes to no
// bytes, which are nil once it has been read back, and PostgreSQL would take nil
// for a missing value.
func ToStored(value *anypb.Any) []byte {
	return append([]byte{}, value.Value...)
}

// FromStored rebuilds a value from its type name and canonical bytes.
func FromStored(typeName string, encoded []byte) *anypb.Any {
	return &anypb.Any{TypeUrl: "type.googleapis.com/" + typeName, Value: encoded}
}
