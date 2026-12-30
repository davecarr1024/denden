// Package postgres opens the database and manages its schema.
package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// idleLimit is how long a transaction may wait for its server to go on. A
// server that is frozen or cut off would otherwise keep its locks, and every
// other server would wait for them. It is shorter than a caller's patience, so
// that a call which had to wait can still succeed.
const idleLimit = "5s"

// Open prepares a connection pool. It does not wait for the database, because
// a service must be able to start, and report itself unready, without one.
func Open(ctx context.Context, url string) (*pgxpool.Pool, error) {
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		// The cause may quote the URL, and with it a password.
		return nil, errors.New("the database URL is not valid; it is not shown because it may hold a password")
	}
	// Code that waits for a lock must then see what the previous holder wrote.
	// A server can be set up with a stricter default, which would hide that.
	config.ConnConfig.RuntimeParams["default_transaction_isolation"] = "read committed"
	config.ConnConfig.RuntimeParams["idle_in_transaction_session_timeout"] = idleLimit
	return pgxpool.NewWithConfig(ctx, config)
}

// Read runs a function on the database as it was at one moment, and gives it the
// database's time then. The clocks of servers may differ.
func Read(ctx context.Context, pool *pgxpool.Pool, read func(pgx.Tx, time.Time) error) error {
	// At this level, everything is read as it was at the first statement.
	snapshot := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	return pgx.BeginTxFunc(ctx, pool, snapshot, func(tx pgx.Tx) error {
		var at time.Time
		err := tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&at)
		if err == nil {
			err = read(tx, at)
		}
		return err
	})
}

// Size returns how many bytes the database takes on the disk.
func Size(ctx context.Context, pool *pgxpool.Pool) (bytes int64, err error) {
	err = pool.QueryRow(ctx, "SELECT pg_database_size(current_database())").Scan(&bytes)
	return bytes, err
}
