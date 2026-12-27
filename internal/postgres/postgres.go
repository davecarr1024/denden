// Package postgres opens the database and manages its schema.
package postgres

import (
	"context"
	"errors"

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
