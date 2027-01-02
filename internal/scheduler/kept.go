package scheduler

import (
	"container/list"
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
)

// keptLimit is the most bytes of records that a server keeps for later readings.
const keptLimit = 64 << 20

// rowVersion names one content of a task's row. A restored backup can bring back
// an ID and xmin with other content, but only in a PostgreSQL that started anew.
type rowVersion struct {
	started int64 // When PostgreSQL started, in microseconds.
	id      string
	xmin    uint32
}

type keptRecord struct {
	version rowVersion
	record  []byte // Never changed, so it may be read without the lock.
}

// recordCache keeps records as they are stored, and drops those that were used
// longest ago. Only what readers see may come from it, never what is changed.
type recordCache struct {
	mu          sync.Mutex
	limit, size int        // In bytes of records.
	used        *list.List // Of keptRecord, the last used first.
	found       map[rowVersion]*list.Element
}

func newRecordCache() *recordCache {
	return &recordCache{limit: keptLimit, used: list.New(), found: map[rowVersion]*list.Element{}}
}

func (c *recordCache) get(version rowVersion) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	element, ok := c.found[version]
	if !ok {
		return nil, false
	}
	c.used.MoveToFront(element)
	return element.Value.(keptRecord).record, true
}

func (c *recordCache) put(version rowVersion, record []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	// Another reading may have kept it meanwhile.
	if _, ok := c.found[version]; ok || len(record) > c.limit {
		return
	}
	c.found[version] = c.used.PushFront(keptRecord{version: version, record: record})
	c.size += len(record)
	for c.size > c.limit {
		oldest := c.used.Remove(c.used.Back()).(keptRecord)
		delete(c.found, oldest.version)
		c.size -= len(oldest.record)
	}
}

// load returns what loadTasks would, and fetches only the records that are not
// kept. The transaction must read one snapshot, and PostgreSQL must have started
// at the given time.
func (c *recordCache) load(ctx context.Context, tx pgx.Tx, started time.Time, which string, args ...any) ([]*taskv1.Task, error) {
	// Query reports its own failure through the rows it returns.
	rows, _ := tx.Query(ctx, "SELECT id, xmin FROM tasks "+which, args...)
	versions, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (rowVersion, error) {
		version := rowVersion{started: started.UnixMicro()}
		return version, row.Scan(&version.id, &version.xmin)
	})
	if err != nil {
		return nil, fmt.Errorf("load tasks: %w", err)
	}
	tasks := make([]*taskv1.Task, len(versions))
	var missing []string
	at := map[string]int{} // Where each missing task belongs.
	for i, version := range versions {
		record, ok := c.get(version)
		if !ok {
			missing = append(missing, version.id)
			at[version.id] = i
			continue
		}
		tasks[i] = &taskv1.Task{}
		err = errors.Join(err, proto.Unmarshal(record, tasks[i]))
	}
	if len(missing) > 0 {
		var fetched []*taskv1.Task
		var records [][]byte // As stored, or nil where it names pieces.
		// One row at a time, so that only what is kept stays in memory.
		rows, _ = tx.Query(ctx, "SELECT id, record FROM tasks WHERE id = ANY($1)", missing)
		_, fetchErr := pgx.CollectRows(rows, func(row pgx.CollectableRow) (struct{}, error) {
			var id string
			var record []byte
			scanErr := row.Scan(&id, &record)
			i := at[id]
			tasks[i] = &taskv1.Task{}
			err := errors.Join(scanErr, proto.Unmarshal(record, tasks[i]))
			if err == nil {
				fetched = append(fetched, tasks[i])
				if namesPieces(tasks[i]) {
					record = nil
				}
				records = append(records, record)
			}
			return struct{}{}, err
		})
		err = errors.Join(err, fetchErr)
		if err == nil {
			err = hydrate(ctx, tx, fetched)
		}
		for i, t := range fetched {
			if err != nil {
				break
			}
			if records[i] == nil {
				records[i] = encode(t) // Kept whole, so that its pieces are not read again.
			}
			c.put(versions[at[t.Id]], records[i])
		}
	}
	if err != nil {
		return nil, fmt.Errorf("load tasks: %w", err)
	}
	return tasks, nil
}
