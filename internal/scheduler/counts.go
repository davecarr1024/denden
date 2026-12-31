package scheduler

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
)

// Count is how many unfinished tasks of a contract do the same: they are "blocked" by
// others, "handed_off" to a child that answers for them, "waiting" for a worker, "postponed" until a time or a plan has room, "running",
// or "asking" a person.
type Count struct {
	Contract string
	Doing    string
	Tasks    int64
}

// Counts returns what all unfinished tasks do now.
func (s *Service) Counts(ctx context.Context) ([]Count, error) {
	rows, _ := s.pool.Query(ctx, `
		SELECT contract, CASE
			WHEN state=$1 THEN 'blocked'
			WHEN state=$2 THEN 'running'
			WHEN state=$4 THEN 'handed_off'
			WHEN human THEN 'asking'
			WHEN not_before > clock_timestamp() AND plan_wait IS NULL THEN 'postponed'
			WHEN (SELECT min(until::timestamptz) FROM jsonb_each_text(plan_wait) AS plans (plan, until)) > clock_timestamp() THEN 'postponed'
			ELSE 'waiting' END AS doing, count(*)
		FROM tasks WHERE state IN ($1, $2, $3, $4) GROUP BY contract, doing ORDER BY contract, doing`,
		int32(taskv1.State_STATE_BLOCKED), int32(taskv1.State_STATE_RUNNING), int32(taskv1.State_STATE_READY),
		int32(taskv1.State_STATE_HANDED_OFF))
	counts, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Count])
	if err != nil {
		return nil, fmt.Errorf("count the unfinished tasks: %w", err)
	}
	return counts, nil
}

// Seen is when a worker last offered to fulfil a contract, by the plan that it draws on.
type Seen struct {
	Contract string
	Plan     string
	At       time.Time
}

// SeenOffers returns when each contract was last offered, whatever the implementation.
func (s *Service) SeenOffers(ctx context.Context) ([]Seen, error) {
	rows, _ := s.pool.Query(ctx, `SELECT contract, plan, max(seen_at) FROM implementations GROUP BY 1, 2 ORDER BY 1, 2`)
	seen, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Seen])
	if err != nil {
		return nil, fmt.Errorf("read what workers offered: %w", err)
	}
	return seen, nil
}
