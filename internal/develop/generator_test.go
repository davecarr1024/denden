//go:build claudecode

package develop_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protodesc"
	"google.golang.org/protobuf/types/descriptorpb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	contractv1 "github.com/davecarr1024/denden/gen/denden/contract/v1"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/develop"
)

// The real program has to build the contract files so that the lines of a new
// contract can be made from them. The repository declares the options of a
// contract as the worker has them, but for comments.
func TestTheRealProgramBuildsWhatTheListsAreMadeFrom(t *testing.T) {
	root, _, _ := repository(t)
	const options = `syntax = "proto3";
package denden.contract.v1;
import "google/protobuf/descriptor.proto";
option go_package = "example.com/gen/denden/contract/v1;contractv1";
extend google.protobuf.MethodOptions { Contract contract = 50100; }
message Contract {
  int32 version = 1;
  bool reusable = 2;
  repeated Effect effects = 3;
}
enum Effect {
  EFFECT_UNSPECIFIED = 0;
  EFFECT_READ_NETWORK = 1;
  EFFECT_SPEND_MONEY = 2;
  EFFECT_WRITE_KNOWLEDGE = 3;
  EFFECT_PUBLISH_CHANGE = 4;
  EFFECT_LAND_CHANGE = 5;
}
`
	const added = `syntax = "proto3";
package denden.a.v1;
import "denden/contract/v1/contract.proto";
option go_package = "example.com/gen/denden/a/v1;av1";
message AskRequest { string some_text = 1; }
message AskResponse { Mood mood = 1; }
enum Mood { MOOD_UNSPECIFIED = 0; }
service AService {
  rpc Ask(AskRequest) returns (AskResponse) {
    option (denden.contract.v1.contract) = {version: 1, effects: [EFFECT_SPEND_MONEY]};
  }
}
`
	files := t.TempDir()
	for name, content := range map[string]string{"contract.proto": options, "a.proto": added} {
		if err := os.WriteFile(filepath.Join(files, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	command := exec.Command("sh", "-c", `printf 'version: v2\nmodules:\n  - path: proto\n' >buf.yaml &&
		mkdir -p proto/denden/contract/v1 internal/contract && cp "$1"/contract.proto proto/denden/contract/v1/ &&
		echo '# shapes' >internal/contract/shapes.txt &&
		echo '# published' >internal/contract/published-contracts.txt && git add -A &&
		git -c user.name=a -c user.email=a@example.com commit --quiet --message buf && git rev-parse HEAD`, "sh", files)
	command.Dir = filepath.Join(root, "o", "r")
	commit, err := command.Output()
	if err != nil {
		t.Fatal(err)
	}
	request := asking(strings.TrimSpace(string(commit)))
	request.MayChange = []string{"proto/denden/a/v1/a.proto", "internal/contract/published-contracts.txt"}
	e := &editor{
		script: "mkdir -p proto/denden/a/v1 && cp " + filepath.Join(files, "a.proto") + " proto/denden/a/v1/",
		title:  "Add it", explanation: "Because.",
	}
	_, got, err := run(t, develop.Writer{Editor: e, Generator: "buf", LocalRepositories: root}, develop.WriteChange, &changev1.WriteChangeRequest{Request: request})
	if err != nil {
		t.Fatal(err)
	}
	// What buf builds gives the same lines as the descriptors of compiled code.
	shapes, hashes := linesOfTheAddedContract(t)
	for _, want := range []string{shapes, hashes} {
		if !strings.Contains(got.Diff, "\n+"+want+"\n") {
			t.Errorf("the patch does not have the line %q:\n%s", want, got.Diff)
		}
	}
}

// linesOfTheAddedContract are the lines of the contract that the test above adds,
// made from descriptors as the Go code generator holds them.
func linesOfTheAddedContract(t *testing.T) (shape, hash string) {
	t.Helper()
	options := &descriptorpb.MethodOptions{}
	proto.SetExtension(options, contractv1.E_Contract, &contractv1.Contract{
		Version: 1, Effects: []contractv1.Effect{contractv1.Effect_EFFECT_SPEND_MONEY},
	})
	field := func(name, json string, kind descriptorpb.FieldDescriptorProto_Type) *descriptorpb.FieldDescriptorProto {
		return &descriptorpb.FieldDescriptorProto{
			Name: proto.String(name), JsonName: proto.String(json), Number: proto.Int32(1),
			Label: descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL.Enum(), Type: kind.Enum(),
		}
	}
	mood := field("mood", "mood", descriptorpb.FieldDescriptorProto_TYPE_ENUM)
	mood.TypeName = proto.String(".denden.a.v1.Mood")
	set, err := proto.Marshal(&descriptorpb.FileDescriptorSet{File: []*descriptorpb.FileDescriptorProto{
		protodesc.ToFileDescriptorProto(descriptorpb.File_google_protobuf_descriptor_proto),
		protodesc.ToFileDescriptorProto(contractv1.File_denden_contract_v1_contract_proto),
		{
			Name: proto.String("denden/a/v1/a.proto"), Package: proto.String("denden.a.v1"), Syntax: proto.String("proto3"),
			Dependency: []string{"denden/contract/v1/contract.proto"},
			MessageType: []*descriptorpb.DescriptorProto{
				{Name: proto.String("AskRequest"), Field: []*descriptorpb.FieldDescriptorProto{
					field("some_text", "someText", descriptorpb.FieldDescriptorProto_TYPE_STRING),
				}},
				{Name: proto.String("AskResponse"), Field: []*descriptorpb.FieldDescriptorProto{mood}},
			},
			EnumType: []*descriptorpb.EnumDescriptorProto{{
				Name:  proto.String("Mood"),
				Value: []*descriptorpb.EnumValueDescriptorProto{{Name: proto.String("MOOD_UNSPECIFIED"), Number: proto.Int32(0)}},
			}},
			Service: []*descriptorpb.ServiceDescriptorProto{{
				Name: proto.String("AService"),
				Method: []*descriptorpb.MethodDescriptorProto{{
					Name: proto.String("Ask"), Options: options,
					InputType: proto.String(".denden.a.v1.AskRequest"), OutputType: proto.String(".denden.a.v1.AskResponse"),
				}},
			}},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	shapes, hashes, err := contract.MissingLines(set, "", "")
	if err != nil || len(shapes) != 1 || len(hashes) != 1 {
		t.Fatalf("the lines are %q and %q, %v", shapes, hashes, err)
	}
	return shapes[0], hashes[0]
}

// The worker's image has to hold the generator and its plugins, and they have to
// work without a network. scripts/cluster-test.sh runs this there.
func TestTheRealProgramGeneratesCode(t *testing.T) {
	root, _, _ := repository(t)
	const contract = `syntax = "proto3";
package denden.a.v1;
import "google/protobuf/timestamp.proto";
option go_package = "example.com/gen/denden/a/v1;av1";
message AskRequest { google.protobuf.Timestamp at = 1; }
message AskResponse {}
service AService { rpc Ask(AskRequest) returns (AskResponse); }
`
	file := filepath.Join(t.TempDir(), "a.proto")
	if err := os.WriteFile(file, []byte(contract), 0o600); err != nil {
		t.Fatal(err)
	}
	origin := filepath.Join(root, "o", "r")
	command := exec.Command("sh", "-c", `printf 'version: v2\nmodules:\n  - path: proto\n' >buf.yaml &&
		mkdir -p proto/denden/a/v1 gen/denden/a/v1 && echo '// gone' | tee proto/denden/a/v1/old.proto >gen/denden/a/v1/old.pb.go &&
		git add -A &&
		git -c user.name=a -c user.email=a@example.com commit --quiet --message buf && git rev-parse HEAD`)
	command.Dir = origin
	commit, err := command.Output()
	if err != nil {
		t.Fatal(err)
	}
	request := asking(strings.TrimSpace(string(commit)))
	request.MayChange = []string{"proto/denden/a/v1/a.proto", "proto/denden/a/v1/old.proto"}
	e := &editor{
		script: "rm proto/denden/a/v1/old.proto && cp " + file + " proto/denden/a/v1/", title: "Add it", explanation: "Because.",
	}
	_, got, err := run(t, develop.Writer{Editor: e, Generator: "buf", LocalRepositories: root}, develop.WriteChange, &changev1.WriteChangeRequest{Request: request})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(got.Diff, "\ndeleted file mode ") != 2 {
		t.Errorf("the code of the contract file that is gone is still there:\n%s", got.Diff)
	}
	for _, want := range []string{"gen/denden/a/v1/a.pb.go", "gen/denden/a/v1/av1connect/a.connect.go", "+type AskRequest struct"} {
		if !strings.Contains(got.Diff, want) {
			t.Errorf("the patch does not have %q:\n%s", want, got.Diff)
		}
	}
}
