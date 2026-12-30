package pages

import (
	"fmt"
	"time"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
)

// weekly is one week, from Monday to Sunday in UTC, as the page of changes sums
// it up.
type weekly struct {
	Monday, Sunday      string
	Current, Incomplete bool
	Count, Average      string
	Finishes            []finish
}

type finish struct{ ID, Result, Tokens string }

// weeksOf sums up each week from that of the oldest dated finish to that of the
// reading, the newest first. More says that older requests were not read.
func weeksOf(made improvements, readAt time.Time, more bool) []weekly {
	var dated []improvement
	for _, day := range made.Days {
		dated = append(dated, day.Changes...)
	}
	current := mondayOf(readAt)
	oldest := current
	for _, one := range dated {
		if monday := mondayOf(one.at); monday.Before(oldest) {
			oldest = monday
		}
	}
	var weeks []weekly
	for monday := current; !monday.Before(oldest); monday = monday.AddDate(0, 0, -7) {
		end := monday.AddDate(0, 0, 7)
		w := weekly{
			Monday: monday.Format(time.DateOnly), Sunday: end.AddDate(0, 0, -1).Format(time.DateOnly),
			Current: monday.Equal(current),
		}
		var total, known int64
		for _, one := range dated {
			if !mondayOf(one.at).Equal(monday) {
				continue
			}
			said := "tokens not known"
			if tokens, ok := tokensOf(one); ok {
				total, known = total+tokens, known+1
				said = fmt.Sprintf("%d tokens", tokens)
			}
			w.Finishes = append(w.Finishes, finish{one.ID, one.Result, said})
		}
		// A change without a day may belong to any week from its submission to
		// the latest time at which it can have landed, if there is one.
		unknown := 0
		for _, one := range made.Undated {
			if one.submitted.Before(end) && (one.bound.IsZero() || !one.bound.Before(monday)) {
				unknown++
			}
		}
		n := int64(len(w.Finishes))
		w.Incomplete = more || unknown > 0
		switch {
		case w.Incomplete:
			w.Count = fmt.Sprintf("Finished: %d confirmed. Solo: %d confirmed, %d unknown.", n, n, unknown)
			if more {
				w.Count += " Older requests were not read, so more may be unknown."
			}
		case n == 0:
			w.Count = "Finished: 0. No solo share."
		default:
			w.Count = fmt.Sprintf("Finished: %d. Solo: %d of %d (100%%).", n, n, n)
		}
		switch {
		case n == 0:
			w.Average = "No token average: no confirmed finish."
		case !w.Current && !w.Incomplete && known == n:
			w.Average = fmt.Sprintf("Average: %d tokens per finish (finishes: %d).", (total+n/2)/n, n)
		default:
			w.Average = fmt.Sprintf("No whole-week token average. Tokens are known for %d of %d confirmed finishes.", known, n)
		}
		weeks = append(weeks, w)
	}
	return weeks
}

func mondayOf(at time.Time) time.Time {
	year, month, day := at.UTC().Date()
	since := (int(at.UTC().Weekday()) + 6) % 7
	return time.Date(year, month, day-since, 0, 0, 0, 0, time.UTC)
}

// tokensOf adds up the input and output of the attempts of a change, whose
// cached and reasoning parts are within them. It reports false if that is not
// known: a tree was not read, a report is missing, or no model is recorded.
func tokensOf(one improvement) (int64, bool) {
	if one.unread {
		return 0, false
	}
	var sum int64
	reported := false
	for _, a := range one.attempts {
		u := a.Usage
		switch {
		case u == nil && askedModel(a):
			return 0, false
		case u == nil:
		case u.InputTokens+u.OutputTokens == 0 && u.Microdollars > 0:
			// A model was paid, and did not say how much it read.
			return 0, false
		default:
			sum, reported = sum+u.InputTokens+u.OutputTokens, true
		}
	}
	return sum, reported
}

// askedModel says whether an attempt was one at which a model could be asked.
// What its contract permits does not tell: coordinating steps may spend, and
// ask no model.
func askedModel(a *taskv1.Attempt) bool {
	return a.Quota != "" || a.ReservedMicrodollars > 0 || len(a.Models) > 0
}
