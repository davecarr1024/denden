package work_test

import (
	"testing"
	"testing/synctest"
	_ "unsafe" // To stand in for the linker.

	testingv1 "github.com/davecarr1024/denden/gen/denden/testing/v1"
	"github.com/davecarr1024/denden/internal/testkit/worktest"
)

//go:linkname commit github.com/davecarr1024/denden/internal/build.commit
var commit string

// This test does not run beside others, because the commit is the program's.
func TestAnAttemptNamesTheCommitThatItsWorkerWasBuiltFrom(t *testing.T) {
	const built = "0123456789abcdef0123456789abcdef01234567"
	before := commit
	commit = built
	t.Cleanup(func() { commit = before })

	synctest.Test(t, func(t *testing.T) {
		o := worktest.Simulated(t, lease)
		asked := worktest.Ask(o, "asked", worktest.Look, &testingv1.LookRequest{})
		o.Worker("w", echo().Costing(0)).Start()

		o.Ended(asked.ID)

		if got := o.ExpectAttempts(asked.ID, succeeded)[0].Build; got != built {
			t.Errorf("the attempt names the commit %q, want %q", got, built)
		}
	})
}
