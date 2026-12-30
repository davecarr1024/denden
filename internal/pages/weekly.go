package pages

import (
	"slices"
	"time"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/task"
)

// paceWeeks is how many weeks the pace shows, the one of the reading first.
const paceWeeks = 8

// tokenUse is what the model attempts of some requests read and wrote together.
type tokenUse struct {
	Sum int64
	// Requests is how many of them had a model attempt.
	Requests int
	// Missing says that an attempt's count is not known, so the sum is a least.
	Missing bool
}

// weekPace counts the changes of one week, from Monday to Sunday in UTC.
type weekPace struct {
	Monday, Sunday string
	Landed, Left   int
	// Incomplete says that a request that was not read in detail may have ended
	// in the week, so its changes may be missing from the counts.
	Incomplete bool
}

type weeklyPace struct {
	Weeks   []weekPace
	Undated int
	Tokens  tokenUse
}

func tokensOf(attempts []*taskv1.Attempt) tokenUse {
	used := tokenUse{}
	for _, a := range attempts {
		u := a.Usage
		// Only a model is paid, spends a plan, or is named.
		if u == nil && a.Quota == "" && a.ReservedMicrodollars == 0 && len(a.Models) == 0 {
			continue
		}
		used.Requests = 1
		sum := u.GetInputTokens() + u.GetOutputTokens()
		used.Sum += sum
		// A worker may report an empty usage for what it could not count, so
		// no count of zero is taken as measured.
		used.Missing = used.Missing || sum == 0
	}
	return used
}

// monday is the start of the week of a time, in UTC.
func monday(at time.Time) time.Time {
	day := at.UTC().Truncate(24 * time.Hour)
	return day.AddDate(0, 0, -(int(day.Weekday())+6)%7)
}

// paceBy counts the changes that improvedBy found. A change with no day of
// landing counts in the week its request ended, where that was read. The list
// itself has no such time: a request for a change ends after its last attempt.
func paceBy(made improvements, rows []changeRow, more bool, readAt time.Time) weeklyPace {
	pace := weeklyPace{}
	// The list is in the order of each request's latest transition. So unless
	// every ended request was read in detail, one that was not may have ended
	// as late as the earliest such transition among those that were.
	partial := more
	var since time.Time
	for _, row := range rows {
		if !row.measured {
			partial = partial || task.Final(row.Task.State)
			continue
		}
		if !row.changed.IsZero() && (since.IsZero() || row.changed.Before(since)) {
			since = row.changed
		}
		pace.Tokens.Sum += row.tokens.Sum
		pace.Tokens.Requests += row.tokens.Requests
		pace.Tokens.Missing = pace.Tokens.Missing || row.tokens.Missing
	}
	start := monday(readAt)
	for i := range paceWeeks {
		first := start.AddDate(0, 0, -7*i)
		pace.Weeks = append(pace.Weeks, weekPace{
			Monday: first.Format(time.DateOnly), Sunday: first.AddDate(0, 0, 6).Format(time.DateOnly),
			Incomplete: partial && (since.IsZero() || !first.After(since)),
		})
	}
	for _, day := range slices.Concat(made.Days, []improvedDay{{Changes: made.Undated}}) {
		for _, one := range day.Changes {
			at := one.at
			if at.IsZero() {
				at = one.ended
			}
			if at.IsZero() {
				pace.Undated++
				continue
			}
			week := monday(at).Format(time.DateOnly)
			for i := range pace.Weeks {
				switch {
				case pace.Weeks[i].Monday != week:
				case one.Landed:
					pace.Weeks[i].Landed++
				default:
					pace.Weeks[i].Left++
				}
			}
		}
	}
	return pace
}
