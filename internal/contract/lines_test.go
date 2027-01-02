package contract_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protowire"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"

	contractv1 "github.com/davecarr1024/denden/gen/denden/contract/v1"
	"github.com/davecarr1024/denden/internal/contract"
)

// oneContract is a set of files with the contract x.S.M, as "buf build" writes it.
func oneContract(version int32, fields int, change func(options *descriptorpb.FileDescriptorProto)) *descriptorpb.FileDescriptorSet {
	options := &descriptorpb.MethodOptions{}
	proto.SetExtension(options, contractv1.E_Contract, &contractv1.Contract{Version: version})
	message := &descriptorpb.DescriptorProto{Name: proto.String("Value")}
	for i := range fields {
		message.Field = append(message.Field, &descriptorpb.FieldDescriptorProto{
			Name: proto.String("f" + strings.Repeat("f", i)), Number: proto.Int32(int32(i + 1)),
			Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
			Type:  descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
		})
	}
	declared := protodesc.ToFileDescriptorProto(contractv1.File_denden_contract_v1_contract_proto)
	if change != nil {
		change(declared)
	}
	return &descriptorpb.FileDescriptorSet{File: []*descriptorpb.FileDescriptorProto{
		protodesc.ToFileDescriptorProto(descriptorpb.File_google_protobuf_descriptor_proto),
		declared,
		{
			Name: proto.String("x.proto"), Package: proto.String("x"), Syntax: proto.String("proto3"),
			Dependency:  []string{"denden/contract/v1/contract.proto"},
			MessageType: []*descriptorpb.DescriptorProto{message},
			Service: []*descriptorpb.ServiceDescriptorProto{{
				Name: proto.String("S"),
				Method: []*descriptorpb.MethodDescriptorProto{{
					Name: proto.String("M"), Options: options,
					InputType: proto.String(".x.Value"), OutputType: proto.String(".x.Value"),
				}},
			}},
		},
	}}
}

func missingLines(t *testing.T, set *descriptorpb.FileDescriptorSet, shapes, published string) ([]string, []string) {
	t.Helper()
	data, err := proto.Marshal(set)
	if err != nil {
		t.Fatal(err)
	}
	lines, hashes, err := contract.MissingLines(data, shapes, published)
	if err != nil {
		t.Fatal(err)
	}
	return lines, hashes
}

func TestTheLinesThatAContractLacks(t *testing.T) {
	t.Parallel()
	// A new contract.
	lines, hashes := missingLines(t, oneContract(1, 1, nil), "", "# none\n")
	if len(lines) != 1 || len(hashes) != 1 || !strings.HasPrefix(lines[0], "x.S.M 1 ") || !strings.HasPrefix(hashes[0], "x.S.M 1 ") {
		t.Fatalf("a new contract has %q and %q", lines, hashes)
	}
	shapes, published := lines[0]+"\n", hashes[0]+"\n"
	// No contract changed.
	if lines, hashes = missingLines(t, oneContract(1, 1, nil), shapes, published); len(lines)+len(hashes) != 0 {
		t.Errorf("nothing changed, but it adds %q and %q", lines, hashes)
	}
	// A raise without a change of shape.
	lines, hashes = missingLines(t, oneContract(2, 1, nil), shapes, published)
	if !slices.Equal(lines, []string{"x.S.M 2"}) || len(hashes) != 1 || !strings.HasPrefix(hashes[0], "x.S.M 2 ") {
		t.Errorf("a raise alone has %q and %q", lines, hashes)
	}
	// A raised version with a new field.
	lines, hashes = missingLines(t, oneContract(2, 2, nil), shapes, published)
	if len(lines) != 1 || len(strings.Fields(lines[0])) != 3 || !strings.HasPrefix(lines[0], "x.S.M 2 +") || len(hashes) != 1 {
		t.Errorf("a raised version has %q and %q", lines, hashes)
	}
	// A line says what differs from the latest version before it.
	lines, _ = missingLines(t, oneContract(3, 1, nil), shapes+"x.S.M 2 +abc\n", published)
	if !slices.Equal(lines, []string{"x.S.M 3 -abc"}) {
		t.Errorf("the version after next has %q", lines)
	}
}

