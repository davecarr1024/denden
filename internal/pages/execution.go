package pages

// The page Execution begins with who works on what, and what ended lately, from
// the same reading as its tables.

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/task"
)

// latestFailures is after how many failed attempts in a row a worker is named.
const latestFailures = 3

// heldAttempt is an attempt that runs, with the title of its request.
type heldAttempt struct {
	run
	Title, For string
}

// busyWorker is a line of what runs now. Key keeps it open between readings.
type busyWorker struct {
	Key, Name string
	Held      []heldAttempt
}

// failingWorker is one whose latest attempts all failed, and why the last did.
type failingWorker struct{ Name, Why string }

// executionSummary is what the page says before its tables.
type executionSummary struct {
	Busy []*busyWorker
	// Idle counts the other workers that made an attempt.
	Idle int
	// Reader says that the names of workers are kept back, so that attempts
	// cannot be put together by who made them.
	Reader bool
	// Since is set if the reading does not reach back a whole day.
	Since                                 *timestamppb.Timestamp
	Ended, Gave, Again, Failed, Cancelled int
	Failing                               []failingWorker
}

// summarize says who works on what, and what ended lately. The runs are those of
// the table, the latest first.
func summarize(table taskTable, runs []run, readAt time.Time, reader bool) executionSummary {
	s := executionSummary{Reader: reader}
	titles := map[string]string{}
	for _, r := range table.Requests {
		titles[r.ID] = r.name()
	}
	from := readAt.Add(-nowSince)
	if table.More && len(table.Requests) > 0 {
		// An older request was left out. It last changed before the oldest one
		// that was read did, so from then on no attempt is missing.
		if reach := latestSeen(table.Requests[len(table.Requests)-1]); reach.After(from) {
			from, s.Since = reach, timestamppb.New(reach)
		}
	}
	busy := map[string]*busyWorker{}
	made, broke := map[string]int{}, map[string]int{}
	why := map[string]string{}
	for _, r := range runs {
		failed := r.State == taskv1.AttemptState_ATTEMPT_STATE_FAILED || r.State == taskv1.AttemptState_ATTEMPT_STATE_EXPIRED
		if made[r.Worker] == 0 {
			why[r.Worker] = cmp.Or(beginning(r.Explanation), "no reason was recorded")
		}
		if made[r.Worker]++; failed && made[r.Worker] <= latestFailures {
			broke[r.Worker]++
		}
		if r.Look == "lit" {
			key := "now " + r.Worker
			if reader {
				key = fmt.Sprintf("now %s %d", r.Task.Id, r.Number)
			}
			w := busy[key]
			if w == nil {
				w = &busyWorker{Key: key, Name: r.Worker}
				busy[key] = w
				s.Busy = append(s.Busy, w)
			}
			w.Held = append(w.Held, heldAttempt{
				run: r, Title: titles[task.Root(r.Task.Id)], For: soFar(readAt.Sub(r.StartedAt.AsTime())),
			})
		}
		if r.EndedAt == nil || r.EndedAt.AsTime().Before(from) {
			continue
		}
		s.Ended++
		switch {
		case r.State == taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED || r.State == taskv1.AttemptState_ATTEMPT_STATE_HANDED_OFF:
			s.Gave++
		case r.State == taskv1.AttemptState_ATTEMPT_STATE_CANCELLED:
			s.Cancelled++
		case failed && task.Final(r.Task.State) && r.Number == r.Task.Attempts[len(r.Task.Attempts)-1].Number:
			s.Failed++
		default: // It was put off, or its task goes on or was tried again.
			s.Again++
		}
	}
	slices.SortStableFunc(s.Busy, func(a, b *busyWorker) int { return strings.Compare(a.Name, b.Name) })
	if reader {
		return s
	}
	s.Idle = len(made) - len(s.Busy)
	for name, failures := range broke {
		if failures == latestFailures {
			s.Failing = append(s.Failing, failingWorker{Name: name, Why: why[name]})
		}
	}
	slices.SortFunc(s.Failing, func(a, b failingWorker) int { return strings.Compare(a.Name, b.Name) })
	return s
}

// latestSeen is the latest time at which the reading shows that something
// happened in a request.
func latestSeen(r request) time.Time {
	var latest time.Time
	see := func(at *timestamppb.Timestamp) {
		if at != nil && at.AsTime().After(latest) {
			latest = at.AsTime()
		}
	}
	for _, n := range r.All {
		see(n.SubmittedAt)
		for _, a := range n.Attempts {
			see(a.StartedAt)
			see(a.EndedAt)
		}
	}
	return latest
}
