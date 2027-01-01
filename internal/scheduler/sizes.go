package scheduler

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/proto"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
)

// TaskSizes says in one line how much the records of all tasks hold, how much of
// that changed in the last day, how much is a filled-in input that repeats the
// input as it was sent, and which contracts hold the most. It names no task and
// says nothing that a record holds.
func TaskSizes(ctx context.Context, pool *pgxpool.Pool) (string, error) {
	rows, _ := pool.Query(ctx, `SELECT contract, changed_at > now() - interval '1 day', record FROM tasks`)
	var all, recent, twice int
	contracts := map[string]int{}
	var name string
	var changed bool
	var record []byte
	if _, err := pgx.ForEachRow(rows, []any{&name, &changed, &record}, func() error {
		task := &taskv1.Task{}
		if err := proto.Unmarshal(record, task); err != nil {
			return err
		}
		all += len(record)
		if changed {
			recent += len(record)
		}
		if task.CompleteInput != nil && proto.Equal(task.Input, task.CompleteInput) {
			twice += proto.Size(task.CompleteInput)
		}
		contracts[name[strings.LastIndexByte(name, '.')+1:]] += len(record)
		return nil
	}); err != nil {
		return "", fmt.Errorf("read tasks: %w", err)
	}
	most := make([]string, 0, len(contracts))
	for contract := range contracts {
		most = append(most, contract)
	}
	slices.SortFunc(most, func(a, b string) int { return cmp.Or(contracts[b]-contracts[a], strings.Compare(a, b)) })
	most = most[:min(3, len(most))]
	for i, contract := range most {
		most[i] = contract + " " + megabytes(contracts[contract])
	}
	return fmt.Sprintf("tasks %s, changed in a day %s, input twice %s; most: %s",
		megabytes(all), megabytes(recent), megabytes(twice), strings.Join(most, ", ")), nil
}

func megabytes(size int) string { return fmt.Sprintf("%dMB", (size+500_000)/1_000_000) }
