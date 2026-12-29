package scheduler

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/plans"
	"github.com/davecarr1024/denden/internal/task"
)

func (s *Service) routed(contract, plan string) bool {
	plans := s.routes[contract]
	return plan != "" && len(plans) > 1 && slices.Contains(plans, plan)
}

// Workers poll twice per second while free. Coalesce repeated advertisements
// and forget a busy or disconnected implementation after a few missed polls.
func (s *Service) register(ctx context.Context, o *taskv1.Offer) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO implementations (contract,contract_version,plan,implementation,version,cost,seen_at)
        VALUES ($1,$2,$3,$4,$5,$6,clock_timestamp())
        ON CONFLICT (contract,contract_version,plan,implementation,version)
        DO UPDATE SET cost=excluded.cost,seen_at=excluded.seen_at
        WHERE implementations.seen_at < excluded.seen_at - interval '1 second' OR implementations.cost<>excluded.cost`,
		o.Contract, o.ContractVersion, o.Quota, o.Implementation, o.ImplementationVersion, o.MaxMicrodollars)
	return err
}

// choose runs under the tree lock. Only a real poll from the selected
// implementation can start work. A stale registration can delay a claim
// briefly but can neither spend a reservation nor start a lease. It returns why
// the offer was chosen, for the record.
func (s *Service) choose(ctx context.Context, tx pgx.Tx, tree *task.Tree, c task.Claim, now time.Time) (string, error) {
	o := c.Offer
	t := tree.Task(c.Task)
	rows, _ := tx.Query(ctx, `SELECT plan,implementation,version,cost FROM implementations
        WHERE contract=$1 AND contract_version=$2 AND seen_at > $3::timestamptz - interval '4 seconds'`, o.Contract, o.ContractVersion, now)
	type entry struct {
		Plan, Implementation, Version string
		Cost                          int64
	}
	entries, err := pgx.CollectRows(rows, pgx.RowToStructByPos[entry])
	if err != nil {
		return "", fmt.Errorf("read registered implementations: %w", err)
	}
	left, err := plans.Left(ctx, tx, now)
	if err != nil {
		return "", err
	}
	// A plan can have several implementations. Attribute its absence to the
	// cap only when every recent offer was refused for that reason.
	overCap := make(map[string]bool)
	for _, e := range entries {
		alt := &taskv1.Offer{Contract: o.Contract, ContractVersion: o.ContractVersion, Quota: e.Plan, Implementation: e.Implementation, ImplementationVersion: e.Version, MaxMicrodollars: e.Cost}
		if !s.routed(o.Contract, e.Plan) {
			continue
		}
		refusal := tree.Routable(t, alt, now)
		over, seen := overCap[e.Plan]
		overCap[e.Plan] = (!seen || over) && errors.Is(refusal, task.ErrUnaffordable)
		if refusal == nil && prefer(t, s.routes[o.Contract], left, alt, o) {
			return "", &task.Refusal{Kind: task.Conflict, Message: "another registered implementation is preferred"}
		}
	}
	return why(s.routes[o.Contract], o.Quota, left, overCap), nil
}

// why says how the chosen plan stood against the others. It gives no numbers,
// because histories are posted where anyone can read them.
func why(routes []string, chosen string, left map[string]int32, overCap map[string]bool) string {
	var said []string
	more, less := true, false
	for _, plan := range routes {
		if plan != chosen && overCap[plan] {
			said = append(said, plan+" had no offer within the remaining cap")
		}
		if _, ok := left[plan]; !ok {
			said = append(said, plan+" had no recent reading")
		}
		if plan != chosen {
			more, less = more && left[chosen] > left[plan], less || left[chosen] < left[plan]
		}
	}
	switch {
	case more:
		said = append(said, chosen+" had more left")
	case less:
		said = append(said, chosen+" was taken although another had more left")
	}
	return strings.Join(said, ", ")
}

// Prefer a plan that has not failed at this task, then the one with more of its
// allowance left, then the smaller reservation. The configured order breaks a
// tie. A plan without a recent reading counts as having nothing left. An attempt
// that only turned the task away for a while is not held against its plan.
func prefer(t *taskv1.Task, plans []string, left map[string]int32, a, b *taskv1.Offer) bool {
	failures := func(plan string) int {
		n := 0
		for _, attempt := range t.Attempts {
			if attempt.Quota == plan && attempt.PlanRetryAt == nil {
				n++
			}
		}
		return n
	}
	if x, y := failures(a.Quota), failures(b.Quota); x != y {
		return x < y
	}
	if x, y := left[a.Quota], left[b.Quota]; x != y {
		return x > y
	}
	if a.MaxMicrodollars != b.MaxMicrodollars {
		return a.MaxMicrodollars < b.MaxMicrodollars
	}
	return slices.Index(plans, a.Quota) < slices.Index(plans, b.Quota)
}
