package show_test

import (
	"testing"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/show"
)

func TestAStateSaysWhatATaskWaitsFor(t *testing.T) {
	t.Parallel()
	ready, blocked := taskv1.State_STATE_READY, taskv1.State_STATE_BLOCKED
	for want, given := range map[string]*taskv1.Task{
		"ready":                      {State: ready},
		"waiting for a person":       {State: ready, Human: true},
		"waiting for a limit":        {State: ready, WaitingFor: "a limit"},
		"waiting for budget":         {State: ready, UnaffordableMicrodollars: 5},
		"blocked":                    {State: blocked},
		"waiting for another server": {State: ready, Human: true, Stalled: true},
		"handed off":                 {State: taskv1.State_STATE_HANDED_OFF},
	} {
		if got := show.State(given); got != want {
			t.Errorf("{%v} is %q, want %q", given, got, want)
		}
	}
}

func TestAnAmountIsExact(t *testing.T) {
	t.Parallel()
	for micro, want := range map[int64]string{0: "$0.0000", 1_250_000: "$1.2500", 101: "$0.000101", 9_007_199_254_740_993: "$9007199254.740993"} {
		if got := show.Dollars(micro); got != want {
			t.Errorf("%d is %s, want %s", micro, got, want)
		}
	}
}
