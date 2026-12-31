package model_test

import (
	"errors"
	"testing"
	"time"

	"github.com/davecarr1024/denden/internal/model"
	"github.com/davecarr1024/denden/internal/work"
)

func TestAPlanHasRoomOnlyUnderItsCeiling(t *testing.T) {
	t.Parallel()
	now := time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC)
	window := func(used int, resets time.Duration) model.Window {
		return model.Window{UsedPercent: used, Resets: now.Add(resets)}
	}
	const full = "the made-up plan to refresh, because Denden stops at 80%"
	for name, test := range map[string]struct {
		windows []model.Window
		delay   time.Duration
		waiting string
	}{
		"room":             {[]model.Window{window(0, time.Hour), window(79, time.Hour)}, 0, ""},
		"at the ceiling":   {[]model.Window{window(80, time.Minute)}, time.Minute, full},
		"the later reset":  {[]model.Window{window(95, 40*time.Minute), window(90, time.Minute), window(1, 50*time.Minute)}, 40 * time.Minute, full},
		"a far reset":      {[]model.Window{window(95, 48*time.Hour)}, time.Hour, full},
		"reset is past":    {[]model.Window{window(99, -time.Hour)}, 30 * time.Minute, full},
		"reset is unknown": {[]model.Window{{UsedPercent: 99}}, 30 * time.Minute, full},
		"nothing known":    {nil, 30 * time.Minute, "the made-up plan to say how full it is"},
		"use below zero":   {[]model.Window{window(-1, time.Minute)}, 30 * time.Minute, "the made-up plan to say how full it is"},
		"one below zero":   {[]model.Window{window(95, time.Minute), window(-1, time.Minute)}, 30 * time.Minute, "the made-up plan to say how full it is"},
		"over a hundred":   {[]model.Window{window(101, time.Minute)}, time.Minute, full},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := model.Room("made-up plan", test.windows, 80, now)

			var postponement *work.Postponement
			if test.waiting == "" {
				if err != nil {
					t.Errorf("error = %v, want room", err)
				}
			} else if !errors.As(err, &postponement) || postponement.Delay != test.delay || postponement.WaitingFor != test.waiting ||
				postponement.QuotaLimited != (test.waiting == full) {
				t.Errorf("error = %v, want %s for %q", err, test.delay, test.waiting)
			}
		})
	}
}
