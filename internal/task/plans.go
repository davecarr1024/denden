package task

import (
	"slices"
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

// UsedUp reports whether the provider of a plan refused this task because the plan's quota
// was used up, and the time to try again has not come.
func UsedUp(t *taskv1.Task, plan string, now time.Time) bool {
	for _, a := range slices.Backward(t.Attempts) {
		if a.Quota == plan {
			return a.QuotaLimited && now.Before(a.PlanRetryAt.AsTime())
		}
	}
	return false
}

// IncompatibleUntil marks a plan unable to handle this task's pinned input.
// Only the per-plan index uses this sentinel. The global delay stays finite.
func IncompatibleUntil() time.Time {
	return time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)
}

// latestRetry protects older servers that can only see NotBefore.
func latestRetry(t *taskv1.Task) *taskv1.Attempt {
	ended := t.Attempts[len(t.Attempts)-1].EndedAt.AsTime()
	var latest *taskv1.Attempt
	for _, a := range t.Attempts {
		at := a.PlanRetryAt.AsTime()
		if a.Quota != "" && a.PlanRetryAt != nil && at.After(ended) && !at.Equal(IncompatibleUntil()) &&
			(latest == nil || at.After(latest.PlanRetryAt.AsTime())) {
			latest = a
		}
	}
	return latest
}

// liftHandBacks ends the pause of a task that waits for a price, if it is paused
// only because the plan of its last attempt could not take the input. That plan
// stays ruled out by PlanWaits, and no other has a reason to wait. The wait for a
// cheaper worker begins now, because the pause may have kept such a worker away,
// as one recorded by an older server has. A program that dates no prices cannot
// begin that wait, and one without the task's contract version leaves the task
// alone, so neither lifts the pause.
func (s *step) liftHandBacks() {
	if !s.env.DatePrices {
		return
	}
	for _, t := range s.tree.tasks {
		if t.UnaffordableMicrodollars == 0 || len(t.Attempts) == 0 || !s.env.Now.Before(t.NotBefore.AsTime()) {
			continue
		}
		last := t.Attempts[len(t.Attempts)-1]
		if !last.PlanRetryAt.AsTime().Equal(IncompatibleUntil()) || latestRetry(t) != nil {
			continue
		}
		if _, err := contractOf(t); err != nil {
			continue
		}
		t.NotBefore, t.WaitingFor, t.UnaffordableSince = nil, "", s.now()
	}
}

// PlanWindow reports whether another plan may bypass NotBefore.
func PlanWindow(t *taskv1.Task) bool {
	if t.State != taskv1.State_STATE_READY || t.NotBefore == nil || len(t.Attempts) == 0 {
		return false
	}
	last := t.Attempts[len(t.Attempts)-1]
	if last.Quota == "" || last.PlanRetryAt == nil && last.PauseUntil == nil {
		return false
	}
	latest := latestRetry(t)
	return latest == nil || latest.PlanRetryAt.AsTime().Equal(t.NotBefore.AsTime())
}

// FirstPlanRetry reports the first finite deadline outstanding when a plan
// wait began. A zero time means only incompatible plans were recorded.
func FirstPlanRetry(t *taskv1.Task) time.Time {
	if pause := t.Attempts[len(t.Attempts)-1].PauseUntil; pause != nil {
		return pause.AsTime()
	}
	var first time.Time
	ended := t.Attempts[len(t.Attempts)-1].EndedAt.AsTime()
	for _, at := range PlanWaits(t) {
		if at.After(ended) && !at.Equal(IncompatibleUntil()) && (first.IsZero() || at.Before(first)) {
			first = at
		}
	}
	return first
}
