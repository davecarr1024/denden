package knowledge

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Arrived is what scripts/den.sh says once a copy of Knowledge has arrived where it is
// kept. Otherwise it says one of the problems below, and never a text of its own.
const Arrived = "arrived"

// Why a copy did not arrive, or cannot be relied on.
const (
	// PlacePublic is a repository that everybody can read.
	PlacePublic = "public"
	// PlaceChanged is a repository that holds what this Den did not send.
	PlaceChanged = "changed"
	// SecretFound is a text in Knowledge that looks like a key or token.
	SecretFound = "secret"
	// VersionsLost is a Knowledge without something that the last copy holds.
	VersionsLost = "lost"
	// NotRestored is a copy that did arrive, but Knowledge could not be restored from the
	// repository into a database made for the try.
	NotRestored = "unrestored"
	// NotSent is everything else, such as a network that is down.
	NotSent = "failed"
)

// refusal is an error that is one of these problems.
type refusal struct {
	problem string
	error
}

// ProblemOf returns which problem an error of Copy, Check or Restore is.
func ProblemOf(err error) string {
	var refused refusal
	if errors.As(err, &refused) {
		return refused.problem
	}
	return NotSent
}

// Sent is how the last sending of a copy went.
type Sent struct {
	// At is when a copy last arrived, or zero if none did.
	At time.Time
	// Problem is what went wrong the last time, or empty.
	Problem string
}

// RecordSent keeps how the sending of a copy went: Arrived, or a problem.
func RecordSent(ctx context.Context, pool *pgxpool.Pool, outcome string) error {
	if !slices.Contains([]string{Arrived, PlacePublic, PlaceChanged, SecretFound, VersionsLost, NotRestored, NotSent}, outcome) {
		return errors.New("this is no outcome of sending a copy")
	}
	_, err := pool.Exec(ctx, `
		INSERT INTO knowledge_sent AS s (at, problem) VALUES (CASE WHEN $1 IN ($2, $3) THEN now() END, CASE WHEN $1 = $2 THEN '' ELSE $1 END)
		ON CONFLICT (only_one) DO UPDATE SET at = coalesce(excluded.at, s.at), problem = excluded.problem`, outcome, Arrived, NotRestored)
	if err != nil {
		return fmt.Errorf("keep how a copy was sent: %w", err)
	}
	return nil
}

// LastSent returns how the last sending went, or nil if Den has no place to send copies.
func LastSent(ctx context.Context, pool *pgxpool.Pool) (*Sent, error) {
	var sent Sent
	err := pool.QueryRow(ctx, "SELECT coalesce(at, '0001-01-01Z'), problem FROM knowledge_sent").Scan(&sent.At, &sent.Problem)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read how the last copy was sent: %w", err)
	}
	return &sent, nil
}
