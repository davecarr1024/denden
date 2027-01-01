package scheduler

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/task"
)

// busyWait is how long a ready task waits for a busy plan, rather than go to one
// that runs out before its reset.
const busyWait = 15 * time.Minute

// runningOut is the rank below which plans.Left gives a plan that has no room, or
// is heading to have none before its reset.
const runningOut = 1000

// busy returns the plans that could take t but make no offer only because their
// worker is at work. A busy worker does not advertise, so a plan's last offer
// stands for what it could do, however old it is.
func (s *Service) busy(ctx context.Context, tx pgx.Tx, tree *task.Tree, t *taskv1.Task, o *taskv1.Offer, seen map[string]alternative, now time.Time) (map[string]bool, error) {
	found := map[string]bool{}
	running, err := loadTasks(ctx, tx, "WHERE state=$1", int32(taskv1.State_STATE_RUNNING))
	if err != nil {
		return nil, err
	}
	for _, plan := range s.routes[o.Contract] {
		atWork := slices.ContainsFunc(running, func(r *taskv1.Task) bool {
			return len(r.Attempts) > 0 && r.Attempts[len(r.Attempts)-1].Quota == plan
		})
		if _, offered := seen[plan]; offered || plan == o.Quota || !atWork {
			continue
		}
		rows, _ := tx.Query(ctx, `SELECT implementation,version,cost FROM implementations
			WHERE contract=$1 AND contract_version=$2 AND plan=$3 ORDER BY seen_at DESC LIMIT 1`, o.Contract, o.ContractVersion, plan)
		last, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*taskv1.Offer, error) {
			alt := &taskv1.Offer{Contract: o.Contract, ContractVersion: o.ContractVersion, Quota: plan}
			return alt, row.Scan(&alt.Implementation, &alt.ImplementationVersion, &alt.MaxMicrodollars)
		})
		if err != nil {
			return nil, fmt.Errorf("read the last offer of %s: %w", plan, err)
		}
		if len(last) > 0 && tree.Routable(t, last[0], now) == nil {
			found[plan] = true
		}
	}
	return found, nil
}

// wait refuses the offer of a plan that is running out while one with more left
// is only busy, until the task has been ready for too long.
func (s *Service) wait(ctx context.Context, tx pgx.Tx, t *taskv1.Task, o *taskv1.Offer, left map[string]int32, busy map[string]bool, now time.Time) error {
	rank, read := left[o.Quota]
	if !read || rank >= runningOut || slices.Contains(s.standIns, o.Contract) {
		return nil
	}
	better := slices.ContainsFunc(s.routes[o.Contract], func(plan string) bool {
		return busy[plan] && left[plan] > rank && counted(t, plan) <= counted(t, o.Quota)
	})
	if !better {
		return nil
	}
	changes, err := loadRecords[taskv1.Transition](ctx, tx, "SELECT record FROM transitions WHERE root=$1 ORDER BY number DESC", task.Root(t.Id))
	if err != nil {
		return fmt.Errorf("read when %s became ready: %w", t.Id, err)
	}
	for _, c := range changes {
		if c.Task == t.Id && c.To == taskv1.State_STATE_READY {
			if now.Sub(c.At.AsTime()) < s.busyWait {
				return &task.Refusal{Kind: task.Conflict, Message: "a plan with more left is busy"}
			}
			break
		}
	}
	return nil
}

// counted returns how many attempts at t count against a plan: those without a
// time to try that plan again.
func counted(t *taskv1.Task, plan string) int {
	n := 0
	for _, attempt := range t.Attempts {
		if attempt.Quota == plan && attempt.PlanRetryAt == nil {
			n++
		}
	}
	return n
}

// trialOfTheCheck changes this package, as a request might.
const trialOfTheCheck = "a"

var _ = trialOfTheCheck
