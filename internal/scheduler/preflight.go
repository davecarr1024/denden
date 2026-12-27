package scheduler

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/contract"
)

// Preflight returns an error that names every unfinished task whose version of
// its contract this program lacks. They must be finished or cancelled by a
// program that has it.
func Preflight(ctx context.Context, pool *pgxpool.Pool) error {
	// Query reports its own failure through the rows it returns.
	rows, _ := pool.Query(ctx, "SELECT id, contract, contract_version FROM tasks WHERE state NOT IN ($1, $2, $3) ORDER BY position",
		int32(taskv1.State_STATE_SUCCEEDED), int32(taskv1.State_STATE_FAILED), int32(taskv1.State_STATE_CANCELLED))
	type unfinished struct {
		ID, Contract string
		Version      int32
	}
	tasks, err := pgx.CollectRows(rows, pgx.RowToStructByPos[unfinished])
	if err != nil {
		return fmt.Errorf("read unfinished tasks: %w", err)
	}
	var stuck []string
	for _, t := range tasks {
		if known, err := contract.Find(t.Contract); err != nil || known.Version != t.Version {
			stuck = append(stuck, fmt.Sprintf("%s needs version %d of %s", t.ID, t.Version, t.Contract))
		}
	}
	if len(stuck) > 0 {
		return fmt.Errorf("finish or cancel these first: %s", strings.Join(stuck, "; "))
	}
	return nil
}
