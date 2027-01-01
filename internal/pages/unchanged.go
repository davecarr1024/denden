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
	Again  string
	Ended  *timestamppb.Timestamp
	latest time.Time
}

// unchangedRead reads an ended request once, and no more than one view reads.
func (o *onceReader) unchangedRead(ctx context.Context, root *taskv1.Task, reads *int) (unchangedLine, bool) {
	cache, key := o.p.taught, lessonKey{root.Id, authority.Reader(ctx)}
	if kept, ok := lookUp(&cache.mu, cache.unchanged, key); ok {
		return kept, true
	}
	if *reads == lessonReads {
		return unchangedLine{}, false
	}
	*reads++
	changes, err := o.history(ctx, root.Id)
	if err != nil {
		return unchangedLine{}, false
	}
	kept := unchangedLine{ID: root.Id}
	for _, change := range changes {
		at := change.At.AsTime()
		if change.Task == root.Id && task.Final(change.To) {
			kept.Ended = change.At
		}
		if task.Root(change.Task) == root.Id && at.After(kept.latest) {
			kept.latest = at
		}
	}
	if kept.Ended == nil {
		return unchangedLine{}, false
	}
	if without, _ := cameWithout(root); without && !key.reader && root.Contract == develop.DevelopChange.Name {
		r, ok := o.request(ctx, root, time.Time{})
		if !ok {
			return unchangedLine{}, false
		}
		// The sentence of How It Went on the request's own page.
		kept.Name, kept.Why = r.name(), r.result()
	}
	remember(&cache.mu, cache.unchanged, key, kept)
	return kept, true
}

// unchangedPart counts the requests that ended, and those that changed nothing.
type unchangedPart struct {
	Unread, Partial, Reader bool
	Of, Without, Cancelled  int
	Lines                   []unchangedLine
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
	return said
}

// unchanged counts the requests for a change that ended in the last 7 days.
// listed, of the list of changes, has them all unless it is longer than shown.
func (o *onceReader) unchanged(ctx context.Context, listed *taskv1.ListResponse) *unchangedPart {
	ctx, cancel := context.WithTimeout(ctx, lessonWait)
	defer cancel()
	part := &unchangedPart{Reader: authority.Reader(ctx)}
	from := listed.ReadAt.AsTime().Add(-7 * 24 * time.Hour)
	tasks, full := listed.Tasks, false
	if len(tasks) > tableRows {
		ended, err := o.p.list(ctx, &taskv1.ListRequest{Roots: true, Progress: taskv1.Progress_PROGRESS_ENDED, LastChangedFirst: true, Limit: lessonListed})
		if err != nil {
			o.p.log.ErrorContext(ctx, "the requests without a change could not be listed", "code", connect.CodeOf(err))
			part.Unread = true
			return part
		}
		tasks, full = ended.Tasks, len(ended.Tasks) >= lessonListed
	}
	reads := 0
	if full {
		// The history of its last request says whether it reaches back.
		last, ok := o.unchangedRead(ctx, tasks[len(tasks)-1], &reads)
		part.Partial = !ok || !last.latest.Before(from)
	}
	for _, root := range tasks {
		if root.Contract != develop.DevelopChange.Name || !task.Final(root.State) {
			continue
		}
		without, known := cameWithout(root)
		var kept unchangedLine
		// What shows on its root that it ended lately is not read to be counted.
		if without || !changedSince(root, from) {
			var ok bool
			if kept, ok = o.unchangedRead(ctx, root, &reads); !ok {
				part.Partial = true
				continue
			}
			// Those behind it in the list changed before it did.
			if kept.latest.Before(from) {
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
	slices.SortStableFunc(part.Lines, func(a, b unchangedLine) int { return b.Ended.AsTime().Compare(a.Ended.AsTime()) })
	part.Lines = part.Lines[:min(len(part.Lines), 10)]
	if len(part.Lines) == 0 {
		return part
	}
	// A later request with such a line asks for a listed one again.
	open, err := o.unfinished(ctx)
	part.Partial = part.Partial || err != nil
	all := slices.Concat(tasks, open.GetTasks())
	for i := range part.Lines {
		line := &part.Lines[i]
		after := line.Ended.AsTime()
		for _, t := range all {
			text := "\n" + strings.ReplaceAll(textOf(t), "\r\n", "\n") + "\n"
			if at := t.SubmittedAt.AsTime(); at.After(after) && strings.Contains(text, "\nAgain: "+line.ID+"\n") {
				line.Again, after = t.Id, at
			}
		}
	}
	return part
}
