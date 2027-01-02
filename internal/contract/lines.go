package contract

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"

	contractv1 "github.com/davecarr1024/denden/gen/denden/contract/v1"
)

// This file makes the lines of shapes.txt and published-contracts.txt. The tests
// that compare the lists with the code use it, and so does whoever adds to them.

// ErrOtherOptions is what MissingLines returns for files whose options this
// program cannot read.
var ErrOtherOptions = errors.New("the contract files have options that this program does not have")

// MissingLines returns the lines that shapes.txt and published-contracts.txt,
// given as they are, lack for the contracts of some contract files. set holds
// those as a FileDescriptorSet, which "buf build" writes. A contract whose
// version a list has gets no line for it, and neither does one that cannot be
// hashed. If the files declare the options of a contract otherwise than this
// program has them, or declare an option that it does not have, it returns
// ErrOtherOptions.
func MissingLines(set []byte, shapesNow, publishedNow string) (shapeLines, hashLines []string, err error) {
	// The values of options are decoded only once their declarations are known to
	// be those of this program. Before that they may be anything.
	files, err := filesIn(set, new(protoregistry.Types))
	if err == nil && !sameOptions(files) {
		return nil, nil, ErrOtherOptions
	}
	if err == nil {
		files, err = filesIn(set, protoregistry.GlobalTypes)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("read the contract files: %w", err)
	}
	var contracts []protoreflect.MethodDescriptor
	versions := map[string]int{}
	files.RangeFiles(func(file protoreflect.FileDescriptor) bool {
		for i := range file.Services().Len() {
			methods := file.Services().Get(i).Methods()
			for j := range methods.Len() {
				method := methods.Get(j)
				name := string(method.FullName())
				// Contracts for tests are never published.
				if proto.HasExtension(method.Options(), contractv1.E_Contract) && !strings.HasPrefix(name, "denden.testing.") {
					contracts = append(contracts, method)
					versions[name] = int(proto.GetExtension(method.Options(), contractv1.E_Contract).(*contractv1.Contract).Version)
				}
			}
		}
		return true
	})
	// Of the shapes, only each contract's version and the one before it are needed.
	before := map[string]int{}
	for line := range strings.Lines(shapesNow) {
		if fields := strings.Fields(line); len(fields) >= 2 {
			number, err := strconv.Atoi(fields[1])
			if err == nil && number < versions[fields[0]] && number > before[fields[0]] {
				before[fields[0]] = number
			}
		}
	}
	listed := shapesOf(shapesNow, func(name, text string) bool {
		number, err := strconv.Atoi(text)
		version, ok := versions[name]
		return ok && err == nil && (number == version || number == before[name])
	})
	hashed := map[string]bool{}
	for line := range strings.Lines(publishedNow) {
		if fields := strings.Fields(line); len(fields) == 3 {
			hashed[fields[0]+" "+fields[1]] = true
		}
	}
	for _, method := range contracts {
		name := string(method.FullName())
		version := strconv.Itoa(versions[name])
		key := name + " " + version
		if _, ok := listed[key]; !ok {
			if parts, failed := partsIn(method); failed == nil {
				shapeLines = append(shapeLines, ShapeLine(listed, name, version, hashesOf(parts)))
			}
		}
		if !hashed[key] {
			if hash, failed := Hash(method); failed == nil {
				hashLines = append(hashLines, key+" "+hash)
			}
		}
	}
	slices.Sort(shapeLines)
	slices.Sort(hashLines)
	return shapeLines, hashLines, nil
}

// filesIn reads a FileDescriptorSet, and decodes the values of the options that
// types has.
func filesIn(set []byte, types *protoregistry.Types) (*protoregistry.Files, error) {
	var read descriptorpb.FileDescriptorSet
	if err := (proto.UnmarshalOptions{Resolver: types}).Unmarshal(set, &read); err != nil {
		return nil, err
	}
	return protodesc.NewFiles(&read)
}

