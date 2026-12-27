package postgres

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

//go:embed migrations/*.sql
var embedded embed.FS

// migrationLock is an arbitrary number that every migrating process agrees on.
const migrationLock = 7310021

// Migration is one numbered, never-edited schema change.
type Migration struct {
	Version int
	Name    string
	SQL     string
}

// Migrations returns Denden's own schema changes in order.
func Migrations() []Migration {
	return must(ParseMigrations(embedded))
}

// must turns an error into a panic. It is only for values compiled into the
// program, where an error means a broken build.
func must[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}
	return value
}

// ParseMigrations reads files named like migrations/0001_name.sql. Versions
// must count up from 1 without gaps, so a lost or duplicated file is an error.
func ParseMigrations(files fs.FS) ([]Migration, error) {
	entries, err := fs.ReadDir(files, "migrations")
	if err != nil {
		return nil, fmt.Errorf("list migrations: %w", err)
	}
	var migrations []Migration
	for i, entry := range entries {
		name := entry.Name()
		m := Migration{Version: i + 1, Name: name}
		if want := fmt.Sprintf("%04d_", m.Version); !strings.HasPrefix(name, want) {
			return nil, fmt.Errorf("migration %s: expected a name that starts with %s", name, want)
		}
		sql, err := fs.ReadFile(files, "migrations/"+name)
		if err != nil {
			return nil, fmt.Errorf("read migration %s: %w", name, err)
		}
		m.SQL = string(sql)
		migrations = append(migrations, m)
	}
	return migrations, nil
}

// Migrate applies every migration the database does not have yet and returns
// the ones it applied. All of them commit together or not at all. Processes
// that migrate at the same time take turns.
func Migrate(ctx context.Context, pool *pgxpool.Pool, migrations []Migration) ([]Migration, error) {
	var applied []Migration
	err := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", migrationLock); err != nil {
			return fmt.Errorf("wait for other migrations: %w", err)
		}
		current, err := SchemaVersion(ctx, tx)
		if err != nil {
			return err
		}
		for _, m := range migrations {
			if m.Version <= current {
				continue
			}
			// A migration may hold several statements, which the simple
			// protocol runs together.
			if _, err := tx.Exec(ctx, m.SQL, pgx.QueryExecModeSimpleProtocol); err != nil {
				return fmt.Errorf("apply migration %s: %w", m.Name, err)
			}
			applied = append(applied, m)
		}
		if len(applied) == 0 {
			return nil
		}
		return recordVersion(ctx, tx, current+len(applied))
	})
	if err != nil {
		return nil, fmt.Errorf("migrate: %w", err)
	}
	return applied, nil
}

func recordVersion(ctx context.Context, tx pgx.Tx, version int) error {
	_, err := tx.Exec(ctx, fmt.Sprintf(`
		CREATE TABLE IF NOT EXISTS schema_version (version integer NOT NULL);
		DELETE FROM schema_version;
		INSERT INTO schema_version (version) VALUES (%d)`, version), pgx.QueryExecModeSimpleProtocol)
	if err != nil {
		return fmt.Errorf("record schema version: %w", err)
	}
	return nil
}

// querier is the part of a pool or transaction that reads one row.
type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// SchemaVersion returns the version of the newest applied migration, or 0 for
// an empty database.
func SchemaVersion(ctx context.Context, db querier) (int, error) {
	var exists bool
	if err := db.QueryRow(ctx, "SELECT to_regclass('schema_version') IS NOT NULL").Scan(&exists); err != nil {
		return 0, fmt.Errorf("look for schema version: %w", err)
	}
	if !exists {
		return 0, nil
	}
	var version int
	if err := db.QueryRow(ctx, "SELECT version FROM schema_version").Scan(&version); err != nil {
		return 0, fmt.Errorf("read schema version: %w", err)
	}
	return version, nil
}

// Ready reports whether the database is reachable and has at least the schema
// this program needs. A newer schema is accepted, so that old copies keep
// serving while a new release rolls out.
func Ready(ctx context.Context, db querier) error {
	version, err := SchemaVersion(ctx, db)
	if err != nil {
		return err
	}
	if need := len(Migrations()); version < need {
		return fmt.Errorf("database schema is version %d, need %d: run denden migrate", version, need)
	}
	return nil
}
