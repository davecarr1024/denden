//go:build claudecode

package develop_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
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
message AskRequest {}
message AskResponse {}
service AService {
  rpc Ask(AskRequest) returns (AskResponse) { option (denden.contract.v1.contract) = {version: 1}; }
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
		echo '# shapes' >internal/contract/shapes.txt && git add -A &&
		git -c user.name=a -c user.email=a@example.com commit --quiet --message buf && git rev-parse HEAD`, "sh", files)
	command.Dir = filepath.Join(root, "o", "r")
	commit, err := command.Output()
	if err != nil {
		t.Fatal(err)
	}
	request := asking(strings.TrimSpace(string(commit)))
	request.MayChange = []string{"proto/denden/a/v1/a.proto"}
	e := &editor{
		script: "mkdir -p proto/denden/a/v1 && cp " + filepath.Join(files, "a.proto") + " proto/denden/a/v1/",
		title:  "Add it", explanation: "Because.",
	}
	_, got, err := run(t, develop.Writer{Editor: e, Generator: "buf", LocalRepositories: root}, develop.WriteChange, &changev1.WriteChangeRequest{Request: request})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got.Diff, "\n+denden.a.v1.AService.Ask 1 ") {
		t.Errorf("the patch has no line for the new contract:\n%s", got.Diff)
	}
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
