//go:build claudecode

package develop_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	"github.com/davecarr1024/denden/internal/develop"
)

// The worker's image has to hold the generator and its plugins, and they have to
// work without a network. scripts/cluster-test.sh runs this there.
func TestTheRealProgramGeneratesCode(t *testing.T) {
	root, base, _ := repository(t)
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
	request := asking(base)
	request.MayChange = []string{"proto/denden/a/v1/a.proto"}
	e := &editor{
		script: "mkdir -p proto/denden/a/v1 && cp " + file + " proto/denden/a/v1/", title: "Add it", explanation: "Because.",
	}
	_, got, err := run(t, develop.Writer{Editor: e, Generator: "buf", LocalRepositories: root}, develop.WriteChange, &changev1.WriteChangeRequest{Request: request})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"gen/denden/a/v1/a.pb.go", "gen/denden/a/v1/av1connect/a.connect.go", "+type AskRequest struct"} {
		if !strings.Contains(got.Diff, want) {
			t.Errorf("the patch does not have %q:\n%s", want, got.Diff)
		}
	}
}
