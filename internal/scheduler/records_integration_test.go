//go:build integration

package scheduler

import (
	"log/slog"
	"testing"
	"time"

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

func TestOnlyAsManyRecordsAreKeptAsFitTheLimit(t *testing.T) {
	t.Parallel()
	pool, fetches := dbtest.Counting(t, dbtest.New(t), "SELECT id, record FROM tasks")
	s := NewService(pool, slog.New(slog.DiscardHandler), Options{Lease: time.Hour, Human: func(string) bool { return false }})
	read := func(ids ...string) {
		t.Helper()
		for _, id := range ids {
			if _, err := s.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: id})); err != nil {
				t.Fatalf("get %s: %v", id, err)
			}
		}
	}
	for _, id := range []string{"a", "b", "c"} {
		if _, err := s.Submit(t.Context(), connect.NewRequest(tt.Look("rail").Request(id, nil))); err != nil {
			t.Fatalf("submit %s: %v", id, err)
		}
	}
	read("a", "b", "c")

	// Any two fit, but not all three.
	limit := s.records.size - 1
	s.records = newRecordCache(limit)
	before := fetches()
	// Reading c drops b, which was used longer ago than a.
	read("a", "b", "a", "c", "a")
	if got := fetches() - before; got != 3 {
		t.Errorf("fetched %d records, want a, b and c once", got)
	}
	read("b")
	if got := fetches() - before; got != 4 {
		t.Errorf("fetched %d records, want b again", got)
	}
	if s.records.size > limit || s.records.used.Len() != 2 || len(s.records.found) != 2 {
		t.Errorf("keeps %d records of %d bytes, want 2 within %d", s.records.used.Len(), s.records.size, limit)
	}

	// A record that is larger than the limit is not kept at all.
	s.records = newRecordCache(1)
	before = fetches()
	read("a", "a")
	if got := fetches() - before; got != 2 || s.records.size != 0 {
		t.Errorf("fetched %d times and keeps %d bytes, want 2 and nothing", got, s.records.size)
	}
}

// Two readings may fetch the same record before either has put it.
func TestARecordThatIsPutTwiceCountsOnce(t *testing.T) {
	t.Parallel()
	records := newRecordCache(keptLimit)
	version := rowVersion{id: "job", xmin: "7"}

	records.put(version, []byte("one"))
	records.put(version, []byte("one"))

	if records.size != len("job")+len("one") || records.used.Len() != 1 {
		t.Errorf("keeps %d records of %d bytes, want one", records.used.Len(), records.size)
	}
}
