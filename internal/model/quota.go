package model

import (
	"fmt"
	"slices"
	"time"

	"github.com/davecarr1024/denden/internal/work"
)

const (
	// windowDelay is how long a task waits if it is not known when a plan has
	// room again.
	windowDelay = 30 * time.Minute
	// longestDelay is the longest a task waits before the plan is read again,
	// which costs nothing. The plan may free up, the ceiling may be raised, and
	// a reset time may be wrong.
	longestDelay = time.Hour
)

// Window is one period of a subscription plan, and how much of it is used, by
// Denden and by everything else that uses the plan.
type Window struct {
	// Name is such as "5-hour" or "weekly".
	Name string
	// UsedPercent is how much of the window is used, from 0 to 100.
	UsedPercent int
	// Resets is when the window starts again, or zero if that is not known.
	Resets time.Time
}

// Room returns nil if every window of a plan is under the ceiling, in percent.
// Otherwise it returns a *work.Postponement until the full windows reset, but
// for no longer than an hour, after which the plan is read again. With no
// window, or one that is used below 0 percent, how full the plan is is not
// known, and that is not room.
func Room(plan string, windows []Window, ceiling int, now time.Time) error {
	if len(windows) == 0 || slices.ContainsFunc(windows, func(w Window) bool { return w.UsedPercent < 0 }) {
		return &work.Postponement{Unavailable: true, Delay: windowDelay, WaitingFor: "the " + plan + " to say how full it is"}
	}
	full := slices.DeleteFunc(slices.Clone(windows), func(w Window) bool { return w.UsedPercent < ceiling })
	if len(full) == 0 {
		return nil
	}
	var delay time.Duration
	for _, window := range full {
		wait := window.Resets.Sub(now)
		if wait <= 0 {
			wait = windowDelay
		}
		delay = max(delay, wait)
	}
	return &work.Postponement{
		Delay: min(delay, longestDelay), Unavailable: true,
		// The provider's own numbers say that what Denden may use of the plan is used up.
		QuotaLimited: true,
		WaitingFor:   fmt.Sprintf("the %s to refresh, because Denden stops at %d%%", plan, ceiling),
	}
}
