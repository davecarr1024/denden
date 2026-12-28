//go:build integration

package cli_test

import (
	"strings"
	"testing"
)

// GitHub does not answer, so a command that looks anything up first reports
// that instead of the wrong flag.
func TestAWrongFlagIsRefusedBeforeAnythingIsLookedUp(t *testing.T) {
	t.Parallel()
	c := open(t)
	c.cli.GitHub.API = "http://127.0.0.1:1"
	const wrongCap = "the cap must be from 0 to 1000 dollars"
	for _, test := range []struct {
		command string
		want    string
	}{
		{"drift -cap -1 dave/record dave/planes", wrongCap},
		{"change -cap 2000 dave/planes fold", wrongCap},
		{"review -cap NaN dave/planes a b", wrongCap},
		{"change -cap 5 -rounds 8 dave/planes fold", "a change can have at most 7 rounds"},
	} {
		words := strings.Fields(test.command)
		out, err := c.try(words[0], words[1:]...)
		if err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s said %q and gave the error %v, want %q", test.command, out, err, test.want)
		}
	}
}
