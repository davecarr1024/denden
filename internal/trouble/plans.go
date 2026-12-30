package trouble

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	planv1 "github.com/davecarr1024/denden/gen/denden/plan/v1"
	"github.com/davecarr1024/denden/internal/plans"
)

const (
	// short starts the key of a window of a plan that will not last until its reset.
	short = "short|"
	// over is by how many percent a window may be expected to run out before its
	// reset. Using a plan up just as it resets is the aim.
	over = 10
	// longestWindow is how long such a case is remembered, so that one that comes
	// and goes is told once in its window.
	longestWindow = 7 * 24 * time.Hour
)

// runningOut is a case of a window that will not last until its reset.
type runningOut struct {
	Case
	used, stop int32
	resets     time.Time
}

// shortfalls returns the windows that will not last, by the readings of a time.
func shortfalls(ctx context.Context, tx pgx.Tx, now time.Time) ([]runningOut, error) {
	readings, err := plans.Recent(ctx, tx, now)
	if err != nil {
		return nil, err
	}
	var found []runningOut
	for _, r := range readings {
		for _, w := range r.Windows {
			// A window that has reset has all of its allowance left.
			left, known := plans.AtReset(w, r.StopPercent, r.ReadAt.AsTime(), now)
			if !known || left >= -over {
				continue
			}
			// A provider may move the reset by a moment from one reading to the next.
			resets := w.ResetsAt.AsTime().Round(time.Minute).UTC()
			found = append(found, runningOut{Case: Case{Key: fmt.Sprintf("%s%s|%s|%d", short, r.Plan, w.Name, resets.Unix()),
				Title: runsOut(r.Plan, w),
				// Five hours are over before anybody could do anything about them.
				Phone: strings.HasSuffix(w.Name, "weekly")}, used: w.UsedPercent, stop: r.StopPercent, resets: resets})
		}
	}
	return found, nil
}

// runsOut is the title of such a case. The last word of the window's name is its length.
func runsOut(plan string, w *planv1.Window) string {
	switch plan {
	case "claude-plan":
		plan = "Claude"
	case "codex-plan":
		plan = "Codex"
	}
	words := strings.Fields(w.Name)
	length, of := words[len(words)-1], strings.Join(words[:len(words)-1], " ")
	if of != "" {
		of += " "
	}
	if length == "weekly" {
		return fmt.Sprintf("%s's %sweek runs out before it resets", plan, of)
	}
	return fmt.Sprintf("%s's %s5 hours run out before they reset", plan, of)
}

// aboutShort says how full the window of a case was at the last look.
func (s *Service) aboutShort(ctx context.Context, c row) (subject, error) {
	about := subject{happened: c.Title + "."}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var now time.Time
		unread := tx.QueryRow(ctx, "SELECT at FROM trouble_looks").Scan(&now)
		found, err := shortfalls(ctx, tx, now)
		for _, f := range found {
			if f.Key == c.Key {
				about.happened = fmt.Sprintf("%d%% is used of the %d%% where Den stops, and it resets on %s.",
					f.used, f.stop, f.resets.Format("Monday 2 January at 15:04 UTC"))
			}
		}
		return errors.Join(unread, err)
	})
	return about, err
}
