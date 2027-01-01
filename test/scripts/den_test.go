package scripts_test

import (
	"os/exec"
	"strings"
	"testing"
)

// One lost answer of Docker's must not end an update that the copy has passed.
func TestTheCopyIsRemovedWithASecondTry(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		failures, tries string
		removed         bool
	}{
		"at once":               {"0", "1", true},
		"after one lost answer": {"1", "2", true},
		"not if it goes on so":  {"9", "2", false},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			// The two functions as they stand in den.sh, and a stand-in for Compose that
			// counts in a file, because quietly runs it in a shell of its own.
			command := exec.CommandContext(t.Context(), "bash", "-euo", "pipefail", "-c", `
functions="$(sed -n '/^quietly() {$/,/^}$/p; /^remove_copy() {$/,/^}$/p' ../../scripts/den.sh)"
eval "$functions"
say() { echo "den: $*"; }
sleep() { :; }
copy() {
  [ "$*" = "down --volumes" ] || return 2
  echo >>"$tries"
  [ "$(wc -l <"$tries")" -gt "$failures" ] || { echo "error during connect: EOF"; return 1; }
}
tries="$(mktemp)"
trap 'echo "tries: $(($(wc -l <"$tries")))"; rm "$tries"' EXIT
remove_copy
`)
			command.Env = append(command.Environ(), "failures="+test.failures)
			out, err := command.CombinedOutput()
			if (err == nil) != test.removed || !strings.Contains(string(out), "tries: "+test.tries+"\n") ||
				strings.Contains(string(out), "EOF") != (test.failures != "0") {
				t.Errorf("removed: %t, want %t with %s tries; it said:\n%s", err == nil, test.removed, test.tries, out)
			}
		})
	}
}
