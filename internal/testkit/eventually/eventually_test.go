package eventually_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/davecarr1024/denden/internal/testkit/eventually"
)

// recorder stands in for a test, so that a failure can be inspected.
type recorder struct{ failure string }

func (*recorder) Helper() {}
func (r *recorder) Fatalf(format string, args ...any) {
	r.failure = fmt.Sprintf(format, args...)
}

func TestWithinReturnsOnceTheConditionHolds(t *testing.T) {
	calls := 0
	eventually.Within(t, time.Minute, "the third call", func() error {
		if calls++; calls < 3 {
			return errors.New("too early")
		}
		return nil
	})
	if calls != 3 {
		t.Errorf("made %d calls, want 3", calls)
	}
}

func TestWithinReportsWhatWasLastSeen(t *testing.T) {
	r := &recorder{}
	eventually.Within(r, time.Millisecond, "a green light", func() error {
		return errors.New("light is red")
	})
	for _, want := range []string{"a green light", "light is red"} {
		if !strings.Contains(r.failure, want) {
			t.Errorf("failure %q does not mention %q", r.failure, want)
		}
	}
}

func TestReceiveReturnsTheValue(t *testing.T) {
	values := make(chan int)
	go func() { values <- 7 }()
	if got := eventually.Receive(t, time.Minute, "a number", values); got != 7 {
		t.Errorf("received %d, want 7", got)
	}
}

func TestReceiveReportsSilence(t *testing.T) {
	r := &recorder{}
	eventually.Receive(r, time.Millisecond, "a number", make(chan int))
	if !strings.Contains(r.failure, "a number") {
		t.Errorf("failure %q does not say what was awaited", r.failure)
	}
}
