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
	"github.com/davecarr1024/denden/internal/build"
	"github.com/davecarr1024/denden/internal/task"
)

// latestFailures is after how many failed attempts in a row a worker is named.
const latestFailures = 3

// busyLine is a line of what runs now: the running steps of one request that the
// same words describe, the longest running first. Key keeps it open between
// readings, also when a step joins it or leaves it, and For is how long the
// longest runs.
type busyLine struct {
	Key, Title, For string
	Steps           []heldAttempt
}

// heldAttempt is a running attempt of a line. Where says which repair round and
// how deep its task is, as far as the name of the task tells.
type heldAttempt struct {
	run
	For, Where string
}

// whereStep reads from the name of a task how far below its request it is, and
// in which repair round: a repair is a step named round. It is "" for the
// request itself.
func whereStep(id string) string {
	steps := strings.Split(id, "/")[1:]
	if len(steps) == 0 {
		return ""
	}
	rounds := 0
	for _, step := range steps {
		if step == "round" {
			rounds++
		}
	}
	where := fmt.Sprintf("depth %d", len(steps))
	if rounds > 0 {
		where = fmt.Sprintf("repair round %d, %s", rounds, where)
	}
	return where
}

// latestBuild is the commit of the latest attempt that records one, or "". The
// latest comes first.
func latestBuild(runs []run) string {
	for _, r := range runs {
		if r.Build != "" && r.Build != build.Unknown {
			return r.Build
		}
	}
	return ""
}

// failingWorker is one whose latest attempts all failed, and why the last did.
type failingWorker struct{ Name, Why string }

// executionSummary is what the page says before its tables.
type executionSummary struct {
	Busy []busyLine
	// Idle counts the other workers whose latest attempt was made by the version
	// of Denden that made the latest attempts. It is 0 if no commit is recorded.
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
// the table, the latest first, and the workers are who made them.
func summarize(table taskTable, runs []run, workers []*worker, readAt time.Time, reader bool) executionSummary {
	s := executionSummary{Reader: reader}
	titles := map[string]string{}
	for _, r := range table.Requests {
		titles[r.ID] = r.name()
	}
	from := readAt.Add(-nowSince)
	if table.More && len(table.Requests) > 0 {
		// An older request was left out. It last changed before the oldest one
		// that was read did. That one may have changed after every time that is
		// read here, in another way, so even from then on an attempt may be
		// missing. The page says that its numbers are at least these.
		if reach := latestSeen(table.Requests[len(table.Requests)-1]); reach.After(from) {
			from, s.Since = reach, timestamppb.New(reach)
		}
	}
	for _, r := range runs {
		if r.EndedAt == nil || r.EndedAt.AsTime().Before(from) {
			continue
		}
		s.Ended++
		switch {
		case r.State == taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED || r.State == taskv1.AttemptState_ATTEMPT_STATE_HANDED_OFF:
			s.Gave++
		case r.State == taskv1.AttemptState_ATTEMPT_STATE_CANCELLED:
			s.Cancelled++
		case didFail(r) && task.Final(r.Task.State) && r.Number == r.Task.Attempts[len(r.Task.Attempts)-1].Number:
			s.Failed++
		default: // It was put off, or its task goes on or was tried again.
			s.Again++
		}
	}
	current := latestBuild(runs)
	lines := map[string]int{} // The place of each line in Busy, by its key.
	for _, w := range workers {
		for _, r := range w.Now {
			root := task.Root(r.Task.Id)
			key := fmt.Sprintf("now %s %s", root, r.Task.Name)
			i, ok := lines[key]
			if !ok {
				i = len(s.Busy)
				lines[key] = i
				s.Busy = append(s.Busy, busyLine{Key: key, Title: titles[root]})
			}
			s.Busy[i].Steps = append(s.Busy[i].Steps, heldAttempt{
				run: r, For: soFar(readAt.Sub(r.StartedAt.AsTime())), Where: whereStep(r.Task.Id),
			})
		}
		// To a reader all workers have one name, so none is told from another.
		if reader {
			continue
		}
		if len(w.Now) == 0 && current != "" && w.Made[0].Build == current {
			s.Idle++
		}
		if failedLately(w.Made, from) {
			s.Failing = append(s.Failing, failingWorker{Name: w.Name, Why: cmp.Or(beginning(w.Made[0].Explanation), "no reason was recorded")})
		}
	}
	for i := range s.Busy {
		line := &s.Busy[i]
		slices.SortStableFunc(line.Steps, func(a, b heldAttempt) int { return a.StartedAt.AsTime().Compare(b.StartedAt.AsTime()) })
		line.For = line.Steps[0].For
	}
	return s
}

// didFail says whether an attempt broke, or its worker went silent.
func didFail(r run) bool {
	return r.State == taskv1.AttemptState_ATTEMPT_STATE_FAILED || r.State == taskv1.AttemptState_ATTEMPT_STATE_EXPIRED
}

// failedLately says whether the latest attempts of a worker all failed, and the
// last of them to end did so from this time on. The latest comes first.
func failedLately(made []run, from time.Time) bool {
	if len(made) < latestFailures {
		return false
	}
	lately := false
	for _, r := range made[:latestFailures] {
		if !didFail(r) {
			return false
		}
		lately = lately || r.EndedAt != nil && !r.EndedAt.AsTime().Before(from)
	}
	return lately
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
