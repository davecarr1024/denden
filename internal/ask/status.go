package ask

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/task"
)

const (
	statusLimit = 200
	// listedRequests is how many requests each list of an answer has at most.
	listedRequests = 20
	// endedRead is how many ended requests are looked at, at most.
	endedRead = 100
	// endedSince is how long an ended request is listed.
	endedSince = 24 * time.Hour
)

// madeName checks a request name's form, not its origin.
var madeName = regexp.MustCompile(`^(ask-[0-9]+|wish-[a-z2-7]{26})(-step-[0-9]+)?$`)

// directness has every label of statusLabel. A request with several unfinished
// tasks waits most directly on the one whose label comes first here.
var directness = []string{
	"running",
	"waiting for person",
	"plan wait", "needs another plan", "Claude quota", "Codex quota", "postponed",
	"ready", "lease expired", "budget", "contract unavailable", "other",
	"blocked",
	"handed off",
}

// A reply on GitHub is public. Apart from identifiers of the permitted forms,
// show only fixed labels, counts and times.
func statusText(list *taskv1.ListResponse) string {
	now := list.ReadAt.AsTime()
	counts := make(map[string]int)
	// waits has the label of each request, by its name.
	waits := make(map[string]string)
	var requests []*taskv1.Task
	var retry time.Time
	tasks := list.Tasks[:min(len(list.Tasks), statusLimit)]
	partial := len(list.Tasks) > statusLimit
	for _, t := range tasks {
		label, at := statusLabel(t, now)
		counts[label]++
		if !at.IsZero() && (retry.IsZero() || at.Before(retry)) {
			retry = at
		}
		root, _, child := strings.Cut(t.Id, "/")
		if !child {
			requests = append(requests, t)
		}
		if old, ok := waits[root]; !ok || slices.Index(directness, label) < slices.Index(directness, old) {
			waits[root] = label
		}
	}
	var out strings.Builder
	fmt.Fprintf(&out, "Unfinished tasks: %d", len(tasks))
	if partial {
		out.WriteString(" (partial)")
	}
	fmt.Fprintf(&out, "\nRead at %s\n", now.Format(time.RFC3339))
	for _, label := range slices.Sorted(maps.Keys(counts)) {
		fmt.Fprintf(&out, "%s: %d\n", label, counts[label])
	}
	if !retry.IsZero() {
		fmt.Fprintf(&out, "Earliest plan retry shown: %s\n", retry.Format(time.RFC3339Nano))
	}
	if len(requests) > 0 {
		out.WriteString("Unfinished requests, newest first:\n")
	}
	slices.SortStableFunc(requests, func(a, b *taskv1.Task) int {
		return b.SubmittedAt.AsTime().Compare(a.SubmittedAt.AsTime())
	})
	shown := requests[:min(len(requests), listedRequests)]
	for _, r := range shown {
		age := max(now.Sub(r.SubmittedAt.AsTime()), 0).Truncate(time.Second)
		fmt.Fprintf(&out, "%s, submitted %s ago: %s\n", shownName(r.Id), age, waits[r.Id])
	}
	more := len(requests) - len(shown)
	if partial && !strings.Contains(list.Tasks[statusLimit].Id, "/") {
		more++
	}
	if more > 0 {
		least := ""
		if partial {
			least = "at least "
		}
		fmt.Fprintf(&out, "Requests not shown: %s%d\n", least, more)
	}
	return out.String()
}

// shownName is what a public answer calls a request.
func shownName(id string) string {
	if madeName.MatchString(id) {
		return id
	}
	return "other"
}

// status reads what /denden status answers. The ended requests are read after the
// unfinished ones, so that one that ends in between is not in neither.
func (d Desk) status(ctx context.Context) (string, error) {
	unfinished, err := d.Tasks.List(ctx, connect.NewRequest(&taskv1.ListRequest{
		Progress: taskv1.Progress_PROGRESS_UNFINISHED, LastChangedFirst: true, Limit: statusLimit + 1,
	}))
	if err != nil {
		return "", err
	}
	ended, err := d.endedText(ctx, unfinished.Msg)
	return statusText(unfinished.Msg) + ended, err
}

