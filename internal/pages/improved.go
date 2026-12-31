package pages

import (
	"cmp"
	"slices"
	"strings"
	"time"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/project"
	"github.com/davecarr1024/denden/internal/publish"
)

type improvement struct {
	ID, Result string
	// Landed says that Denden landed it. Otherwise it was left to a person, and
	// Den does not record whether the person did.
	Landed bool
	at     time.Time
	// ended is when its request ended, if that was read.
	ended time.Time
}

type improvedDay struct {
	Day     string
	Changes []improvement
}

type improvements struct {
	Days    []improvedDay
	Undated []improvement
	// Older says that there are more requests than the page read.
	Older bool
}

// Count is how many changes are listed.
func (i improvements) Count() int {
	n := len(i.Undated)
	for _, day := range i.Days {
		n += len(day.Changes)
	}
	return n
}

// improvedBy uses only what was already read for the list of changes.
func improvedBy(rows []changeRow) improvements {
	var found []*improvement
	pulls := map[int32]*improvement{}
	for _, row := range rows {
		n := row.Pull.GetNumber()
		if n <= 0 || !strings.EqualFold(row.repository, project.Repository) {
			continue
		}
		one := improvement{ID: row.Task.Id, Result: cmp.Or(row.title, row.Asked), Landed: row.Landed != "", at: row.landedAt, ended: row.ended}
		first := pulls[n]
		if first == nil {
			pulls[n], found = &one, append(found, &one)
			continue
		}
		// The end counts only of a request with the outcome that is counted.
		if one.Landed != first.Landed {
			if one.Landed {
				*first = one
			}
			continue
		}
		ended := first.ended
		if ended.IsZero() || !one.ended.IsZero() && one.ended.Before(ended) {
			ended = one.ended
		}
		if !one.at.IsZero() && (first.at.IsZero() || one.at.Before(first.at)) {
			*first = one
		}
		first.ended = ended
	}
	slices.SortStableFunc(found, func(a, b *improvement) int { return b.at.Compare(a.at) })
	made := improvements{}
	for _, one := range found {
		if one.at.IsZero() {
			made.Undated = append(made.Undated, *one)
			continue
		}
		day := one.at.UTC().Format(time.DateOnly)
		if n := len(made.Days); n == 0 || made.Days[n-1].Day != day {
			made.Days = append(made.Days, improvedDay{Day: day})
		}
		last := &made.Days[len(made.Days)-1]
		last.Changes = append(last.Changes, *one)
	}
	return made
}

func landingOf(developed *changev1.Developed, tasks []*taskv1.Task, history []*taskv1.Transition) (title string, at time.Time) {
	commit := developed.GetLanding().GetCommit()
	for _, t := range tasks {
		in := &changev1.LandChangeRequest{}
		if t.Contract != publish.LandChange.Name || cmp.Or(t.CompleteInput, t.Input).UnmarshalTo(in) != nil ||
			in.PullRequest.GetNumber() <= 0 || in.PullRequest.GetNumber() != developed.GetPullRequest().GetNumber() {
			continue
		}
		var when time.Time
		if commit != "" {
			out := &changev1.Landing{}
			if t.State != taskv1.State_STATE_SUCCEEDED || t.Outcome.GetValue().UnmarshalTo(out) != nil || out.Commit != commit {
				continue
			}
			for _, change := range history {
				if change.Task == t.Id && change.To == taskv1.State_STATE_SUCCEEDED && change.At.IsValid() && (when.IsZero() || change.At.AsTime().Before(when)) {
					when = change.At.AsTime()
				}
			}
			if !at.IsZero() && (when.IsZero() || !when.Before(at)) {
				continue
			}
		}
		at = when
		title, _, _ = strings.Cut(strings.TrimSpace(in.Patch.GetTitle()), "\n")
		if runes := []rune(title); len(runes) > askedRunes {
			title = string(runes[:askedRunes]) + "…"
		}
	}
	return title, at
}
