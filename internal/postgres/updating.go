package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Updating reports whether the database takes no writes, as scripts/den.sh has it while
// it backs Den up and tries a new version on a copy, and since when. The time is zero if
// that was not noted.
func Updating(ctx context.Context, pool *pgxpool.Pool) (bool, time.Time, error) {
	var only bool
	var noted string
	err := pool.QueryRow(ctx, `SELECT current_setting('default_transaction_read_only')::bool,
		coalesce(current_setting('denden.frozen_at', true), '')`).Scan(&only, &noted)
	if err != nil || !only {
		return false, time.Time{}, err
	}
	since, _ := time.Parse(time.RFC3339, noted)
	return true, since, nil
}

// Always runs a function in a transaction that writes also then. It is only for what
// must work at any time.
func Always(ctx context.Context, pool *pgxpool.Pool, write func(pgx.Tx) error) error {
	return pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{AccessMode: pgx.ReadWrite}, write)
}
