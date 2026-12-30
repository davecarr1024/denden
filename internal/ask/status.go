package ask

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/task"
)

const (
	statusLimit = 200
	// listedRequests is how many unfinished requests an answer lists at most.
	listedRequests = 20
)

// madeName is the form of the names that Denden gives to requests and to the steps
// of proposals. Somebody chose any other name, so it is not shown.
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

// A reply on GitHub is public. Say only fixed labels, counts, times and names that
// Denden makes, never text supplied by a task, a worker or the person who asked for
// the work.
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
		name := "other"
		if madeName.MatchString(r.Id) {
			name = r.Id
		}
		age := max(now.Sub(r.SubmittedAt.AsTime()), 0).Truncate(time.Second)
		fmt.Fprintf(&out, "%s, submitted %s ago: %s\n", name, age, waits[r.Id])
	}
	if more := len(requests) - len(shown); more > 0 {
		least := ""
		if partial {
			least = "at least "
		}
		fmt.Fprintf(&out, "Requests not shown: %s%d\n", least, more)
	}
	return out.String()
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
