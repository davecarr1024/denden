package show

import (
	"fmt"
	"slices"
	"time"

	planv1 "github.com/davecarr1024/denden/gen/denden/plan/v1"
	"github.com/davecarr1024/denden/internal/plans"
	"github.com/davecarr1024/denden/internal/plans/readingage"
)

// subscriptions are the plans that Denden knows to draw on, each shown also
// before it has a reading.
var subscriptions = []string{"claude-plan", "codex-plan"}

// PlanRow is one window of a plan, in words.
type PlanRow struct{ Plan, Window, Used, Stops, Resets, Read string }

// Plans describes the latest reading of each plan. Nothing is guessed: a plan
// that was never read is not known, and neither is a window since it reset.
func Plans(listed *planv1.ListReadingsResponse) []PlanRow {
	now := listed.GetReadAt().AsTime()
	read := map[string]*planv1.Reading{}
	names := slices.Clone(subscriptions)
	for _, r := range listed.GetReadings() {
		read[r.Plan] = r
		names = append(names, r.Plan)
	}
	slices.Sort(names)
	var rows []PlanRow
	for _, name := range slices.Compact(names) {
		r := read[name]
		if r == nil {
			rows = append(rows, PlanRow{Plan: name, Window: "-", Used: "not known", Stops: "-", Resets: "-", Read: "never"})
			continue
		}
		age := now.Sub(r.ReadAt.AsTime())
		when := ago(age)
		if age > readingage.Limit {
			when += ", too old to choose by"
		}
		for _, w := range r.Windows {
			row := PlanRow{
				Plan: name, Window: w.Name, Used: fmt.Sprintf("%d%%", w.UsedPercent), Stops: fmt.Sprintf("%d%%", r.StopPercent),
				Resets: "not known", Read: when,
			}
			if w.ResetsAt != nil {
				if left := w.ResetsAt.AsTime().Sub(now); left > 0 {
					row.Resets = "in " + span(left)
					switch {
					case age > readingage.Limit:
					// Nothing more is spent from it, so there is no pace to go by.
					case w.UsedPercent >= r.StopPercent:
						row.Resets += ", used up until then"
					default:
						row.Resets += forecast(w, r, now)
					}
				} else {
					row.Used, row.Resets = "not known", "since it was read"
				}
			}
			rows = append(rows, row)
		}
	}
	return rows
}

// forecast says what a window that has not reset is expected to have left when
// it does, or nothing where its pace is not known.
func forecast(w *planv1.Window, r *planv1.Reading, now time.Time) string {
	left, known := plans.AtReset(w, r.StopPercent, r.ReadAt.AsTime(), now)
	switch {
	case !known:
		return ""
	case left > 0:
		return fmt.Sprintf(", about %d%% unused by then", left)
	// AtReset rounds down, so -1 is what is short by less than 1 percent.
	case left < -1:
		return fmt.Sprintf(", about %d%% short by then", -left)
	default:
		return ", just enough"
	}
}

func ago(d time.Duration) string {
	if d < time.Minute {
		return "just now"
	}
	return span(d) + " ago"
}

// span says about how long a time is, in its largest unit and the next.
func span(d time.Duration) string {
	minutes := int(d / time.Minute)
	switch {
	case minutes < 60:
		return fmt.Sprintf("%d min", minutes)
	case minutes < 24*60:
		return fmt.Sprintf("%d h %d min", minutes/60, minutes%60)
	default:
		return fmt.Sprintf("%d d %d h", minutes/(24*60), minutes/60%24)
	}
}
