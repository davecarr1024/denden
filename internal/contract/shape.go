package contract

import (
	"cmp"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"

	contractv1 "github.com/davecarr1024/denden/gen/denden/contract/v1"
)

// A program also takes the unfinished tasks of an older version of a contract, if all
// that changed since is that optional things were added. It proves that itself, from
// what shapes.txt holds of the older version and from its own types. It cannot tell
// that code gives a field that is not there the meaning that it had before: whoever
// adds the field sees to that.
//
// A shape is a set of parts, each a short hash: the method, every message and enum
// that the input and output reach, and every field. A line of shapes.txt is
// "name version part...". The first line of a contract holds its whole shape, and each
// later one only what differs from the line before: +part and -part. A version that
// was raised without a change of shape has a line with nothing after its number.

//go:embed shapes.txt
var shapesList string

// shapes are keyed by "name version". Tests add to it.
var shapes = sync.OnceValue(func() *sync.Map {
	found := &sync.Map{}
	for key, parts := range ReadShapes(shapesList) {
		found.Store(key, parts)
	}
	return found
})

// ReadShapes returns the parts of each version that a list holds, in order and
// keyed by "name version".
func ReadShapes(list string) map[string][]string {
	return shapesOf(list, func(string, string) bool { return true })
}

// shapesOf is ReadShapes for the versions that keep names. All versions of a list
// can take memory that grows with the square of its length.
func shapesOf(list string, keep func(name, version string) bool) map[string][]string {
	found := map[string][]string{}
	last := map[string][]string{}
	for line := range strings.Lines(list) {
		fields := strings.Fields(line)
		if len(fields) < 2 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		name := fields[0]
		parts := last[name]
		for _, entry := range fields[2:] {
			if gone, ok := strings.CutPrefix(entry, "-"); ok {
				parts = slices.DeleteFunc(parts, func(p string) bool { return p == gone })
			} else {
				parts = append(parts, strings.TrimPrefix(entry, "+"))
			}
		}
		last[name] = parts
		if keep(name, fields[1]) {
			kept := slices.Clone(parts)
			slices.Sort(kept)
			found[name+" "+fields[1]] = kept
		}
	}
	return found
}

// AddShape tells what an older version of a contract looked like. Tests of what
// becomes of its tasks use it, and nothing else does.
func AddShape(name string, version int32, parts []string) {
	shapes().Store(name+" "+strconv.Itoa(int(version)), parts)
}

// Takes reports whether this program can finish a task of a version of a contract.
func Takes(name string, version int32) bool {
	d, err := Find(name)
	return err == nil && d.Takes(version)
}

// Takes reports whether this program can finish a task of a version of the contract.
func (d Definition) Takes(version int32) bool {
	if version == d.Version {
		return true
	}
	old, ok := listed(d.Name, version)
	if !ok || version > d.Version {
		return false
	}
	parts, err := partsOf(d.Name)
	if err != nil {
		return false
	}
	// Every version since must have added something. One that did not was raised
	// because something means something else, also if a later one adds.
	had := old
	for next := version + 1; next < d.Version; next++ {
		have, ok := listed(d.Name, next)
		if !ok || !grew(had, have) {
			return false
		}
		had = have
	}
	var now []string
	for _, p := range parts {
		now = append(now, p.hash)
	}
	return grew(had, now) && onlyAdds(old, parts)
}

func listed(name string, version int32) ([]string, bool) {
	found, ok := shapes().Load(name + " " + strconv.Itoa(int(version)))
	if !ok {
		return nil, false
	}
	return found.([]string), true
}

// grew reports whether now has all the parts of before, and more.
func grew(before, now []string) bool {
	return len(now) > len(before) && !slices.ContainsFunc(before, func(p string) bool { return !slices.Contains(now, p) })
}

// Older returns the earlier versions whose tasks this program takes.
func (d Definition) Older() []int32 {
	var versions []int32
	for version := range d.Version {
		if d.Takes(version) {
			versions = append(versions, version)
		}
	}
	return versions
}

// onlyAdds reports whether each part that is not an old one may be added.
func onlyAdds(old []string, parts []part) bool {
	return !slices.ContainsFunc(parts, func(p part) bool { return !p.addable && !slices.Contains(old, p.hash) })
}

// Shape returns the parts of a contract as this program has it, in order.
func Shape(name string) ([]string, error) {
	parts, err := partsOf(name)
	return hashesOf(parts), err
}

// hashesOf returns the hashes of the parts, in order.
func hashesOf(parts []part) []string {
	var hashes []string
	for _, p := range parts {
		hashes = append(hashes, p.hash)
	}
	slices.Sort(hashes)
	return hashes
}

type part struct {
	hash string
	// addable says that an older program can do without it: a new message or enum,
	// which only new fields reach, or a new field with no options and in no oneof.
	addable bool
}

func partsOf(name string) ([]part, error) {
	descriptor, err := protoregistry.GlobalFiles.FindDescriptorByName(protoreflect.FullName(name))
	if err != nil {
		return nil, fmt.Errorf("no contract named %q", name)
	}
	method, ok := descriptor.(protoreflect.MethodDescriptor)
	if !ok || !proto.HasExtension(method.Options(), contractv1.E_Contract) {
		return nil, fmt.Errorf("%q is not a contract", name)
	}
	return partsIn(method)
}

