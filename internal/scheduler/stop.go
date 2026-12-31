package scheduler

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/davecarr1024/denden/internal/postgres"
	"github.com/davecarr1024/denden/internal/task"
)

// Stopping is whether work is handed out, and what last changed that.
type Stopping struct {
	Stopped bool
	// Number is another one after every stop and start.
	Number int64
	// By is who did it, or empty if that was not recorded.
	By string
	At time.Time
}

// ErrMoved means that Denden was stopped or started since the stop that a start is for.
var ErrMoved = errors.New("this start is not for the last stop")

// Stopping returns whether work is handed out, and who changed that last.
func (s *Service) Stopping(ctx context.Context) (Stopping, error) {
	rows, _ := s.pool.Query(ctx, "SELECT stopped, number, by_whom, at FROM stop JOIN stop_changes USING (number, stopped)")
	now, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Stopping])
	if err != nil {
		return Stopping{}, fmt.Errorf("read whether work is stopped: %w", err)
	}
	return now, nil
}

// Updating reports whether an update holds the database still, and since when.
func (s *Service) Updating(ctx context.Context) (bool, time.Time, error) {
	return postgres.Updating(ctx, s.pool)
}

// Stopped reports whether no work is handed out.
func (s *Service) Stopped(ctx context.Context) (bool, error) {
	now, err := s.Stopping(ctx)
	return now.Stopped, err
}

// Stop has no more work handed out, and records who did that. What runs goes on, and
// everything else, such as cancelling, works as before. Once it returns, no claim on any
// server starts an attempt while stopped. Every stop counts, also while stopped, so that
// a start that was meant before it does not undo it.
func (s *Service) Stop(ctx context.Context, by string) error {
	// Also while an update holds the database still: the update then gives up.
	err := postgres.Always(ctx, s.pool, func(tx pgx.Tx) error {
		done, err := tx.Exec(ctx, changeStop, true, by, nil)
		if err == nil && done.RowsAffected() != 1 {
			err = errors.New("its record is missing")
		}
		return err
	})
	if err != nil {
		return fmt.Errorf("stop work: %w", err)
	}
	return nil
}

// Start lets work be handed out again after the stop with this number, and records who did
// that. Whether they may is for the caller to know. After any other stop or start it fails
// with ErrMoved and changes nothing.
func (s *Service) Start(ctx context.Context, number int64, by string) error {
	done, err := s.pool.Exec(ctx, changeStop, false, by, &number)
	if err == nil && done.RowsAffected() != 1 {
		err = ErrMoved
	}
	if err != nil {
		return fmt.Errorf("start work: %w", err)
	}
	return nil
}

// changeStop stops or starts, and records it. With a number, only that stop is changed.
const changeStop = `
	WITH now AS (
		UPDATE stop SET stopped = $1, number = number + 1
		WHERE $3::bigint IS NULL OR stopped AND number = $3 RETURNING number, stopped)
	INSERT INTO stop_changes (number, stopped, by_whom, at) SELECT number, stopped, $2, clock_timestamp() FROM now`

// lastStart returns when work was last started again, or the zero time if it
// never was. Number 0 is the record that the migration made, and no start.
func lastStart(ctx context.Context, tx pgx.Tx) (time.Time, error) {
	var at *time.Time
	if err := tx.QueryRow(ctx, "SELECT max(at) FROM stop_changes WHERE NOT stopped AND number > 0").Scan(&at); err != nil {
		return time.Time{}, fmt.Errorf("read when work was started: %w", err)
	}
	if at == nil {
		return time.Time{}, nil
	}
	return *at, nil
}

// refuseIfStopped is part of the transaction of a claim, and of giving a task up.
// The lock it takes makes a stop or start wait for those under way, and those that
// come later see it.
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
