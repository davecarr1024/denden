package pages

// Below the goals, the page of changes says what was confirmed on main, by day,
// and who did it, as far as a record says. It makes no call of its own: it uses
// the list of requests, the trees and histories that were read to measure the
// last ended ones, and the roadmap that was read for the goals.

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/project"
	"github.com/davecarr1024/denden/internal/publish"
)

const (
	// whoUnknown is said unless a record says who did the work. Den records
	// neither who chose a request nor that nobody helped with it.
	whoUnknown = "who did it: unknown"
	whoHelped  = "Denden with help"
)

// improvement is a change that is confirmed on main.
type improvement struct {
	// ID is that of the request, whose page is the record of the change.
	ID, Result, Who string
	// at is when the landing was recorded. It is zero if that was not read.
	at time.Time
}

// improvedDay holds what landed on one day in UTC.
type improvedDay struct {
	Day     string
	Changes []improvement
}

type improvements struct {
	Days    []improvedDay
	Undated []improvement
}

// improvedBy lists the changes of this project that are confirmed on main, each
// once. The pull requests in byHand are those that the roadmap records as
// landed by hand, under the task that asked for them.
func improvedBy(rows []changeRow, byHand map[string]int32) improvements {
	var found []*improvement
	landed := map[string]*improvement{}
	for _, row := range rows {
		asked := &changev1.DevelopChangeRequest{}
		if cmp.Or(row.Task.CompleteInput, row.Task.Input).UnmarshalTo(asked) != nil ||
			!strings.EqualFold(asked.Request.GetRepository().GetName(), project.Repository) {
			continue
		}
		pull := row.developed.GetPullRequest()
		commit := row.developed.GetLanding().GetCommit()
		number, recorded := byHand[row.Task.Id]
		helped := recorded && number == pull.GetNumber()
		if commit == "" && !helped { // An open pull request is not on main.
			continue
		}
		one := improvement{ID: row.Task.Id, Result: row.title, Who: whoUnknown, at: row.landedAt}
		if one.Result == "" && commit != "" {
			one.Result = "Landed as " + row.Landed
		}
		if one.Result == "" {
			one.Result = "Pull request #" + strconv.Itoa(int(number)) + " landed"
		}
		if helped {
			one.Who = whoHelped
		}
		// What was landed is the head of the pull request, however it got there.
		key := cmp.Or(commit, pull.GetHead().GetRepository().GetCommit(), "#"+strconv.Itoa(int(number)))
		first := landed[key]
		if first == nil {
			landed[key], found = &one, append(found, &one)
			continue
		}
		if first.Who == whoHelped {
			one.Who = whoHelped
		}
		// The earliest recorded time is that of the landing.
		if !one.at.IsZero() && (first.at.IsZero() || one.at.Before(first.at)) {
			*first = one
		}
		first.Who = one.Who
	}
	// The newest first, and those without a time last.
	slices.SortStableFunc(found, func(a, b *improvement) int { return b.at.Compare(a.at) })
	var made improvements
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

// landingOf finds, in the tree of a request, the title under which its pull
// request was asked to land, and when a landing of its commit was recorded.
func landingOf(developed *changev1.Developed, tasks []*taskv1.Task, history []*taskv1.Transition) (title string, at time.Time) {
	for _, t := range tasks {
		in := &changev1.LandChangeRequest{}
		if t.Contract != publish.LandChange.Name || cmp.Or(t.CompleteInput, t.Input).UnmarshalTo(in) != nil ||
			in.PullRequest.GetNumber() != developed.GetPullRequest().GetNumber() {
			continue
		}
		title, _, _ = strings.Cut(strings.TrimSpace(in.Patch.GetTitle()), "\n")
		if runes := []rune(title); len(runes) > askedRunes {
			title = string(runes[:askedRunes]) + "…"
		}
		out := &changev1.Landing{}
		if t.Outcome.GetValue().UnmarshalTo(out) != nil || out.Commit == "" || out.Commit != developed.GetLanding().GetCommit() {
			continue
		}
		for _, change := range history {
			if change.Task == t.Id && change.To == taskv1.State_STATE_SUCCEEDED && (at.IsZero() || change.At.AsTime().Before(at)) {
				at = change.At.AsTime()
			}
		}
	}
	return title, at
}

// landedByHand reads the roadmap's table of requests for those whose change
// somebody else than Denden landed. It returns the number of each pull request.
func landedByHand(lines []string) map[string]int32 {
	landed := map[string]int32{}
	for i, line := range lines {
		if !strings.HasPrefix(strings.TrimSpace(line), "|") || !strings.Contains(line, "| Steps by hand after the request |") {
			continue
		}
		rows, _ := tableAt(lines, i)
		for _, row := range rows[1:] {
			if len(row) != 5 {
				continue
			}
			number, err := strconv.ParseInt(strings.TrimPrefix(row[2], "#"), 10, 32)
			if err == nil && (strings.HasPrefix(row[4], "Landing") || strings.HasPrefix(row[4], "Review and landing")) {
				landed[strings.Trim(row[1], "`")] = int32(number)
			}
		}
	}
	return landed
}
