//go:build integration

package scheduler_test

import (
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/types/known/timestamppb"

	planv1 "github.com/davecarr1024/denden/gen/denden/plan/v1"
	"github.com/davecarr1024/denden/internal/plans"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

func TestRoutingFollowsWhatIsLeftOfEachPlan(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	left, right := writing(t, pool), writing(t, dbtest.Another(t, pool))
	a, b := writer("claude-plan"), writer("codex-plan")
	a.MaxMicrodollars, b.MaxMicrodollars = 200, 100
	retry := postpone(time.Nanosecond)
	retry.GetPostpone().QuotaLimited = true
	read := readings(t, pool)

	right.registered("", b)
	left.submit("job", tt.Study("rail").Cap(1000))
	left.registered("", a)
	// Nothing is known of either plan, so the smaller reservation wins.
	first := right.registered("job", b)
	right.finish(first, retry)

	// A plan with more left wins, though it reserves more.
	read("claude-plan", 100, 10, time.Hour)
	read("codex-plan", 80, 70, time.Hour)
	right.registered("", b)
	second := left.registered("job", a)
	left.finish(second, retry)
	if history := left.history("job"); !strings.Contains(fmt.Sprint(history), "claude-plan had 90% left, codex-plan had 10% left") {
		t.Errorf("history = %v", history)
	}

	// A window that has reset since the reading is empty again. Being turned
	// away for being full is not a failure, so the plan is chosen again.
	read("codex-plan", 80, 79, -time.Minute)
	read("claude-plan", 100, 50, time.Hour)
	left.registered("", a)
	third := right.registered("job", b)
	right.finish(third, retry)
	left.registered("", a)
	right.finish(right.registered("job", b), note("done"))
	left.expectNote("job", "done")
}

// readings returns a function that reports how much of a plan is used.
func readings(t *testing.T, pool *pgxpool.Pool) func(plan string, stop, used int32, resets time.Duration) {
	t.Helper()
	service := plans.NewService(pool, slog.New(slog.DiscardHandler))
	return func(plan string, stop, used int32, resets time.Duration) {
		t.Helper()
		_, err := service.ReportReading(t.Context(), connect.NewRequest(&planv1.ReportReadingRequest{Reading: &planv1.Reading{
			Plan: plan, ReadAt: timestamppb.Now(), StopPercent: stop,
			Windows: []*planv1.Window{{Name: "week", UsedPercent: used, ResetsAt: timestamppb.New(time.Now().Add(resets))}},
		}}))
		if err != nil {
			t.Fatal(err)
		}
	}
}
