package build_test

import (
	"testing"

	"github.com/davecarr1024/denden/internal/build"
)

func TestAProgramSaysItsCommitOrThatItDoesNotKnow(t *testing.T) {
	if got := build.Commit(); got != build.Unknown {
		t.Errorf("a program that was not told = %q, want %q", got, build.Unknown)
	}

	defer build.SetCommit("0123abc")()

	if got := build.Commit(); got != "0123abc" {
		t.Errorf("a program that was told = %q", got)
	}
}
