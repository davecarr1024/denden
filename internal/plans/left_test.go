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

func TestPlansAreShortOnlyIfEachOfThemSurelyIs(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	// reading is of a plan that stops at 80 percent, read so long ago, whose week ends so
	// much later than now.
	reading := func(used int32, ago, resets time.Duration) *planv1.Reading {
		return &planv1.Reading{
			ReadAt: timestamppb.New(now.Add(-ago)), StopPercent: 80,
			Windows: []*planv1.Window{{Name: "weekly", UsedPercent: used, ResetsAt: timestamppb.New(now.Add(resets))}},
		}
	}
	const day = 24 * time.Hour
	runsOut := reading(60, 0, 6*day)
	unknownReset := reading(80, 2*time.Hour, 0)
	unknownReset.Windows[0].ResetsAt = nil
	for name, test := range map[string]struct {
		readings []*planv1.Reading
		short    bool
	}{
		"no reading":                       {nil, false},
		"runs out":                         {[]*planv1.Reading{runsOut}, true},
		"one has room":                     {[]*planv1.Reading{runsOut, reading(10, 0, day)}, false},
		"used up as its week ends":         {[]*planv1.Reading{reading(80, 0, time.Nanosecond)}, true},
		"an old reading with room":         {[]*planv1.Reading{runsOut, reading(10, 2*time.Hour, day)}, false},
		"an old reading that ran out":      {[]*planv1.Reading{runsOut, reading(60, time.Hour, 6*day)}, false},
		"an old reading, used up":          {[]*planv1.Reading{runsOut, reading(80, 2*time.Hour, day)}, true},
		"used up, but reset since":         {[]*planv1.Reading{runsOut, reading(80, 2*time.Hour, -time.Hour)}, false},
		"used up, and no reset is known":   {[]*planv1.Reading{runsOut, unknownReset}, false},
		"read just now, and reset already": {[]*planv1.Reading{reading(80, time.Minute, -time.Second)}, false},
	} {
		if got := plans.Short(&planv1.ListReadingsResponse{ReadAt: timestamppb.New(now), Readings: test.readings}); got != test.short {
			t.Errorf("%s: short %t, want %t", name, got, test.short)
		}
	}
}
