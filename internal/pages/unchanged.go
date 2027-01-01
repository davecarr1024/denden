package pages

// unchanged.html says which requests of the last days ended without a change.

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	changev1 "github.com/davecarr1024/denden/gen/denden/change/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/develop"
	"github.com/davecarr1024/denden/internal/task"
)

// cameWithout says whether the root of an ended request shows that it ended
// without a change, and whether it says at all what came of it.
func cameWithout(root *taskv1.Task) (without, known bool) {
	if root.State != taskv1.State_STATE_SUCCEEDED {
		return root.State == taskv1.State_STATE_FAILED, true
	}
	developed := &changev1.Developed{}
	if root.Outcome.GetValue().UnmarshalTo(developed) != nil {
		return false, false
	}
	return developed.GetLanding().GetCommit() == "" && developed.GetPullRequest() == nil, true
}

// unchangedLine is what is kept of an ended request that was read. Only one
// without a change has a name and a reason, and none for a reader.
type unchangedLine struct {
	ID, Name, Why string
	// Again is the latest request that asked for this one again, or "".
	Again string
	Ended *timestamppb.Timestamp
}

// unchangedRead reads an ended request once, and no more than one view reads.
// latest is the latest transition of its tree as read now, and zero for a kept
// request, as something below it may have changed since. One that could not be
// read before is added to later, if that is given, and not read now.
func (o *onceReader) unchangedRead(ctx context.Context, root *taskv1.Task, reads *int, later *[]*taskv1.Task) (kept unchangedLine, latest time.Time, ok bool) {
	cache, key := o.p.taught, lessonKey{root.Id, authority.Reader(ctx)}
	if kept, ok = lookUp(&cache.mu, cache.unchanged, key); ok {
		return kept, latest, true
	}
	if _, missed := lookUp(&cache.mu, cache.missed, key); missed && later != nil {
		*later = append(*later, root)
		return kept, latest, false
	}
	if *reads == lessonReads {
		return kept, latest, false
	}
	*reads++
	ended, latest, err := o.transitionTimes(ctx, root.Id)
	kept = unchangedLine{ID: root.Id, Ended: timestamppb.New(ended)}
	ok = err == nil && !ended.IsZero()
	if without, _ := cameWithout(root); ok && without && !key.reader && root.Contract == develop.DevelopChange.Name {
		var r request
		if r, ok = o.request(ctx, root, time.Time{}); ok {
			// The sentence of How It Went on the request's own page.
			kept.Name, kept.Why = r.name(), r.result()
		}
	}
	if !ok {
		remember(&cache.mu, cache.missed, key, time.Now())
		return kept, latest, false
	}
	remember(&cache.mu, cache.unchanged, key, kept)
	return kept, latest, true
}

// readMissed tries again those that could not be read before, with the reads
// that a view has left, the longest untried first. A later view counts them.
func (o *onceReader) readMissed(ctx context.Context, missed []*taskv1.Task, reads *int) {
	cache, reader := o.p.taught, authority.Reader(ctx)
	tried := func(t *taskv1.Task) time.Time {
		at, _ := lookUp(&cache.mu, cache.missed, lessonKey{t.Id, reader})
		return at
	}
	slices.SortStableFunc(missed, func(a, b *taskv1.Task) int { return tried(a).Compare(tried(b)) })
	for _, root := range missed {
		o.unchangedRead(ctx, root, reads, nil)
	}
}

// unchangedPart counts the requests that ended, and those that changed nothing.
type unchangedPart struct {
	Unread, Partial, Reader bool
	// Unlinked says that not every later request could be read.
	Unlinked               bool
	Of, Without, Cancelled int
	Lines                  []unchangedLine
}

// Line is the one line that is seen while the part is folded.
func (p *unchangedPart) Line() string {
	if p.Unread {
		return "Which requests ended without a change cannot be read now"
	}
	least, count := "", fmt.Sprintf("%d of %d %s", p.Without, p.Of, plural(p.Of, "request"))
	if p.Partial {
		least, count = "at least ", fmt.Sprintf("Partial: at least %d %s", p.Without, plural(p.Without, "request"))
	}
	said := count + " of the last 7 days ended without a change"
	switch {
	case p.Without == 0 && p.Partial:
		said = "Partial: no request without a change is among those of the last 7 days that were read"
	case p.Without == 0:
		said = "No request of the last 7 days ended without a change"
	}
	if p.Cancelled > 0 {
		was := map[bool]string{true: "was", false: "were"}[p.Cancelled == 1]
		said += fmt.Sprintf(", and %s%d %s cancelled", least, p.Cancelled, was)
	}
	if p.Unlinked {
		said += ". Partial: not every request that asked for one again could be read"
	}
	return said
}

