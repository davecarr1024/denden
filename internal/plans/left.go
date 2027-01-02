package plans

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	planv1 "github.com/davecarr1024/denden/gen/denden/plan/v1"
	"github.com/davecarr1024/denden/internal/plans/readingage"
)

// AtReset returns the percent of the allowance below where Denden stops that a
// window will have left when it resets, at its pace so far. A negative value
// means that it runs out before. A window that has reset is empty. Without a
// reset time, or a name whose last word is its length, the pace is not known,
// and left is what was left at the reading.
func AtReset(window *planv1.Window, stopPercent int32, readAt, now time.Time) (left int32, known bool) {
	if hasReset(window, now) {
		return stopPercent, true
	}
	var length time.Duration
	// The whole last word counts, so that a "15-hour" window is not taken for a
	// "5-hour" one.
	switch window.Name[strings.LastIndex(window.Name, " ")+1:] {
	case "5-hour":
		length = 5 * time.Hour
	case "weekly":
		length = week
	}
	left = stopPercent - window.UsedPercent
	if length == 0 || window.ResetsAt == nil {
		return left, false
	}
	// The share of the window that had passed is 1 - toGo/length. The pace
	// leans towards using half of stopPercent, with the weight of a fifth of a
	// window: (used + 0.2*stopPercent/2) / (share + 0.2). What it adds until the
	// reset, pace * (1 - share), is the fraction more/per. Whole numbers keep
	// the rounding exact, and a week in nanoseconds still fits.
	toGo := min(max(window.ResetsAt.AsTime().Sub(readAt), 0), length)
	more := int64(10*window.UsedPercent+stopPercent) * int64(toGo)
	per := int64(12*length - 10*toGo)
	return left - int32((more+per-1)/per), true
}

func hasReset(window *planv1.Window, now time.Time) bool {
	return window.ResetsAt != nil && !window.ResetsAt.AsTime().After(now)
}

// Short reports whether every plan with a reading is used up or heading to run out before
// a window of it resets, at its pace so far, and there is such a plan.
//
// A reading is made only when its plan is used. So an old one counts as room, or work that
// waits for room could keep it old, unless it says that the plan is used up until a later
// reset.
func Short(listed *planv1.ListReadingsResponse) bool {
	now := listed.GetReadAt().AsTime()
	hasRoom := func(r *planv1.Reading) bool {
		recent := now.Sub(r.ReadAt.AsTime()) < readingage.Limit
		return !slices.ContainsFunc(r.Windows, func(w *planv1.Window) bool {
			if !recent {
				return w.UsedPercent >= r.StopPercent && w.ResetsAt.AsTime().After(now)
			}
			return runsOut(w, r.StopPercent, r.ReadAt.AsTime(), now)
		})
	}
	return len(listed.GetReadings()) > 0 && !slices.ContainsFunc(listed.GetReadings(), hasRoom)
}

// runsOut reports whether a window is used up or heading to run out.
func runsOut(w *planv1.Window, stopPercent int32, readAt, now time.Time) bool {
	left, _ := AtReset(w, stopPercent, readAt, now)
	// A window that is used up can have exactly nothing left.
	return left < 0 || left == 0 && w.UsedPercent >= stopPercent
}

// targets are the percent of its weekly window that a plan is meant to have used by the
// reset. None is above the plan's stop, and a plan without one has nine tenths of its stop.
var targets = map[string]int32{"claude-plan": 95, "codex-plan": 78}

// behind reports whether a plan has a weekly window with a reset still to come, has used
// less of it than an even line to its target gives at the reading, and no other window of
// it is heading to run out.
func behind(r *planv1.Reading, now time.Time) bool {
	tenths := 9 * int64(r.StopPercent)
	if target, ok := targets[r.Plan]; ok {
		tenths = 10 * int64(min(target, r.StopPercent))
	}
	below := false
	for _, w := range r.Windows {
		switch {
		case w.Name == "weekly" && w.ResetsAt != nil && !hasReset(w, now):
			passed := week - w.ResetsAt.AsTime().Sub(r.ReadAt.AsTime())
			below = 10*int64(w.UsedPercent)*int64(week) < tenths*int64(passed)
			if !below {
				return false
			}
		case runsOut(w, r.StopPercent, r.ReadAt.AsTime(), now):
			return false
		}
	}
	return below
}

// pace says whether a recent reading is of a plan that is not behind, and whether the pace
// is the faster one: there is a reading, and every one is recent and behind. So a missing or
// old reading never speeds anything up.
func pace(listed *planv1.ListReadingsResponse) (ahead, faster bool) {
	now := listed.GetReadAt().AsTime()
	faster = len(listed.GetReadings()) > 0
	for _, r := range listed.GetReadings() {
		recent := now.Sub(r.ReadAt.AsTime()) < readingage.Limit
		isBehind := recent && behind(r, now)
		ahead = ahead || recent && !isBehind
		faster = faster && isBehind
	}
	return ahead, faster
}

// Held is what holds Denden back from choosing, by one of a few fixed names, or "".
type Held string

