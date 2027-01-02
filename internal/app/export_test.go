package app

import (
	"context"
	"log/slog"

	"github.com/davecarr1024/denden/gen/denden/plan/v1/planv1connect"
	"github.com/davecarr1024/denden/internal/model"
)

// What the tests of package app_test reach of how loops say that they wait.
var (
	WatchedDesk    = watchedDesk
	WatchedLessons = watchedLessons
)

// WatchedReadings returns how readings of a plan are reported, and whether the
// last one could not be stored.
func WatchedReadings(plans planv1connect.PlanServiceClient, log *slog.Logger) (func(context.Context, []model.Window), func() bool) {
	return reporting{plans, log}.watched("p", 80)
}

// UnreadPlan returns how the outcome of reading a plan's usage is noted.
func UnreadPlan(log *slog.Logger) func(context.Context, error) {
	return (&waiting{log: log, began: "not read", ended: "read again"}).note
}