// partsIn returns the parts of a contract's method, which need not be one that
// this program was built with.
func partsIn(method protoreflect.MethodDescriptor) ([]part, error) {
	var parts []part
	seen := map[protoreflect.FullName]bool{}
	// Descriptors that were linked into the program can always be written out.
	var failed error
	add := func(addable bool, kind string, of protoreflect.FullName, shape proto.Message) {
		value, err := CanonicalJSON(shape, protojson.MarshalOptions{UseEnumNumbers: true})
		text, encoding := json.Marshal([]any{kind, of, value})
		failed = errors.Join(failed, err, encoding)
		parts = append(parts, part{hash: fmt.Sprintf("%x", sha256.Sum256(text))[:12], addable: addable})
	}
	var reach func(protoreflect.MessageDescriptor)
	reach = func(m protoreflect.MessageDescriptor) {
		if seen[m.FullName()] {
			return
		}
		seen[m.FullName()] = true
		shape := MessageShape(m)
		fields := shape.Field
		shape.Field = nil
		add(true, "message", m.FullName(), shape)
		for _, field := range fields {
			add(field.OneofIndex == nil && field.Options == nil, "field", m.FullName(), field)
		}
		for i := range m.Fields().Len() {
			field := m.Fields().Get(i)
			if inner := field.Message(); inner != nil {
				reach(inner)
			}
			if e := field.Enum(); e != nil && !seen[e.FullName()] {
				seen[e.FullName()] = true
				add(true, "enum", e.FullName(), EnumShape(e))
			}
		}
	}
	// The version is what changes, so it is no part of the shape.
	shape := protodesc.ToMethodDescriptorProto(method)
	declared := proto.CloneOf(proto.GetExtension(shape.Options, contractv1.E_Contract).(*contractv1.Contract))
	declared.Version = 0
	slices.Sort(declared.Effects)
	proto.SetExtension(shape.Options, contractv1.E_Contract, declared)
	add(false, "method", method.FullName(), shape)
	reach(method.Input())
	reach(method.Output())
	return parts, failed
}

// CanonicalJSON leaves out deprecation, and reads protojson back, because
// protojson varies its spacing on purpose.
func CanonicalJSON(message proto.Message, as protojson.MarshalOptions) (any, error) {
	message = proto.Clone(message)
	forgetDeprecation(message.ProtoReflect())
	text, err := as.Marshal(message)
	var value any
	err = errors.Join(err, json.Unmarshal(text, &value))
	return value, err
}

// forgetDeprecation clears "deprecated" from the options of a descriptor and of
// everything in it, and drops options that then say nothing.
func forgetDeprecation(descriptor protoreflect.Message) {
	descriptor.Range(func(field protoreflect.FieldDescriptor, value protoreflect.Value) bool {
		switch {
		case field.IsExtension() || field.Message() == nil:
		case field.IsList():
			for i := range value.List().Len() {
				forgetDeprecation(value.List().Get(i).Message())
			}
		case field.Name() == "options":
			options := value.Message()
			// Not every kind of options has it.
			if deprecated := options.Descriptor().Fields().ByName("deprecated"); deprecated != nil {
				options.Clear(deprecated)
			}
			if proto.Size(options.Interface()) == 0 {
				descriptor.Clear(field)
			}
		default:
			forgetDeprecation(value.Message())
		}
		return true
	})
}

// MessageShape is a message without its nested declarations, which count only
// if a field reaches them, and with fields and oneofs in the order of their
// numbers.
func MessageShape(message protoreflect.MessageDescriptor) *descriptorpb.DescriptorProto {
	shape := protodesc.ToDescriptorProto(message)
	shape.NestedType, shape.EnumType, shape.Extension = nil, nil, nil
	shape.ReservedRange, shape.ReservedName = nil, nil
	for i, field := range shape.Field {
		// Proto3 packs by default, so saying so changes nothing.
		if field.GetOptions().GetPacked() {
			field.Options.Packed = nil
		}
		// Set it always, whether or not the generator wrote it down.
		field.JsonName = proto.String(message.Fields().Get(i).JSONName())
	}
	slices.SortFunc(shape.Field, func(a, b *descriptorpb.FieldDescriptorProto) int {
		return cmp.Compare(a.GetNumber(), b.GetNumber())
	})
	var oneofs []*descriptorpb.OneofDescriptorProto
	moved := map[int32]int32{}
	for _, field := range shape.Field {
		if field.OneofIndex == nil {
			continue
		}
		from := field.GetOneofIndex()
		if _, ok := moved[from]; !ok {
			moved[from] = int32(len(oneofs))
			oneofs = append(oneofs, shape.OneofDecl[from])
		}
		field.OneofIndex = proto.Int32(moved[from])
	}
	shape.OneofDecl = oneofs
	return shape
}

// EnumShape is an enum with its values in the order of their numbers.
func EnumShape(enum protoreflect.EnumDescriptor) *descriptorpb.EnumDescriptorProto {
	shape := protodesc.ToEnumDescriptorProto(enum)
	shape.ReservedRange, shape.ReservedName = nil, nil
	slices.SortFunc(shape.Value, func(a, b *descriptorpb.EnumValueDescriptorProto) int {
		return cmp.Compare(a.GetNumber(), b.GetNumber())
	})
	return shape
}
