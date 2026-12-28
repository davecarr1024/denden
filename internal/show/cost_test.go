package show_test

import (
	"testing"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/show"
)

// An attempt on a plan bills no money, so it is not shown as money spent.
func TestACostTellsPlanUseFromMoney(t *testing.T) {
	t.Parallel()
	used := func(plan string, micro int64) *taskv1.Attempt {
		return &taskv1.Attempt{Quota: plan, ReservedMicrodollars: 5_000_000, Usage: &taskv1.Usage{Microdollars: micro}}
	}
	paid := &taskv1.Attempt{Usage: &taskv1.Usage{Microdollars: 30_000}}
	unreported := &taskv1.Attempt{ReservedMicrodollars: 20_000}
	for want, attempts := range map[string][]*taskv1.Attempt{
		"$0.0000": nil,
		"$0.0300 and $0.0200 set aside, real cost unknown": {paid, unreported},
		"no money; $2.0000 of the cap used on codex-plan":  {used("codex-plan", 500_000), used("codex-plan", 1_500_000)},
		"no money; $1.0000 of the cap used on claude-plan; $2.0000 of the cap used on codex-plan": {
			used("codex-plan", 2_000_000), used("claude-plan", 1_000_000),
		},
		"$0.0300; $2.0000 of the cap used on codex-plan": {paid, used("codex-plan", 2_000_000)},
		"$0.0000 and $0.0200 set aside, real cost unknown; $2.0000 of the cap used on codex-plan": {
			unreported, used("codex-plan", 2_000_000),
		},
		"no money; $5.0000 of the cap used on codex-plan": {{Quota: "codex-plan", ReservedMicrodollars: 5_000_000}},
		"no money; $1.0000 of the cap used on a b":        {used("a\nb", 1_000_000)},
	} {
		if got := show.Cost(&taskv1.Task{Attempts: attempts}); got != want {
			t.Errorf("the cost of %v is %q, want %q", attempts, got, want)
		}
	}
}