// endedText lists the requests that had ended lately when the unfinished ones
// were read, so that the whole answer is of one time. The answer is public, so
// like statusText it shows no text of a task.
func (d Desk) endedText(ctx context.Context, unfinished *taskv1.ListResponse) (string, error) {
	list, err := d.Tasks.List(ctx, connect.NewRequest(&taskv1.ListRequest{
		Roots: true, Progress: taskv1.Progress_PROGRESS_ENDED, LastChangedFirst: true, Limit: endedRead + 1,
	}))
	if err != nil {
		return "", err
	}
	now := unfinished.ReadAt.AsTime()
	since := now.Add(-endedSince)
	// A change gets its time before it can be read, so one that was still
	// unfinished can have ended, by its history, before the reading.
	listed := make(map[string]bool)
	for _, t := range unfinished.Tasks {
		listed[t.Id] = true
	}
	type ending struct {
		root *taskv1.Task
		at   time.Time
	}
	var ended []ending
	partial := false
	for i, root := range list.Msg.Tasks {
		// A task does not say when it ended, but its history does.
		history, err := d.Tasks.History(ctx, connect.NewRequest(&taskv1.HistoryRequest{Root: root.Id}))
		if err != nil {
			return "", err
		}
		var changed, at time.Time
		for _, step := range history.Msg.Transitions {
			changed = step.At.AsTime()
			if step.Task == root.Id && task.Final(step.To) {
				at = changed
			}
		}
		// The requests that follow changed last no later than this one.
		if changed.Before(since) {
			break
		}
		if i == endedRead {
			partial = true
			break
		}
		if !at.Before(since) && !at.After(now) && !listed[root.Id] {
			ended = append(ended, ending{root, at})
		}
	}
	slices.SortStableFunc(ended, func(a, b ending) int { return b.at.Compare(a.at) })
	var out strings.Builder
	if len(ended) > 0 {
		out.WriteString("Requests ended in the last 24 hours, newest first:\n")
	}
	shown := ended[:min(len(ended), listedRequests)]
	for _, e := range shown {
		how := strings.ToLower(strings.TrimPrefix(e.root.State.String(), "STATE_"))
		age := max(now.Sub(e.at), 0).Truncate(time.Second)
		fmt.Fprintf(&out, "%s, %s %s ago", shownName(e.root.Id), how, age)
		if e.root.State == taskv1.State_STATE_FAILED {
			fmt.Fprintf(&out, ": %s", reasonName(e.root.GetOutcome().GetFailure().GetReason()))
		}
		out.WriteString("\n")
	}
	least := ""
	if partial {
		least = "at least "
		out.WriteString("The reading of ended requests does not reach back 24 hours.\n")
	}
	if more := len(ended) - len(shown); more > 0 {
		fmt.Fprintf(&out, "Ended requests not shown: %s%d\n", least, more)
	}
	return out.String(), nil
}

// reasonName is the fixed name of a reason of failure.
func reasonName(reason taskv1.Reason) string {
	name, known := taskv1.Reason_name[int32(reason)]
	if !known {
		return "other"
	}
	return strings.ReplaceAll(strings.ToLower(strings.TrimPrefix(name, "REASON_")), "_", " ")
}

func statusLabel(t *taskv1.Task, now time.Time) (string, time.Time) {
	if t.Stalled {
		return "contract unavailable", time.Time{}
	}
	switch t.State {
	case taskv1.State_STATE_BLOCKED:
		return "blocked", time.Time{}
	case taskv1.State_STATE_HANDED_OFF:
		return "handed off", time.Time{}
	case taskv1.State_STATE_RUNNING:
		if n := len(t.Attempts); n > 0 && t.Attempts[n-1].Deadline.AsTime().After(now) {
			return "running", time.Time{}
		}
		return "lease expired", time.Time{}
	case taskv1.State_STATE_READY:
		switch {
		case t.Human:
			return "waiting for person", time.Time{}
		case t.MonthlyHeldMicrodollars > 0 || t.UnaffordableMicrodollars > 0:
			return "budget", time.Time{}
		case task.PlanWindow(t):
			at := task.FirstPlanRetry(t)
			if at.IsZero() {
				return "needs another plan", time.Time{}
			}
			if !at.After(now) {
				return "ready", time.Time{}
			}
			return "plan wait", at
		case t.NotBefore != nil && t.NotBefore.AsTime().After(now):
			switch {
			case t.WaitingFor == "the Claude usage limit to reset":
				return "Claude quota", t.NotBefore.AsTime()
			case t.WaitingFor == "the Codex usage limit to reset", strings.HasPrefix(t.WaitingFor, "the ChatGPT plan to refresh, because Denden stops at "):
				return "Codex quota", t.NotBefore.AsTime()
			default:
				return "postponed", time.Time{}
			}
		default:
			return "ready", time.Time{}
		}
	default:
		return "other", time.Time{}
	}
}
