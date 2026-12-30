package pages

import (
	"cmp"
	"regexp"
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
	whoUnknown = "who did it: unknown"
	whoHelped  = "Denden with help"
)

type improvement struct {
	ID, Result, Who string
	at              time.Time
}

type improvedDay struct {
	Day     string
	Changes []improvement
}

type improvements struct {
	Days          []improvedDay
	Undated       []improvement
	RoadmapUnread bool
}

// improvedBy uses only evidence already read for the changes and goals.
func improvedBy(rows []changeRow, byHand map[string]int32) improvements {
	// A hand landing may have only a PR number. Resolve it to the same
	// head as another confirmed record before grouping, in either row order.
	heads := map[int32]string{}
	for _, row := range rows {
		n := row.Pull.GetNumber()
		commit := cmp.Or(row.developed.GetLanding().GetCommit(), row.Pull.GetHead().GetRepository().GetCommit())
		if n > 0 && commit != "" && strings.EqualFold(row.repository, project.Repository) && (row.Landed != "" || byHand[row.Task.Id] == n) {
			heads[n] = commit
		}
	}
	var found []*improvement
	landed := map[string]*improvement{}
	for _, row := range rows {
		n := row.Pull.GetNumber()
		helped := n > 0 && byHand[row.Task.Id] == n
		if !strings.EqualFold(row.repository, project.Repository) || row.Landed == "" && !helped {
			continue
		}
		one := improvement{ID: row.Task.Id, Result: row.title, Who: whoUnknown, at: row.landedAt}
		if one.Result == "" && row.Landed != "" {
			one.Result = "Landed as " + row.Landed
		}
		pr := "#" + strconv.Itoa(int(n))
		if one.Result == "" {
			one.Result = "Pull request " + pr + " landed"
		}
		if helped {
			one.Who = whoHelped
		}
		key := cmp.Or(heads[n], row.developed.GetLanding().GetCommit(), pr)
		first := landed[key]
		if first == nil {
			landed[key], found = &one, append(found, &one)
			continue
		}
		if first.Who == whoHelped {
			one.Who = whoHelped
		}
		if !one.at.IsZero() && (first.at.IsZero() || one.at.Before(first.at)) {
			*first = one
		}
		first.Who = one.Who
	}
	slices.SortStableFunc(found, func(a, b *improvement) int { return b.at.Compare(a.at) })
	made := improvements{RoadmapUnread: byHand == nil}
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

// Match completed steps in the records, not prose about a possible landing.
var handLandingStep = regexp.MustCompile(`^(Review and landing|Landing)(, merged with (others|#[0-9]+)|, because (publishing|the desk that takes requests|the writer's own code) is closed(, merged with #[0-9]+)?|\. The first that both providers reviewed before it opened)?$`)

func landedByHand(lines []string) map[string]int32 {
	landed := map[string]int32{}
	section, _ := roadmapSection(lines, "Moving Development Onto Denden", false)
	fenced := false
	for i, line := range section {
		if fences(line) {
			fenced = !fenced
		}
		if fenced || strings.TrimSpace(line) != "| Asked for | Task | Pull request | Rounds | Steps by hand after the request |" {
			continue
		}
		rows, _ := tableAt(section, i)
		for _, row := range rows[1:] {
			if len(row) != 5 || !strings.HasPrefix(row[2], "#") || !handLandingStep.MatchString(row[4]) {
				continue
			}
			number, err := strconv.ParseInt(row[2][1:], 10, 32)
			if err == nil && number > 0 {
				landed[strings.Trim(row[1], "`")] = int32(number)
			}
		}
		break
	}
	return landed
}
