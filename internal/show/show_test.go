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

// Workers say what is shown here, so it is kept short and on one line.
func TestAnAttemptSaysWhatDidTheWork(t *testing.T) {
	t.Parallel()
	for want, build := range map[string]string{
		"-":                     "",
		"not known":             "unknown",
		"0123456789ab":          "0123456789abcdef0123456789abcdef01234567",
		"0123456789ab-modified": "0123456789abcdef0123456789abcdef01234567-modified",
		"a b":                   "a\nb",
	} {
		if got := show.Commit(&taskv1.Attempt{Build: build}); got != want {
			t.Errorf("the commit %q is shown as %q, want %q", build, got, want)
		}
	}
	for want, usage := range map[string]*taskv1.Usage{
		"-":                              nil,
		"a, b":                           {Models: []string{"a", "b"}},
		"a, c (exact version not known)": {Models: []string{"a"}, UnresolvedModels: []string{"c"}},
	} {
		if got := show.Models(&taskv1.Attempt{Usage: usage}); got != want {
			t.Errorf("{%v} is shown as %q, want %q", usage, got, want)
		}
	}
}

func TestAnAttemptWithoutACostStillNamesItsModels(t *testing.T) {
	t.Parallel()
	attempt := &taskv1.Attempt{UnpricedModels: &taskv1.Models{Models: []string{"a"}, UnresolvedModels: []string{"c"}}}
	if got, want := show.Models(attempt), "a, c (exact version not known)"; got != want {
		t.Errorf("the models are shown as %q, want %q", got, want)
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
