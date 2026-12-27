// Package eventually waits for a condition instead of sleeping for a guess.
package eventually

import (
	"time"
)

const pause = 20 * time.Millisecond

// T is the part of testing.TB this package needs.
type T interface {
	Helper()
	Fatalf(format string, args ...any)
}

// Within calls check until it returns nil. If that takes longer than limit,
// the test fails and reports what was awaited and the last error seen.
func Within(t T, limit time.Duration, what string, check func() error) {
	t.Helper()
	deadline := time.Now().Add(limit)
	for {
		err := check()
		if err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("waited %s for %s; last seen: %v", limit, what, err)
			return
		}
		time.Sleep(pause)
	}
}

// Receive waits for a value from a channel, so that a hang fails with an
// explanation.
func Receive[V any](t T, limit time.Duration, what string, from <-chan V) V {
	t.Helper()
	select {
	case got := <-from:
		return got
	case <-time.After(limit):
		t.Fatalf("waited %s for %s", limit, what)
		var nothing V
		return nothing
	}
}
