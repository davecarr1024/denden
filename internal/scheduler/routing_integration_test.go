//go:build integration

package scheduler_test

import (
	"testing"
	"time"

	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

func TestRoutingReconsidersHistoryCostAndCapAfterRetry(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	left, right := writing(t, pool), writing(t, dbtest.Another(t, pool))
	a, b := writer("claude-plan"), writer("codex-plan")
	b.MaxMicrodollars = 200
	retry := postpone(time.Nanosecond)
	retry.GetPostpone().QuotaLimited = true

	right.registered("", b)
	left.submit("job", tt.Study("rail").Cap(1000))
	left.registered("", a)
	first := right.registered("job", b)
	right.finish(first, retry)

	// Both plans can run again. The untried one wins even though it costs more.
	right.registered("", b)
	second := left.registered("job", a)
	left.finish(second, retry)

	// Both have one attempt, so the smaller reservation wins again.
	left.registered("", a)
	third := right.registered("job", b)
	right.finish(third, retry)

	// Only 200 remains. An unaffordable registration cannot hold the task.
	left.registered("", a)
	right.finish(right.registered("job", b), note("done"))
	left.expectNote("job", "done")
}
