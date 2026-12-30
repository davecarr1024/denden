package plans_test

import (
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	planv1 "github.com/davecarr1024/denden/gen/denden/plan/v1"
	"github.com/davecarr1024/denden/internal/plans"
)

func TestAtResetFollowsThePaceOfAWindow(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	in := func(d time.Duration) *timestamppb.Timestamp { return timestamppb.New(at.Add(d)) }
	const day = 24 * time.Hour
	for name, test := range map[string]struct {
		window string
		used   int32
		resets *timestamppb.Timestamp
		now    time.Duration
		left   int32
		known  bool
	}{
		"has reset":           {"other window", 90, in(time.Hour), time.Hour, 80, true},
		"of unknown length":   {"other window", 30, in(time.Hour), 0, 50, false},
		"of another length":   {"15-hour", 30, in(10 * time.Hour), 0, 50, false},
		"with no reset time":  {"weekly", 90, nil, 0, -10, false},
		"half of five hours":  {"5-hour", 30, in(150 * time.Minute), 0, 22, true},
		"early in a week":     {"other weekly", 30, in(6 * day), 0, -45, true},
		"longer than a week":  {"weekly", 30, in(30 * day), 0, -140, true},
		"read past the reset": {"weekly", 30, in(-time.Minute), -time.Hour, 50, true},
	} {
		window := &planv1.Window{Name: test.window, UsedPercent: test.used, ResetsAt: test.resets}
		left, known := plans.AtReset(window, 80, at, at.Add(test.now))
		if left != test.left || known != test.known {
			t.Errorf("%s: left %d, known %t, want %d, %t", name, left, known, test.left, test.known)
		}
	}
}