// unchanged counts the requests for a change that ended in the last 7 days.
// listed, of the list of changes, has every request unless it is longer than
// shown.
func (o *onceReader) unchanged(ctx context.Context, listed *taskv1.ListResponse) *unchangedPart {
	ctx, cancel := context.WithTimeout(ctx, lessonWait)
	defer cancel()
	part := &unchangedPart{Reader: authority.Reader(ctx)}
	from := listed.ReadAt.AsTime().Add(-7 * 24 * time.Hour)
	tasks, full, long := listed.Tasks, false, len(listed.Tasks) > tableRows
	if long {
		ended, err := o.p.list(ctx, &taskv1.ListRequest{Roots: true, Progress: taskv1.Progress_PROGRESS_ENDED, LastChangedFirst: true, Limit: lessonListed})
		if err != nil {
			o.p.log.ErrorContext(ctx, "the requests without a change could not be listed", "code", connect.CodeOf(err))
			part.Unread = true
			return part
		}
		tasks, full = ended.Tasks, len(ended.Tasks) >= lessonListed
	}
	if full {
		// The history of its last request, as it is now, says whether it reaches
		// back.
		_, latest, err := o.transitionTimes(ctx, tasks[len(tasks)-1].Id)
		part.Partial = err != nil || latest.IsZero() || !latest.Before(from)
	}
	reads := 0
	var missed []*taskv1.Task
	for _, root := range tasks {
		if root.Contract != develop.DevelopChange.Name || !task.Final(root.State) {
			continue
		}
		without, known := cameWithout(root)
		var kept unchangedLine
		// What shows on its root that it ended lately is not read to be counted.
		if without || !changedSince(root, from) {
			var latest time.Time
			var ok bool
			if kept, latest, ok = o.unchangedRead(ctx, root, &reads, &missed); !ok {
				part.Partial = true
				continue
			}
			// Those behind it in the list changed before it did. Only what was
			// read now says when that was.
			if !latest.IsZero() && latest.Before(from) {
				break
			}
			if kept.Ended.AsTime().Before(from) {
				continue
			}
		}
		part.Of++
		part.Partial = part.Partial || !known
		if root.State == taskv1.State_STATE_CANCELLED {
			part.Cancelled++
		}
		if without {
			part.Without++
			if !part.Reader {
				part.Lines = append(part.Lines, kept)
			}
		}
	}
	o.readMissed(ctx, missed, &reads)
	slices.SortStableFunc(part.Lines, func(a, b unchangedLine) int { return b.Ended.AsTime().Compare(a.Ended.AsTime()) })
	part.Lines = part.Lines[:min(len(part.Lines), 10)]
	if len(part.Lines) == 0 {
		return part
	}
	// A short list of changes has the open requests too.
	if long {
		open, err := o.unfinished(ctx)
		part.Unlinked = err != nil
		tasks = slices.Concat(tasks, open.GetTasks())
	}
	askedAgain(part.Lines, tasks)
	return part
}

// askedAgain gives each line the latest of the requests that was submitted
// after its own had ended and has the line "Again: " with its ID. There is at
// least one line.
func askedAgain(lines []unchangedLine, all []*taskv1.Task) {
	byID := map[string]int{}
	after := make([]time.Time, len(lines))
	for i, line := range lines {
		byID[line.ID], after[i] = i, line.Ended.AsTime()
	}
	first := slices.MinFunc(after, time.Time.Compare)
	for _, t := range all {
		at := t.SubmittedAt.AsTime()
		if !at.After(first) {
			continue
		}
		for text := range strings.SplitSeq(textOf(t), "\n") {
			id, found := strings.CutPrefix(strings.TrimSuffix(text, "\r"), "Again: ")
			if i, listed := byID[id]; found && listed && at.After(after[i]) {
				lines[i].Again, after[i] = t.Id, at
			}
		}
	}
}
