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

func TestWhatHoldsDendenBackFollowsTheUseOfThePlans(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	const day = 24 * time.Hour
	window := func(name string, used int32, resets time.Duration) *planv1.Window {
		return &planv1.Window{Name: name, UsedPercent: used, ResetsAt: timestamppb.New(now.Add(resets))}
	}
	// reading is of a plan that stops at so much, with half of its week passed, so that
	// the line of a target of 95 is at 47.5, and of 78 at 39.
	reading := func(plan string, stop, used int32, more ...*planv1.Window) *planv1.Reading {
		return &planv1.Reading{
			Plan: plan, StopPercent: stop, ReadAt: timestamppb.New(now),
			Windows: append([]*planv1.Window{window("weekly", used, 7*day/2)}, more...),
		}
	}
	claude, codex := reading("claude-plan", 100, 47), reading("codex-plan", 100, 38)
	// Both are ahead of their line. The one is an hour old, and the other not yet.
	old, lately := reading("codex-plan", 100, 60), reading("codex-plan", 100, 60)
	old.ReadAt = timestamppb.New(now.Add(-time.Hour))
	lately.ReadAt = timestamppb.New(now.Add(-59 * time.Minute))
	fresh := reading("claude-plan", 100, 0)
	fresh.Windows[0] = window("weekly", 0, 7*day)
	both := []*planv1.Reading{claude, codex}
	beside := plans.Going{Own: 1}
	for name, test := range map[string]struct {
		readings []*planv1.Reading
		going    plans.Going
		held     plans.Held
	}{
		"behind on both":                   {both, beside, ""},
		"behind on one only":               {[]*planv1.Reading{claude, reading("codex-plan", 100, 39)}, beside, plans.HeldByPlan},
		"ahead":                            {[]*planv1.Reading{reading("claude-plan", 100, 48)}, beside, plans.HeldByPlan},
		"ahead, with nothing going on":     {[]*planv1.Reading{reading("claude-plan", 100, 48)}, plans.Going{Others: 1}, ""},
		"the stop is below the target":     {[]*planv1.Reading{reading("claude-plan", 80, 40)}, beside, plans.HeldByPlan},
		"below the stop as target":         {[]*planv1.Reading{reading("claude-plan", 80, 39)}, beside, ""},
		"a plan without a target":          {[]*planv1.Reading{reading("other-plan", 80, 36)}, beside, plans.HeldByPlan},
		"below nine tenths of the stop":    {[]*planv1.Reading{reading("other-plan", 80, 35)}, beside, ""},
		"ahead, not yet an hour old":       {[]*planv1.Reading{claude, lately}, beside, plans.HeldByPlan},
		"ahead, an hour old":               {[]*planv1.Reading{claude, old}, beside, plans.HeldByWork},
		"only an old reading":              {[]*planv1.Reading{old}, beside, plans.HeldByWork},
		"an old reading holds no start":    {[]*planv1.Reading{claude, old}, plans.Going{Others: 1}, ""},
		"no reading":                       {nil, beside, plans.HeldByWork},
		"a week that has just reset":       {[]*planv1.Reading{fresh}, beside, plans.HeldByPlan},
		"no weekly window":                 {[]*planv1.Reading{{Plan: "claude-plan", StopPercent: 80, ReadAt: timestamppb.New(now)}}, beside, plans.HeldByPlan},
		"a 5-hour window with room":        {[]*planv1.Reading{reading("claude-plan", 80, 10, window("5-hour", 1, time.Hour))}, beside, ""},
		"a 5-hour window that runs out":    {[]*planv1.Reading{codex, reading("claude-plan", 80, 10, window("5-hour", 70, 4*time.Hour))}, beside, plans.HeldByPlan},
		"every plan runs out":              {[]*planv1.Reading{reading("claude-plan", 80, 10, window("5-hour", 70, 4*time.Hour))}, plans.Going{}, plans.HeldByPlan},
		"two of its own":                   {both, plans.Going{Own: 2}, plans.HeldByWork},
		"one of its own and one of others": {both, plans.Going{Own: 1, Others: 1}, ""},
		"the owner takes the last place":   {both, plans.Going{Own: 1, Others: 2}, plans.HeldByWork},
		"a choice":                         {both, plans.Going{Choosing: true}, plans.HeldByWork},
		"two others, one at a time":        {nil, plans.Going{Others: 2}, plans.HeldByWork},
		"three wait":                       {both, plans.Going{Waiting: 3}, plans.HeldByWaiting},
		"what goes on may come to wait":    {both, plans.Going{Own: 1, Waiting: 2}, plans.HeldByWaiting},
		"two wait":                         {both, plans.Going{Waiting: 2}, ""},
		"the choice of this hour":          {both, plans.Going{Chosen: true, Nothing: true}, plans.HeldByHour},
		"nothing left to choose":           {both, plans.Going{Nothing: true}, plans.HeldByNothing},
	} {
		listed := &planv1.ListReadingsResponse{ReadAt: timestamppb.New(now), Readings: test.readings}
		if got := plans.Holds(listed, test.going); got != test.held {
			t.Errorf("%s: held by %q, want %q", name, got, test.held)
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
