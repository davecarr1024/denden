package pages

import (
	"cmp"
	"maps"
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
	// submitted is when the first of its requests was. Bound is the latest time
	// at which Denden can have landed it, or zero if there is none.
	submitted, bound time.Time
	// attempts are those of all its requests, each once. Unread says that a tree
	// of one of them was not read.
	attempts map[string]*taskv1.Attempt
	unread   bool
}

type improvedDay struct {
	Day     string
	Changes []improvement
}

type improvements struct {
	Days    []improvedDay
	Undated []improvement
}

// improvedBy uses only what was already read for the list of changes.
func improvedBy(rows []changeRow) improvements {
	var found []*improvement
	pulls := map[int32]*improvement{}
	// The rows are in the order in which they changed last, so one that was not
	// measured ended no later than any that was.
	var oldest time.Time
	for _, row := range rows {
		if !row.ended.IsZero() && (oldest.IsZero() || row.ended.Before(oldest)) {
			oldest = row.ended
		}
	}
	for _, row := range rows {
		n := row.Pull.GetNumber()
		if n <= 0 || !strings.EqualFold(row.repository, project.Repository) {
			continue
		}
		one := improvement{ID: row.Task.Id, Result: cmp.Or(row.title, row.Asked), Landed: row.Landed != "", at: row.landedAt}
		one.submitted, one.unread = row.Task.GetSubmittedAt().AsTime(), !row.measured
		one.attempts = map[string]*taskv1.Attempt{}
		maps.Copy(one.attempts, row.attempts)
		if one.Landed {
			one.bound = oldest
			if row.measured {
				one.bound = row.ended
			}
		}
		first := pulls[n]
		if first == nil {
			pulls[n], found = &one, append(found, &one)
			continue
		}
		maps.Copy(one.attempts, first.attempts)
		one.unread = one.unread || first.unread
		if first.submitted.Before(one.submitted) {
			one.submitted = first.submitted
		}
		if one.Landed && !first.Landed || !one.at.IsZero() && (first.at.IsZero() || one.at.Before(first.at)) {
			*first = one
		} else {
			first.attempts, first.unread, first.submitted = one.attempts, one.unread, one.submitted
		}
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
