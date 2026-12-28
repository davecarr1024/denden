package pages

import (
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/task"
)

const (
	// readPatience is how long the table of changes waits for what it reads of
	// the unfinished requests, and then of the ended ones. Together they stay
	// below the time after which an open page calls its facts old.
	readPatience = time.Second
	// lookAgain is how long a cost that can still change is shown before it is
	// read again, and lookSeldom how long one is that is unlikely to.
	lookAgain  = time.Minute
	lookSeldom = time.Hour
)

// measured is what has been read of an ended request.
type measured struct {
	took, cost string
	// tookKnown and settled say that the value can no longer change.
	tookKnown, settled bool
	// read is when the cost was read, and due when one that can still change is
	// worth reading again.
	read, due time.Time
	// tried is when something was last read, or failed to be.
	tried time.Time
}

// wanted says whether there is anything to read.
func (m measured) wanted(now time.Time) bool {
	return !m.tookKnown || (!m.settled && !now.Before(m.due))
}

// keeper remembers what was read of ended requests, so that it is not read
// again. It holds nothing that cannot be read anew.
type keeper struct {
	mu sync.Mutex
	by map[string]measured
}

func (k *keeper) get(id string) measured {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.by[id]
}

func (k *keeper) keep(id string, m measured) {
	k.mu.Lock()
	defer k.mu.Unlock()
	// Another visit may meanwhile have read for good what this one could not.
	old := k.by[id]
	if old.tookKnown {
		m.took, m.tookKnown = old.took, true
	}
	if old.settled || old.read.After(m.read) {
		m.cost, m.settled, m.read, m.due = old.cost, old.settled, old.read, old.due
	}
	k.by[id] = m
}

// trim forgets every request that the rows do not list, so that no more is kept
// than a page shows.
func (k *keeper) trim(rows []changeRow) {
	listed := map[string]bool{}
	for _, row := range rows {
		listed[row.Task.Id] = true
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	maps.DeleteFunc(k.by, func(id string, _ measured) bool { return !listed[id] })
}

// follow says what each unfinished request is doing. They are read side by
// side, so that one that cannot be read does not hold up the others.
func (p pages) follow(ctx context.Context, rows []changeRow) {
	ctx, cancel := context.WithTimeout(ctx, readPatience)
	defer cancel()
	var reads sync.WaitGroup
	for i := range rows {
		if row := &rows[i]; !task.Final(row.Task.State) {
			reads.Go(func() { row.Now = p.doing(ctx, row.Task.Id) })
		}
	}
	reads.Wait()
}

// recall says how long each ended request took and what it used, as far as that
// is kept or can be read in time. What is left is read by a later visit.
func (p pages) recall(ctx context.Context, rows []changeRow) {
	ctx, cancel := context.WithTimeout(ctx, readPatience)
	defer cancel()
	p.kept.trim(rows)
	var ended []*changeRow
	known := map[*taskv1.Task]measured{}
	for i := range rows {
		if row := &rows[i]; task.Final(row.Task.State) {
			ended = append(ended, row)
			known[row.Task] = p.kept.get(row.Task.Id)
		}
	}
	// Those that waited longest come first, so that one that is slow to read
	// cannot always use up the time of the others.
	slices.SortStableFunc(ended, func(a, b *changeRow) int { return known[a.Task].tried.Compare(known[b.Task].tried) })
	for _, row := range ended {
		m := known[row.Task]
		if ctx.Err() == nil && m.wanted(time.Now()) {
			m = p.measure(ctx, row.Task, m)
			p.kept.keep(row.Task.Id, m)
		}
		row.Took, row.Cost = m.took, m.cost
	}
}