// sameOptions reports whether the files declare the options of a contract as
// this program has them, and every other option as it has it too. One that it
// does not have would be left out of a line.
func sameOptions(files *protoregistry.Files) bool {
	same := true
	seen := map[protoreflect.FullName]bool{}
	// reach compares the types of an option's values, in whatever file they are.
	var reach func(protoreflect.FieldDescriptor)
	reach = func(field protoreflect.FieldDescriptor) {
		if enum := field.Enum(); enum != nil {
			found, _ := protoregistry.GlobalFiles.FindDescriptorByName(enum.FullName())
			compiled, ok := found.(protoreflect.EnumDescriptor)
			same = same && ok && proto.Equal(EnumShape(enum), EnumShape(compiled))
		}
		message := field.Message()
		if message == nil || seen[message.FullName()] {
			return
		}
		seen[message.FullName()] = true
		found, _ := protoregistry.GlobalFiles.FindDescriptorByName(message.FullName())
		compiled, ok := found.(protoreflect.MessageDescriptor)
		same = same && ok && proto.Equal(MessageShape(message), MessageShape(compiled))
		for i := range message.Fields().Len() {
			reach(message.Fields().Get(i))
		}
	}
	// An option can be declared in a file, or inside a message.
	var look func(protoreflect.ExtensionDescriptors, protoreflect.MessageDescriptors)
	look = func(extensions protoreflect.ExtensionDescriptors, messages protoreflect.MessageDescriptors) {
		for i := range extensions.Len() {
			read := extensions.Get(i)
			found, _ := protoregistry.GlobalFiles.FindDescriptorByName(read.FullName())
			compiled, ok := found.(protoreflect.FieldDescriptor)
			same = same && ok && proto.Equal(extensionShape(read), extensionShape(compiled))
			reach(read)
		}
		for i := range messages.Len() {
			look(messages.Get(i).Extensions(), messages.Get(i).Messages())
		}
	}
	files.RangeFiles(func(file protoreflect.FileDescriptor) bool {
		look(file.Extensions(), file.Messages())
		return true
	})
	return same
}

// extensionShape is the declaration of an option, without its name in JSON, which
// not every source writes down.
func extensionShape(extension protoreflect.FieldDescriptor) *descriptorpb.FieldDescriptorProto {
	field := protodesc.ToFieldDescriptorProto(extension)
	field.JsonName = nil
	return field
}

// ShapeLine is what a list of shapes needs to say that a version has these parts.
func ShapeLine(listed map[string][]string, name, version string, parts []string) string {
	number, _ := strconv.Atoi(version)
	// Over what is listed, because a version can be any number.
	var before []string
	latest := -1
	for key, found := range listed {
		other, text, _ := strings.Cut(key, " ")
		if earlier, err := strconv.Atoi(text); err == nil && other == name && earlier > latest && earlier < number {
			latest, before = earlier, found
		}
	}
	entries := parts
	if before != nil {
		entries = nil
		for _, part := range before {
			if !slices.Contains(parts, part) {
				entries = append(entries, "-"+part)
			}
		}
		for _, part := range parts {
			if !slices.Contains(before, part) {
				entries = append(entries, "+"+part)
			}
		}
	}
	return strings.Join(append([]string{name, version}, entries...), " ")
}

// Hash is what published-contracts.txt holds of a contract. It covers the method
// and its options, and every message and enum that its input and output reach
// through fields. Comments, the order of declarations, deprecation, and types
// that are not reached do not count. Only proto3 is handled: elsewhere, more
// than the declarations decides what a value means.
func Hash(method protoreflect.MethodDescriptor) (string, error) {
	shape := protodesc.ToMethodDescriptorProto(method)
	// Effects are a set.
	declared := proto.CloneOf(proto.GetExtension(shape.Options, contractv1.E_Contract).(*contractv1.Contract))
	slices.Sort(declared.Effects)
	declared.Effects = slices.Compact(declared.Effects)
	proto.SetExtension(shape.Options, contractv1.E_Contract, declared)
	parts := map[string]any{}
	var errs []error
	include := func(name string, message proto.Message) {
		value, err := CanonicalJSON(message, protojson.MarshalOptions{})
		parts[name], errs = value, append(errs, err)
	}
	include("method", shape)
	// Above, the enum values in options are written as names only.
	numbered, err := CanonicalJSON(shape, protojson.MarshalOptions{UseEnumNumbers: true})
	parts["method, numbered"], errs = numbered, append(errs, err)
	var add func(protoreflect.Descriptor)
	add = func(d protoreflect.Descriptor) {
		name := string(d.FullName())
		if _, seen := parts[name]; seen {
			return
		}
		if d.ParentFile().Syntax() != protoreflect.Proto3 {
			errs = append(errs, fmt.Errorf("%s is not proto3, which a contract's types must be", name))
			return
		}
		switch d := d.(type) {
		case protoreflect.EnumDescriptor:
			if d.Options().(*descriptorpb.EnumOptions).GetAllowAlias() {
				errs = append(errs, fmt.Errorf("%s has allow_alias, which a contract's types may not", name))
			}
			include(name, EnumShape(d))
		case protoreflect.MessageDescriptor:
			include(name, MessageShape(d))
			for i := range d.Fields().Len() {
				field := d.Fields().Get(i)
				if m := field.Message(); m != nil {
					add(m)
				}
				if e := field.Enum(); e != nil {
					add(e)
				}
			}
		}
	}
	// The file of the method may be neither that of its input nor of its output.
	if method.ParentFile().Syntax() != protoreflect.Proto3 {
		errs = append(errs, fmt.Errorf("%s is not proto3, which a contract's method must be", method.FullName()))
	}
	add(method.Input())
	add(method.Output())
	// encoding/json writes the keys of a map in order.
	all, err := json.Marshal(parts)
	return fmt.Sprintf("%x", sha256.Sum256(all)), errors.Join(append(errs, err)...)
}