const (
	// HeldByPlan is the use of the plans: they run out, or one of them is ahead of its line.
	HeldByPlan Held = "plan"
	// HeldByWork is what goes on already.
	HeldByWork Held = "under_way"
	// HeldByWaiting is what waits for a person.
	HeldByWaiting Held = "waiting"
	// HeldByHour is the choice of this hour.
	HeldByHour Held = "hour"
	// HeldByNothing is that the last choice found nothing to start.
	HeldByNothing Held = "nothing_left"
)

// EveryHeld lists the names that Holds can give.
var EveryHeld = []Held{HeldByPlan, HeldByWork, HeldByWaiting, HeldByHour, HeldByNothing}

// MaxWaiting is how many changes that Denden chose may wait for a person before it starts
// nothing more by itself.
const MaxWaiting = 3

// Going is what Holds goes by, beside the plans.
type Going struct {
	// Others counts the changes under way that others asked for, and Own those that
	// Denden chose. A held request is in neither.
	Others, Own int
	// Choosing says that a choice goes on.
	Choosing bool
	// Waiting counts the changes that Denden chose and that wait for a person.
	Waiting int
	// Chosen says that the choice of this hour was made, and Nothing that there was
	// nothing left to choose.
	Chosen, Nothing bool
}

// Crowded reports whether what waits for a person leaves no room for one more change. What
// goes on of Denden's own may come to wait too, so it counts with what waits.
func (g Going) Crowded() bool { return g.Own+g.Waiting >= MaxWaiting }

// leaves reports whether what goes on leaves a place for one more, at the faster pace or
// at one at a time. Faster, there are three places, of which Denden's own changes take at
// most two. One at a time, at most one change of others goes on, and none of its own.
func (g Going) leaves(faster bool) bool {
	if faster {
		return !g.Choosing && g.Own < 2 && g.Own+g.Others < 3
	}
	return !g.Choosing && g.Own == 0 && g.Others <= 1
}

// Busy reports whether what goes on leaves no place at the pace that the readings give.
func Busy(listed *planv1.ListReadingsResponse, g Going) bool {
	_, faster := pace(listed)
	return !g.leaves(faster)
}

// Holds says what holds Denden back from choosing, or from starting what it chose, or ""
// if nothing does.
func Holds(listed *planv1.ListReadingsResponse, g Going) Held {
	ahead, faster := pace(listed)
	switch {
	case g.Crowded():
		return HeldByWaiting
	case Short(listed):
		return HeldByPlan
	case !g.leaves(faster):
		// A plan that is ahead holds back what would have a place if it were behind.
		if ahead && g.leaves(true) {
			return HeldByPlan
		}
		return HeldByWork
	case g.Chosen:
		return HeldByHour
	case g.Nothing:
		return HeldByNothing
	}
	return ""
}

// Recent returns, by plan, the readings that are not too old to go by.
func Recent(ctx context.Context, tx pgx.Tx, now time.Time) ([]*planv1.Reading, error) {
	// Query reports its own failure through the rows it returns.
	rows, _ := tx.Query(ctx, `
		SELECT plan, read_at, stop_percent, jsonb_build_object('windows', windows)::text
		FROM plan_readings WHERE read_at > $1 AND read_at <= $2 ORDER BY plan`, now.Add(-readingage.Limit), now)
	readings, err := pgx.CollectRows(rows, reading)
	if err != nil {
		return nil, fmt.Errorf("read the plans' readings: %w", err)
	}
	return readings, nil
}

// week is the length of a weekly window.
const week = 7 * 24 * time.Hour

// Left returns, for each plan with a recent reading, a number that ranks it for
// routing. A plan with a window that is used up gets 0. Any other gets 1000
// plus what AtReset gives for the window that has the least. But if no window
// is running out, and the window named "weekly" has a reset still to come, it
// gets 1000 plus what that one has left, times a week over the time until then,
// counted as at least an hour and at most a week. Of several such windows, the
// one that gives the lowest number counts, in whatever order they come.
func Left(ctx context.Context, tx pgx.Tx, now time.Time) (map[string]int32, error) {
	readings, err := Recent(ctx, tx, now)
	if err != nil {
		return nil, err
	}
	left := map[string]int32{}
	for _, r := range readings {
		least, usedUp := r.StopPercent, false
		weekly := int32(math.MaxInt32) // Stays so without a weekly reset to come.
		for _, w := range r.Windows {
			expected, _ := AtReset(w, r.StopPercent, r.ReadAt.AsTime(), now)
			least = min(least, max(expected, -999))
			usedUp = usedUp || !hasReset(w, now) && w.UsedPercent >= r.StopPercent
			if w.Name == "weekly" && w.ResetsAt != nil && !hasReset(w, now) {
				toGo := min(max(w.ResetsAt.AsTime().Sub(now), time.Hour), week)
				weekly = min(weekly, int32(int64(expected)*int64(week)/int64(toGo)))
			}
		}
		if least >= 0 && weekly < math.MaxInt32 {
			least = weekly
		}
		left[r.Plan] = 1000 + least
		if usedUp {
			left[r.Plan] = 0
		}
	}
	return left, nil
}
