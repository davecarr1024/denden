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

// uninvited reports whether an offer is for work that only listed plans may do, by a plan
// that is not listed. Other routed work also goes to a plan of the worker's own.
func (s *Service) uninvited(o *taskv1.Offer) bool {
	return slices.Contains(s.standIns, o.GetContract()) && !slices.Contains(s.routes[o.GetContract()], o.Quota)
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

// standsIn reports which plan an offer for a stand-in contract takes the place of. The
// first plan does such work itself.
func (s *Service) standsIn(t *taskv1.Task, o *taskv1.Offer, now time.Time) (string, error) {
	first := s.routes[o.Contract][0]
	switch {
	case o.Quota == first:
		return "", nil
	case !task.UsedUp(t, first, now):
		return "", &task.Refusal{Kind: task.Conflict, Message: "nobody stands in for a plan that is not used up"}
	}
	return first, nil
}

// spared reports whether a task of a stand-in contract is routed like other work, so that
// another plan may take it: the first plan is heading to run out, another one is not, and
// the task may be spared. A first plan that is used up is stood in for as before.
func (s *Service) spared(ctx context.Context, tx pgx.Tx, tree *task.Tree, c task.Claim, now time.Time) (bool, error) {
	t, routes := tree.Task(c.Task), s.routes[c.Offer.Contract]
	if s.spares == nil || task.UsedUp(t, routes[0], now) || !s.spares(tree.Task, t) {
		return false, nil
	}
	readings, err := plans.Recent(ctx, tx, now)
	if err != nil {
		return false, err
	}
	short := map[string]bool{}
	for _, r := range readings {
		short[r.Plan] = plans.RunsShort(r, now)
	}
	return short[routes[0]] && slices.ContainsFunc(routes[1:], func(plan string) bool {
		runs, read := short[plan]
		return read && !runs
	}), nil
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
	others := make(map[string]alternative)
	for _, e := range entries {
		alt := &taskv1.Offer{Contract: o.Contract, ContractVersion: o.ContractVersion, Quota: e.Plan, Implementation: e.Implementation, ImplementationVersion: e.Version, MaxMicrodollars: e.Cost}
		if !s.routed(o.Contract, e.Plan) {
			continue
		}
		refusal := tree.Routable(t, alt, now)
		other, seen := others[e.Plan]
		other.overCap = (!seen || other.overCap) && errors.Is(refusal, task.ErrUnaffordable)
		if refusal == nil {
			ahead, reason := prefer(t, s.routes[o.Contract], left, alt, o)
			if ahead {
				return "", &task.Refusal{Kind: task.Conflict, Message: "another registered implementation is preferred"}
			}
			// Offers of one plan differ in rank only by reservation.
			// Explain the best eligible one regardless of database order.
			if other.best == nil || alt.MaxMicrodollars < other.best.MaxMicrodollars {
				other.best, other.reason = alt, reason
			}
		}
		others[e.Plan] = other
	}
	busy, err := s.busy(ctx, tx, tree, t, o, others, now)
	if err != nil {
		return "", err
	}
	if err := s.wait(ctx, tx, t, o, left, busy, now); err != nil {
		return "", err
	}
	return why(s.routes[o.Contract], o.Quota, left, others, busy, task.PlanWaits(t), now), nil
}

type alternative struct {
	overCap bool // Every recent offer was refused for cost.
	best    *taskv1.Offer
	reason  string
}

// why uses only configured plan names and fixed phrases. Histories are public.
func why(routes []string, chosen string, left map[string]int32, others map[string]alternative, busy map[string]bool, waits map[string]time.Time, now time.Time) string {
	var said []string
	more, less := true, false
	chosenRank := left[chosen]
	for _, plan := range routes {
		if plan != chosen {
			other, seen := others[plan]
			switch {
			case waits[plan].Equal(task.IncompatibleUntil()):
				said = append(said, plan+" could not take this input")
			case now.Before(waits[plan]):
				said = append(said, plan+" was waiting to retry")
			case busy[plan]:
				said = append(said, plan+" was busy")
			case !seen:
				said = append(said, plan+" had no recent offer")
			case other.overCap:
				said = append(said, plan+" had no offer within the remaining cap")
			case other.best == nil:
				said = append(said, plan+" had no eligible offer")
			case other.reason != "":
				said = append(said, plan+" "+other.reason)
			}
		}
		rank, recent := left[plan]
		switch {
		case !recent:
			said = append(said, plan+" had no recent reading")
		case plan != chosen && rank == 0:
			said = append(said, plan+" was used up")
		}
		if plan != chosen {
			other := others[plan]
			more = more && other.best != nil && other.reason == "" && rank > 0 && chosenRank > rank
			less = less || chosenRank > 0 && chosenRank < rank
		}
	}
	switch {
	case more:
		said = append(said, chosen+" ranked higher by what is left of its plan")
	case less:
		said = append(said, chosen+" was taken although another ranked higher by what is left of its plan")
	}
	return strings.Join(said, ", ")
}

// prefer reports whether a outranks b. Only attempts with a plan retry
// time are left out of the failure count. A missing reading counts as zero.
// If a loses, the second result explains why, except when the comparison
// of readings already in the history settles it.
func prefer(t *taskv1.Task, plans []string, left map[string]int32, a, b *taskv1.Offer) (bool, string) {
	if x, y := counted(t, a.Quota), counted(t, b.Quota); x != y {
		return x < y, "had more attempts counted against it"
	}
	if x, y := left[a.Quota], left[b.Quota]; x != y {
		return x > y, ""
	}
	if a.MaxMicrodollars != b.MaxMicrodollars {
		return a.MaxMicrodollars < b.MaxMicrodollars, "needed a larger reservation"
	}
	return slices.Index(plans, a.Quota) < slices.Index(plans, b.Quota), "came later in the configured order"
}
