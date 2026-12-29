package approval_test

import (
	"bytes"
	"fmt"
	"os/exec"
	"testing"

	"github.com/davecarr1024/denden/internal/approval"
)

// Classify each complete tree against the rules on the trusted base. No code
// or policy from the candidate tree is loaded or executed.
func TestHandoffPaths(t *testing.T) {
	git := func(args ...string) []byte {
		t.Helper()
		out, err := exec.Command("git", args...).Output()
		if err != nil {
			t.Fatal(args, err)
		}
		return out
	}
	base := "21e7cfd10ac0aeef11e28aa7777737b0cb50a3ba"
	if string(git("rev-parse", "HEAD")) != base+"\n" || len(git("status", "--porcelain")) != 0 {
		t.Fatal("use a clean checkout of the trusted revision")
	}
	rules, ok := approval.Parse(string(git("show", base+":"+approval.File)))
	if !ok {
		t.Fatal("invalid trusted standards")
	}
	for _, candidate := range []struct{ name, tree string }{
		{"denden", "a99be66d6339136d1ed251c655202e9d5c8955fa"},
		{"denden-approvals", "d6553837cc48f2ea4ffaedd9534ecbec5c501654"},
		{"denden-findings", "78e961c65c32acc3940667297b8660ae26420345"},
		{"denden-routing", "62555f6a8fa9c6f038b4cc5776d3dd26ff98019c"},
		{"denden-guard", "2f3b8f344d893ec0a1406dd06cdefedf1057bc9e"},
		{"combined", "23916ccb9c4915f841fee3174f952d91d9acec44"},
	} {
		paths := git("diff", "--name-only", "--no-renames", "-z", base, candidate.tree)
		if len(paths) == 0 {
			t.Fatal(candidate.name, "empty diff")
		}
		for _, p := range bytes.Split(bytes.TrimSuffix(paths, []byte{0}), []byte{0}) {
			need := rules.ForFile(string(p))
			fmt.Printf("%s | %s | %s | %s\n", candidate.name, p, need.Step, need.Why)
		}
	}
}
