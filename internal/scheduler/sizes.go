package scheduler

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TaskSizes says in one line how much the records of all tasks hold, how much is
// kept apart from them in pieces, how much of the records changed in the last day,
// and which contracts' records hold the most. It names no task and says nothing
// that a record holds.
func TaskSizes(ctx context.Context, pool *pgxpool.Pool) (string, error) {
	var apart, all, recent int
	rows, _ := pool.Query(ctx, `SELECT contract, sum(octet_length(record)),
		coalesce(sum(octet_length(record)) FILTER (WHERE changed_at > now() - interval '1 day'), 0),
		(SELECT coalesce(sum(octet_length(piece)), 0) FROM pieces)
		FROM tasks GROUP BY contract`)
	contracts := map[string]int{}
	var name string
	var size, changed int
	if _, err := pgx.ForEachRow(rows, []any{&name, &size, &changed, &apart}, func() error {
		all, recent = all+size, recent+changed
		contracts[name[strings.LastIndexByte(name, '.')+1:]] += size
		return nil
	}); err != nil {
		return "", fmt.Errorf("read tasks: %w", err)
	}
	most := make([]string, 0, len(contracts))
	for contract := range contracts {
		most = append(most, contract)
	}
	slices.SortFunc(most, func(a, b string) int { return cmp.Or(contracts[b]-contracts[a], strings.Compare(a, b)) })
	most = most[:min(2, len(most))]
	for i, contract := range most {
		most[i] = contract + " " + megabytes(contracts[contract])
	}
	return fmt.Sprintf("tasks %s, %s of it in a day, pieces %s; most: %s",
		megabytes(all), megabytes(recent), megabytes(apart), strings.Join(most, ", ")), nil
}

func megabytes(size int) string { return fmt.Sprintf("%dMB", (size+500_000)/1_000_000) }
