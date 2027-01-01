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

	planv1 "github.com/davecarr1024/denden/gen/denden/plan/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/plans/readingage"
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
	// plansWait is how long the readings of the plans are waited for.
	plansWait = 5 * time.Second
)

// madeName checks a request name's form, not its origin.
var madeName = regexp.MustCompile(`^(ask-[0-9]+|wish-[a-z2-7]{26})(-step-[0-9]+)?$|^next-[0-9]{10}(-change)?$|^upkeep-[0-9]{10}$`)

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
// show only fixed labels, counts and times. The requests in ended are listed
// there, and so not as unfinished.
func statusText(list *taskv1.ListResponse, ended map[string]bool) string {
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
		if !child && !ended[t.Id] {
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
	if partial && !strings.Contains(list.Tasks[statusLimit].Id, "/") && !ended[list.Tasks[statusLimit].Id] {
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
// unfinished ones, so that one that ends in between is not in neither. One that
// is then in both is listed as ended.
func (d Desk) status(ctx context.Context) (string, error) {
	unfinished, err := d.Tasks.List(ctx, connect.NewRequest(&taskv1.ListRequest{
		Progress: taskv1.Progress_PROGRESS_UNFINISHED, LastChangedFirst: true, Limit: statusLimit + 1,
	}))
	if err != nil {
		return "", err
	}
	text, ended, err := d.endedText(ctx)
	if err != nil {
		return "", err
	}
	return statusText(unfinished.Msg, ended) + text + d.plansText(ctx), nil
}

// plansText says how much of each model plan is used. The answer is public, so it
// shows only fixed words, percentages and times, and is silent about any other plan
// or window.
func (d Desk) plansText(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, plansWait)
	defer cancel()
	listed, err := d.Plans.ListReadings(ctx, connect.NewRequest(&planv1.ListReadingsRequest{}))
	if err != nil {
		return "The use of the model plans cannot be read.\n"
	}
	now := listed.Msg.ReadAt.AsTime()
	readings := map[string]*planv1.Reading{}
	for _, r := range listed.Msg.Readings {
		readings[r.Plan] = r
	}
	var out strings.Builder
	out.WriteString("Use of the model plans:\n")
	for _, plan := range []struct{ name, provider string }{{"claude-plan", "Claude"}, {"codex-plan", "Codex"}} {
		r := readings[plan.name]
		known := false
		for _, w := range r.GetWindows() {
			// The name is one of these two, so it can be shown.
			if w.Name != "5-hour" && w.Name != "weekly" {
				continue
			}
			known = true
			used, resets := fmt.Sprintf("%d%% used", w.UsedPercent), "reset time not known"
			if w.ResetsAt != nil {
				if at := w.ResetsAt.AsTime(); at.After(now) {
					resets = "resets " + at.Format(time.RFC3339)
				} else {
					used, resets = "use not known", "reset since it was read"
				}
			}
			age := max(now.Sub(r.ReadAt.AsTime()), 0)
			old := ""
			if age > readingage.Limit {
				old = ", too old to choose by"
			}
			fmt.Fprintf(&out, "%s, %s: %s, Denden stops at %d%%, %s, read %dm ago%s.\n",
				plan.provider, w.Name, used, r.StopPercent, resets, age/time.Minute, old)
		}
		if !known {
			fmt.Fprintf(&out, "%s: not known.\n", plan.provider)
		}
	}
	return out.String()
}

// endedText lists the requests that ended lately, and says which they are, also
// those that it only counts. The answer is public, so like statusText it shows no
// text of a task.
func (d Desk) endedText(ctx context.Context) (string, map[string]bool, error) {
	list, err := d.Tasks.List(ctx, connect.NewRequest(&taskv1.ListRequest{
		Roots: true, Progress: taskv1.Progress_PROGRESS_ENDED, LastChangedFirst: true, Limit: endedRead + 1,
	}))
	if err != nil {
		return "", nil, err
	}
	now := list.Msg.ReadAt.AsTime()
	since := now.Add(-endedSince)
	type ending struct {
		root *taskv1.Task
		at   time.Time
	}
	var ended []ending
	ids := make(map[string]bool)
	partial := false
	for i, root := range list.Msg.Tasks {
		// A task does not say when it ended, but its history does.
		history, err := d.Tasks.History(ctx, connect.NewRequest(&taskv1.HistoryRequest{Root: root.Id}))
		if err != nil {
			return "", nil, err
		}
		var changed, at time.Time
		for _, step := range history.Msg.Transitions {
			changed = step.At.AsTime()
			if step.Task == root.Id && task.Final(step.To) {
				at = changed
			}
		}
		// The last one only shows whether the others reach back far enough.
		if i == endedRead {
			partial = !changed.Before(since)
			break
		}
		// An older one may come before a younger one, if a clock was set back or
		// two differ.
		if !at.Before(since) {
			ended = append(ended, ending{root, at})
			ids[root.Id] = true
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
	return out.String(), ids, nil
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
