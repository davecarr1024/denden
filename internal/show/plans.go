package show

import (
	"fmt"
	"slices"
	"time"

	planv1 "github.com/davecarr1024/denden/gen/denden/plan/v1"
	"github.com/davecarr1024/denden/internal/plans/readingage"
)

// plans are the ones that Denden knows to draw on, each shown also before it has
// a reading.
var plans = []string{"claude-plan", "codex-plan"}

// PlanRow is one window of a plan, in words.
type PlanRow struct{ Plan, Window, Used, Stops, Resets, Read string }

// Plans describes the latest reading of each plan. Nothing is guessed: a plan
// that was never read is not known, and neither is a window since it reset.
func Plans(listed *planv1.ListReadingsResponse) []PlanRow {
	now := listed.GetReadAt().AsTime()
	read := map[string]*planv1.Reading{}
	names := slices.Clone(plans)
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
				} else {
					row.Used, row.Resets = "not known", "since it was read"
				}
			}
			rows = append(rows, row)
		}
	}
	return rows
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
