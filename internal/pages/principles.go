package pages

// Below what says how close Denden is to developing itself, the page Bootstrap
// says how it stands on the five principles of operation. A number is counted
// from records. A model gives none: its judgment is read from one section of one
// project document, and stands apart.

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
)

const (
	judgmentPath    = "docs/design-reviews.md"
	judgmentSection = "Judgment Of The Principles"
	// enoughAttempts is how many attempts it takes to say how long work waited.
	enoughAttempts = 5
)

var (
	italicLine = regexp.MustCompile(`^\*([^*\s][^*]*)\*\s*$`)
	yearIn     = regexp.MustCompile(`\b[0-9]{4}\b`)
)

// principles is the five of docs/design-reviews.md, in the order of its table.
var principles = []principleLine{
	{Name: "Observability", Means: "Of what went wrong, how much Den noticed first.",
		Counted: "Of the things that went wrong, how many Den noticed before a person or a session did. It takes a record of each fault, with who noticed it first."},
	{Name: "Controllability", Means: "How many interventions Den could do.",
		Counted: "Of the interventions, how many could be done in Den, and how many needed a terminal or a session. It takes a record of each intervention, with the way that it took."},
	{Name: "Graceful degradation", Means: "How well work goes on in trouble.",
		Counted: "For how much of the time during releases, full plans and outages the pages could be read and other work went on. It takes a record of when each began and ended, and of whether pages answered."},
	{Name: "Scalability", Means: "How long work waited for a worker or a plan, against how long it ran.",
		Counted: "Over each attempt that drew on a plan and began in the last 7 days, the medians of the time since its task last became ready and of the time that it ran. One that still runs counts with the time until this reading. A wait for a plan or a budget after the task became ready counts too. An attempt that went on after a pause or a retry is left out, since the record does not say when the pause ended. Only the requests that this page reads are counted."},
	{Name: "Replication", Means: "What a restore takes and loses.",
		Counted: "How long the last real drill of a restore took, and how much would have been lost. It takes a record of each drill, with its times."},
}

type principleLine struct {
	Name, Means, Counted string
	// Judgment is what a model said of it, or empty without one.
	Judgment string
	// Scale is the count of the one principle that can be counted.
	Scale *scaleCount
}

type principlesPart struct {
	// Problem says why no judgment is shown.
	Problem string
	// By is the date of the judgment and who made it.
	By    string
	Lines []principleLine
}

// scaleCount is how long attempts waited for a worker, and how long they ran.
type scaleCount struct {
	Attempts int
	// Waited and Ran are the medians, or empty with too few attempts.
	Waited, Ran string
	// Paused is how many attempts were left out, as they went on after a pause
	// or a retry.
	Paused int
	// Part says that not all requests of the days were read.
	Part bool
}

// principlesOf makes the five lines. It reads no task: it counts what the page
// has read before.
func (p pages) principlesOf(ctx context.Context, read *onceReader, listed *taskv1.ListResponse) principlesPart {
	part := principlesPart{Lines: slices.Clone(principles)}
	count := read.scalability(listed)
	var judgments map[string]string
	document := p.document(ctx, judgmentPath)
	if part.Problem = document.Problem; part.Problem == "" {
		var ok bool
		if part.By, judgments, ok = judgmentsOf(document.Text); !ok {
			part.Problem = "The section “" + judgmentSection + "” of " + judgmentPath + " is missing or in another form, so no judgment is shown."
		}
	}
	for i := range part.Lines {
		line := &part.Lines[i]
		line.Judgment = judgments[line.Name]
		if line.Name == "Scalability" {
			line.Scale = &count
		}
	}
	return part
}

// judgmentsOf reads the line in italics with the date, and below it the list
// that has an entry for each principle. It reports false for any other form.
func judgmentsOf(text string) (string, map[string]string, bool) {
	lines, _ := sectionOf(strings.Split(text, "\n"), judgmentSection, true)
	start := slices.IndexFunc(lines, italicLine.MatchString)
	if start < 0 {
		return "", nil, false
	}
	by := plain(italicLine.FindStringSubmatch(lines[start])[1])
	entries, listed := titledList(lines[start+1:])
	of := map[string]string{}
	for _, entry := range entries {
		for _, principle := range principles {
			if strings.EqualFold(strings.TrimSuffix(entry.Title, ":"), principle.Name) && entry.Rest != "" {
				of[principle.Name] = entry.Rest
			}
		}
	}
	if !listed || !yearIn.MatchString(by) || len(of) != len(principles) {
		return "", nil, false
	}
	return by, of, true
}

// scalability counts the attempts of the requests whose tree and history were
// read. Those of the list changed last first, so behind one that last changed
// before the days, none has an attempt in them.
func (o *onceReader) scalability(listed *taskv1.ListResponse) scaleCount {
	from := listed.ReadAt.AsTime().Add(-helpWeek * helpDay)
	count := scaleCount{}
	var waited, ran []time.Duration
	more := len(listed.Tasks) > tableRows
	for _, root := range listed.Tasks[:min(len(listed.Tasks), tableRows)] {
		// Only an attempt can submit a child.
		if len(root.Attempts) == 0 {
			continue
		}
		history, hasHistory := o.histories[root.Id]
		hasHistory = hasHistory && history.err == nil
		if hasHistory && len(history.changes) > 0 && !slices.ContainsFunc(history.changes, func(c *taskv1.Transition) bool {
			return !c.At.AsTime().Before(from)
		}) {
			more = false
			break
		}
		tree, hasTree := o.trees[root.Id]
		if !hasHistory || !hasTree || tree.err != nil {
			count.Part = true
			continue
		}
		for _, t := range tree.listed.Tasks {
			for _, attempt := range t.Attempts {
				started := attempt.StartedAt.AsTime()
				if attempt.Quota == "" || started.Before(from) {
					continue
				}
				ready := readyBefore(history.changes, t.Id, started)
				switch {
				case ready == nil:
					count.Part = true
				case ready.From == taskv1.State_STATE_RUNNING:
					count.Paused++
				default:
					end := tree.listed.ReadAt.AsTime()
					if attempt.EndedAt != nil {
						end = attempt.EndedAt.AsTime()
					}
					waited = append(waited, started.Sub(ready.At.AsTime()))
					ran = append(ran, max(end.Sub(started), 0))
				}
			}
		}
	}
	count.Part = count.Part || more
	count.Attempts = len(waited)
	if count.Attempts >= enoughAttempts {
		count.Waited, count.Ran = median(waited), median(ran)
	}
	return count
}

// readyBefore returns the transition by which a task last became ready before a
// time, or nil if the history has none.
func readyBefore(history []*taskv1.Transition, id string, at time.Time) *taskv1.Transition {
	var found *taskv1.Transition
	for _, c := range history {
		if c.Task != id || c.To != taskv1.State_STATE_READY || c.At.AsTime().After(at) {
			continue
		}
		if found == nil || !c.At.AsTime().Before(found.At.AsTime()) {
			found = c
		}
	}
	return found
}

// median says the middle of some durations, of which there is at least one.
func median(all []time.Duration) string {
	start := time.Unix(0, 0)
	return span(timestamppb.New(start), timestamppb.New(start.Add(middleOf(all))))
}

// middleOf is the median of some durations, of which there is at least one. It
// sorts them.
func middleOf(all []time.Duration) time.Duration {
	slices.Sort(all)
	return (all[(len(all)-1)/2] + all[len(all)/2]) / 2
}
