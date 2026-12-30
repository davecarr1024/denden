package work

import (
	"testing"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
)

func TestOnlyTheNamedImplementationIsRevised(t *testing.T) {
	t.Parallel()
	original := Implementation{offer: &taskv1.Offer{Implementation: "pen", ImplementationVersion: "v1"}}

	revised, other := original.Revised("pen", ".1"), original.Revised("ink", ".1")

	if got := revised.offer.ImplementationVersion; got != "v1.1" {
		t.Errorf("the named one has version %q", got)
	}
	if got := other.offer.ImplementationVersion; got != "v1" {
		t.Errorf("another has version %q", got)
	}
	if got := original.offer.ImplementationVersion; got != "v1" {
		t.Errorf("the original has version %q", got)
	}
}
