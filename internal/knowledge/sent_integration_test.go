//go:build integration

package knowledge_test

import (
	"testing"
	"time"

	"github.com/davecarr1024/denden/internal/knowledge"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
)

func TestHowTheLastCopyWasSentIsKept(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	expect := func(arrived bool, problem string) time.Time {
		t.Helper()
		got, err := knowledge.LastSent(t.Context(), pool)
		if err != nil || got == nil || got.At.IsZero() == arrived || got.Problem != problem {
			t.Fatalf("got %+v, %v; want one that arrived: %t, and the problem %q", got, err, arrived, problem)
		}
		return got.At
	}
	record := func(outcome string) {
		t.Helper()
		if err := knowledge.RecordSent(t.Context(), pool, outcome); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := knowledge.LastSent(t.Context(), pool); err != nil || got != nil {
		t.Fatalf("before any: %+v, %v", got, err)
	}

	record(knowledge.NotSent)
	expect(false, knowledge.NotSent)
	record(knowledge.NotRestored) // This one did arrive.
	expect(true, knowledge.NotRestored)
	record(knowledge.Arrived)
	at := expect(true, "")
	record(knowledge.PlacePublic)
	// What arrived before is still there.
	if again := expect(true, knowledge.PlacePublic); !again.Equal(at) {
		t.Errorf("a failure moved the last arrival from %v to %v", at, again)
	}

	if err := knowledge.RecordSent(t.Context(), pool, "a text of its own"); err == nil {
		t.Error("an unknown outcome is kept")
	}
	if err := knowledge.RecordSent(t.Context(), dbtest.Breaking(t, pool, "INSERT INTO knowledge_sent"), knowledge.Arrived); err == nil {
		t.Error("a failure to write is not reported")
	}
	if _, err := knowledge.LastSent(t.Context(), dbtest.Breaking(t, pool, "FROM knowledge_sent")); err == nil {
		t.Error("a failure to read is not reported")
	}
}
