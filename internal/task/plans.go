package task

import (
	"time"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
)

// PlanWaits returns the latest retry time for each postponed plan. Times
// may have passed. A later attempt on that plan supersedes its earlier wait.
func PlanWaits(t *taskv1.Task) map[string]time.Time {
	waits := make(map[string]time.Time)
	for _, a := range t.Attempts {
		if a.Quota == "" {
			continue
		}
		if a.PlanRetryAt == nil {
			delete(waits, a.Quota)
		} else {
			waits[a.Quota] = a.PlanRetryAt.AsTime()
		}
	}
	return waits
}

// firstRetry finds the first plan due after the latest postponement.
// Keep its time and explanation together for readers of the ordinary wait.
func firstRetry(t *taskv1.Task) *taskv1.Attempt {
	last := t.Attempts[len(t.Attempts)-1]
	first := last
	for _, a := range t.Attempts {
		if a.PlanRetryAt != nil && a.Quota != "" && a.PlanRetryAt.AsTime().After(last.EndedAt.AsTime()) &&
			a.PlanRetryAt.AsTime().Before(first.PlanRetryAt.AsTime()) {
			first = a
		}
	}
	return first
}

// PlanWindow reports whether another plan may bypass NotBefore. A crash,
// login pause, or a wait changed by an older server applies to everyone.
func PlanWindow(t *taskv1.Task) bool {
	if t.State != taskv1.State_STATE_READY || t.NotBefore == nil || len(t.Attempts) == 0 {
		return false
	}
	last := t.Attempts[len(t.Attempts)-1]
	return last.Quota != "" && last.PlanRetryAt != nil && firstRetry(t).PlanRetryAt.AsTime().Equal(t.NotBefore.AsTime())
}