// What the running program has was made from the same files as the lists.
func TestTheListsLackNothingOfTheFilesTheyWereMadeFrom(t *testing.T) {
	t.Parallel()
	set := &descriptorpb.FileDescriptorSet{}
	protoregistry.GlobalFiles.RangeFiles(func(file protoreflect.FileDescriptor) bool {
		set.File = append(set.File, protodesc.ToFileDescriptorProto(file))
		return true
	})
	published, err := readList(".")
	if err != nil {
		t.Fatal(err)
	}
	if lines, hashes := missingLines(t, set, readShapes(t), published); len(lines)+len(hashes) != 0 {
		t.Errorf("the lists lack %q and %q", lines, hashes)
	}
}

func TestNoLineIsMadeWithOptionsThatTheProgramDoesNotHave(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*descriptorpb.FileDescriptorProto){
		"another option": func(f *descriptorpb.FileDescriptorProto) {
			f.MessageType[0].Field = append(f.MessageType[0].Field, &descriptorpb.FieldDescriptorProto{
				Name: proto.String("new"), Number: proto.Int32(9),
				Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
				Type:  descriptorpb.FieldDescriptorProto_TYPE_BOOL.Enum(),
			})
		},
		"another effect": func(f *descriptorpb.FileDescriptorProto) {
			f.EnumType[0].Value = append(f.EnumType[0].Value, &descriptorpb.EnumValueDescriptorProto{
				Name: proto.String("EFFECT_NEW"), Number: proto.Int32(99),
			})
		},
		"an option elsewhere":        nil,
		"an option inside a message": nil,
		"an option that became text": func(f *descriptorpb.FileDescriptorProto) {
			f.Extension[0].Type, f.Extension[0].TypeName = descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(), nil
		},
	} {
		set := oneContract(1, 1, change)
		switch name {
		case "an option that became text":
			// A text that is no message of the old type.
			options := &descriptorpb.MethodOptions{}
			options.ProtoReflect().SetUnknown(protowire.AppendString(protowire.AppendTag(nil, 50100, protowire.BytesType), "\xff"))
			set.File[2].Service[0].Method[0].Options = options
		case "an option inside a message":
			set.File = append(set.File, &descriptorpb.FileDescriptorProto{
				Name: proto.String("z.proto"), Package: proto.String("z"), Syntax: proto.String("proto3"),
				Dependency: []string{"google/protobuf/descriptor.proto"},
				MessageType: []*descriptorpb.DescriptorProto{{
					Name: proto.String("Holder"),
					Extension: []*descriptorpb.FieldDescriptorProto{{
						Name: proto.String("note"), Number: proto.Int32(50998),
						Extendee: proto.String(".google.protobuf.FieldOptions"),
						Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
						Type:     descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
					}},
				}},
			})
		case "an option elsewhere":
			set.File = append(set.File, &descriptorpb.FileDescriptorProto{
				Name: proto.String("y.proto"), Package: proto.String("y"), Syntax: proto.String("proto3"),
				Dependency: []string{"google/protobuf/descriptor.proto"},
				Extension: []*descriptorpb.FieldDescriptorProto{{
					Name: proto.String("note"), Number: proto.Int32(50999),
					Extendee: proto.String(".google.protobuf.MethodOptions"),
					Label:    descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(),
					Type:     descriptorpb.FieldDescriptorProto_TYPE_STRING.Enum(),
				}},
			})
		}
		data, err := proto.Marshal(set)
		if err != nil {
			t.Fatal(err)
		}
		lines, hashes, err := contract.MissingLines(data, "", "")
		if !errors.Is(err, contract.ErrOtherOptions) || len(lines)+len(hashes) != 0 {
			t.Errorf("%s: it adds %q and %q, %v", name, lines, hashes, err)
		}
	}
}

func TestWhatIsNoSetOfFilesIsRefused(t *testing.T) {
	t.Parallel()
	_, _, err := contract.MissingLines([]byte{0xff}, "", "")
	expectError(t, err, "read the contract files")
	// A file that it imports is missing.
	set := oneContract(1, 1, nil)
	set.File = set.File[2:]
	data, err := proto.Marshal(set)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = contract.MissingLines(data, "", "")
	expectError(t, err, "read the contract files")
}
