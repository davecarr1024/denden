package scheduler

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/task"
)

// A request is a root task with all below it. Holding one is Stop for that request alone:
// no new step of it starts, and what runs goes on.

// Holding is the latest hold of a request. It is zero for one that was never held.
type Holding struct {
	// Number names the hold.
	Number int64
	// By is who placed it, and At when.
	By string
	At time.Time
	// LiftedBy and LiftedAt say who ended it and when, and are empty while it holds.
	LiftedBy string
	LiftedAt *time.Time
}

// Holds reports whether the hold has not been lifted. It says nothing of a request that
// has ended, for which a hold no longer matters.
func (h Holding) Holds() bool { return h.Number != 0 && h.LiftedAt == nil }

var (
	// ErrNotUnfinished means that there is no unfinished request with this name to hold.
	ErrNotUnfinished = errors.New("only an unfinished request can be held")
	// ErrHoldMoved means that the request was held or let go on since what a call is for.
	ErrHoldMoved = errors.New("this is not for the last hold of the request")
)

// Holding returns the latest hold of a request.
func (s *Service) Holding(ctx context.Context, root string) (Holding, error) {
	return holding(ctx, s.pool, root)
}

// Held reports whether no new step of a request starts.
func (s *Service) Held(ctx context.Context, root string) (bool, error) {
	last, err := holding(ctx, s.pool, root)
	return last.Holds(), err
}

// Hold has no new step of an unfinished request start, and records who did that. Once it
// returns, no claim on any server starts an attempt at it while it is held. The number is
// that of the latest hold which the caller saw, or 0 if there was none. A request that is
// held stays as it is. Otherwise, after any later hold, it fails with ErrHoldMoved and
// changes nothing, so that a call which is sent again does not hold anew.
func (s *Service) Hold(ctx context.Context, root string, seen int64, by string) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// The lock that claims of the request take, so that each sees the hold or is done.
		if err := lock(ctx, tx, root); err != nil {
			return err
		}
		var state int32
		err := tx.QueryRow(ctx, "SELECT state FROM tasks WHERE id = $1 AND root = $1", root).Scan(&state)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && task.Final(taskv1.State(state)) {
			return ErrNotUnfinished
		}
		if err != nil {
			return fmt.Errorf("read the request: %w", err)
		}
		last, err := holding(ctx, tx, root)
		if err != nil || last.Holds() {
			return err
		}
		if last.Number != seen {
			return ErrHoldMoved
		}
		_, err = tx.Exec(ctx, "INSERT INTO request_holds (root, by_whom, at) VALUES ($1, $2, clock_timestamp())", root, by)
		return err
	})
	if err != nil {
		return fmt.Errorf("hold the request: %w", err)
	}
	return nil
}

// GoOn lifts the hold with this number, and records who did that. If that hold of the
// request was lifted already, or is none of its holds, it fails with ErrHoldMoved and
// changes nothing.
func (s *Service) GoOn(ctx context.Context, root string, number int64, by string) error {
	done, err := s.pool.Exec(ctx, `UPDATE request_holds SET lifted_by = $3, lifted_at = clock_timestamp()
		WHERE root = $1 AND number = $2 AND lifted_at IS NULL`, root, number, by)
	if err == nil && done.RowsAffected() != 1 {
		err = ErrHoldMoved
	}
	if err != nil {
		return fmt.Errorf("let the request go on: %w", err)
	}
	return nil
}

func holding(ctx context.Context, db querier, root string) (Holding, error) {
	// Query reports its own failure through the rows it returns.
	rows, _ := db.Query(ctx, `SELECT number, by_whom, at, coalesce(lifted_by, ''), lifted_at
		FROM request_holds WHERE root = $1 ORDER BY number DESC LIMIT 1`, root)
	found, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Holding])
	if err != nil {
		return Holding{}, fmt.Errorf("read whether the request is held: %w", err)
	}
	if len(found) == 0 {
		return Holding{}, nil
	}
	return found[0], nil
}

// lastLift returns when a request was last let go on, or the zero time if it never was.
func lastLift(ctx context.Context, tx pgx.Tx, root string) (time.Time, error) {
	var at *time.Time
	if err := tx.QueryRow(ctx, "SELECT max(lifted_at) FROM request_holds WHERE root = $1", root).Scan(&at); err != nil {
		return time.Time{}, fmt.Errorf("read when the request was let go on: %w", err)
	}
	if at == nil {
		return time.Time{}, nil
	}
	return *at, nil
}

// refuseIfHeld is part of the transaction of a claim, and of giving a task up for its
// price. Both have the lock on the request's tree, which Hold takes too.
func refuseIfHeld(ctx context.Context, tx pgx.Tx, root string) error {
	last, err := holding(ctx, tx, root)
	if err != nil {
		return err
	}
	if last.Holds() {
		return &task.Refusal{Kind: task.Conflict, Message: "the request is held"}
	}
	return nil
}
