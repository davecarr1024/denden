package scheduler

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/davecarr1024/denden/internal/task"
)

// Stopped reports whether no work is handed out.
func (s *Service) Stopped(ctx context.Context) (stopped bool, err error) {
	if err := s.pool.QueryRow(ctx, "SELECT stopped FROM stop").Scan(&stopped); err != nil {
		return false, fmt.Errorf("read whether work is stopped: %w", err)
	}
	return stopped, nil
}

// SetStopped stops work from being handed out, or lets it be handed out again.
// What runs goes on, and everything else, such as cancelling, works as before.
// Once it returns, no claim on any server starts an attempt while stopped.
func (s *Service) SetStopped(ctx context.Context, stopped bool) error {
	done, err := s.pool.Exec(ctx, "UPDATE stop SET stopped = $1", stopped)
	if err == nil && done.RowsAffected() != 1 {
		err = errors.New("its record is missing")
	}
	if err != nil {
		return fmt.Errorf("stop or start work: %w", err)
	}
	return nil
}

// refuseIfStopped is part of the transaction of a claim. The lock it takes makes
// a stop wait for the claims under way, and claims that come later see the stop.
func refuseIfStopped(ctx context.Context, tx pgx.Tx) error {
	var stopped bool
	if err := tx.QueryRow(ctx, "SELECT stopped FROM stop FOR SHARE").Scan(&stopped); err != nil {
		return fmt.Errorf("read whether work is stopped: %w", err)
	}
	if stopped {
		return &task.Refusal{Kind: task.Conflict, Message: "Denden is stopped"}
	}
	return nil
}
