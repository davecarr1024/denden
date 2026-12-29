package ask

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/task"
)

const statusLimit = 200

// A reply on GitHub is public. Count by fixed labels only, never by text
// supplied by a task, a worker or the person who asked for the work.
func statusText(list *taskv1.ListResponse) string {
	now := list.ReadAt.AsTime()
	counts := make(map[string]int)
	var retry time.Time
	tasks := list.Tasks[:min(len(list.Tasks), statusLimit)]
	for _, t := range tasks {
		label, at := statusLabel(t, now)
		counts[label]++
		if !at.IsZero() && (retry.IsZero() || at.Before(retry)) {
			retry = at
		}
	}
	var out strings.Builder
	fmt.Fprintf(&out, "Unfinished tasks: %d", len(tasks))
	if len(list.Tasks) > statusLimit {
		out.WriteString(" (partial)")
	}
	fmt.Fprintf(&out, "\nRead at %s\n", now.Format(time.RFC3339))
	for _, label := range slices.Sorted(maps.Keys(counts)) {
		fmt.Fprintf(&out, "%s: %d\n", label, counts[label])
	}
	if !retry.IsZero() {
		fmt.Fprintf(&out, "Earliest plan retry shown: %s\n", retry.Format(time.RFC3339Nano))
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
