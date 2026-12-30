package scheduler

import (
	"container/list"
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
)

// keptLimit is the most bytes of records, with their IDs, that a server keeps
// for reading again.
const keptLimit = 64 << 20

// rowVersion names one content of a stored task. PostgreSQL gives a row another
// xmin whenever it is written. A restored database may use an ID and xmin again
// for other content, but only after PostgreSQL was started anew.
type rowVersion struct {
	started  int64 // When PostgreSQL started.
	id, xmin string
}

type keptRecord struct {
	version rowVersion
	record  []byte // Never changed.
}

// recordCache keeps the records that were used last, up to a number of bytes.
// It is only a copy: PostgreSQL says which version of a task there is.
type recordCache struct {
	mu          sync.Mutex
	limit, size int
	found       map[rowVersion]*list.Element
	used        list.List // Of keptRecord, the one used last first.
}

func newRecordCache(limit int) *recordCache {
	return &recordCache{limit: limit, found: map[rowVersion]*list.Element{}}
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
	size := len(version.id) + len(record)
	// Another reading may have put it meanwhile.
	if _, ok := c.found[version]; ok || size > c.limit {
		return
	}
	c.found[version] = c.used.PushFront(keptRecord{version, record})
	c.size += size
	for c.size > c.limit {
		oldest := c.used.Remove(c.used.Back()).(keptRecord)
		delete(c.found, oldest.version)
		c.size -= len(oldest.version.id) + len(oldest.record)
	}
}

// loadKept returns what loadTasks would, but fetches only the records that are
// not kept. tx must see one snapshot, in a PostgreSQL that started at started.
// It is only for reading: whatever changes tasks reads them with loadTasks.
func (s *Service) loadKept(ctx context.Context, tx pgx.Tx, started time.Time, which string, args ...any) ([]*taskv1.Task, error) {
	// Query reports its own failure through the rows it returns.
	rows, _ := tx.Query(ctx, "SELECT id, xmin::text FROM tasks "+which, args...)
	versions, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (rowVersion, error) {
		version := rowVersion{started: started.UnixMicro()}
		err := row.Scan(&version.id, &version.xmin)
		return version, err
	})
	if err != nil {
		return nil, fmt.Errorf("load tasks: %w", err)
	}

	records := make([][]byte, len(versions))
	missing := map[string]int{} // Where the record of an ID belongs.
	var ids []string
	for i, version := range versions {
		record, ok := s.records.get(version)
		if !ok {
			missing[version.id] = i
			ids = append(ids, version.id)
		}
		records[i] = record
	}
	if len(ids) > 0 {
		rows, _ := tx.Query(ctx, "SELECT id, record FROM tasks WHERE id = ANY($1)", ids)
		var id string
		var record []byte
		if _, err := pgx.ForEachRow(rows, []any{&id, &record}, func() error {
			i := missing[id]
			records[i] = record
			s.records.put(versions[i], record)
			record = nil // The next row must not overwrite what is kept.
			return nil
		}); err != nil {
			return nil, fmt.Errorf("load tasks: %w", err)
		}
	}

	// A new message each time, because callers change what they get.
	tasks := make([]*taskv1.Task, len(records))
	for i, record := range records {
		tasks[i] = &taskv1.Task{}
		if err := proto.Unmarshal(record, tasks[i]); err != nil {
			return nil, fmt.Errorf("load tasks: %w", err)
		}
	}
	return tasks, nil
}
