package plans

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/davecarr1024/denden/internal/plans/readingage"
)

// Left returns, for each plan with a recent reading, the percent of its
// allowance that is left below where Denden stops, in the window that has the
// least. A window that has reset since the reading is empty.
func Left(ctx context.Context, tx pgx.Tx, now time.Time) (map[string]int32, error) {
	// Query reports its own failure through the rows it returns.
	rows, _ := tx.Query(ctx, `
		SELECT plan, read_at, stop_percent, jsonb_build_object('windows', windows)::text
		FROM plan_readings WHERE read_at > $1 AND read_at <= $2`, now.Add(-readingage.Limit), now)
	readings, err := pgx.CollectRows(rows, reading)
	if err != nil {
		return nil, fmt.Errorf("read the plans' readings: %w", err)
	}
	left := map[string]int32{}
	for _, r := range readings {
		room := r.StopPercent
		for _, w := range r.Windows {
			if w.ResetsAt == nil || w.ResetsAt.AsTime().After(now) {
				room = min(room, max(r.StopPercent-w.UsedPercent, 0))
			}
		}
		left[r.Plan] = room
	}
	return left, nil
}
