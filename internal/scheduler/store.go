package scheduler

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	viewv1 "github.com/davecarr1024/denden/gen/denden/view/v1"
	"github.com/davecarr1024/denden/internal/task"
	"github.com/davecarr1024/denden/internal/view"
)

// change applies one command to one tree. The lock on the tree's row makes
// commands on the same tree take turns, whichever server handles them, and
// everything the command causes is saved together or not at all.
//
// A refused command returns a *task.Refusal. Earlier changes such as expired
// leases are saved. A conflicting open question is only not inserted,
// so other time-based changes in the tree remain durable. Without changes,
// even a new tree's row is rolled back.
func (s *Service) change(ctx context.Context, root string, command task.Command, seen *monthSeen) (*task.Tree, error) {
	var tree *task.Tree
	var refusal error
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := lock(ctx, tx, root); err != nil {
			return err
		}
		var now time.Time
		// Asked only now, because waiting for the lock takes time.
		if err := tx.QueryRow(ctx, "SELECT clock_timestamp()").Scan(&now); err != nil {
			return fmt.Errorf("read the clock: %w", err)
		}
		tasks, err := loadTasks(ctx, tx, "WHERE root = $1 ORDER BY position", root)
		if err != nil {
			return err
		}
		before := map[string][]byte{}
		for _, t := range tasks {
			before[t.Id] = encode(t)
		}
		tree = task.NewTree(tasks...)
		// Nothing is handed out or given up while work is stopped.
		_, claiming := command.(task.Claim)
		if _, givingUp := command.(task.GiveUp); claiming || givingUp {
			if err := refuseIfStopped(ctx, tx); err != nil {
				return err
			}
		}
		// Neither is for a held request: none of its tasks starts, or fails for its price.
		var held Holding
		switch command.(type) {
		case task.Claim, task.GiveUp:
			if held, err = refuseIfHeld(ctx, tx, root); err != nil {
				return err
			}
		}
		if claim, ok := command.(task.Claim); ok && claim.Routed {
			var spared bool
			standIn := slices.Contains(s.standIns, claim.Offer.Contract)
			if standIn {
				spared, err = s.spared(ctx, tx, tree, claim, now)
			}
			switch {
			case err != nil:
			case standIn && !spared:
				claim.StandsInFor, err = s.standsIn(tree.Task(claim.Task), claim.Offer, now)
				if claim.StandsInFor != "" {
					claim.Why = claim.Offer.Quota + " stood in, because " + claim.StandsInFor + " was used up"
				}
			default:
				claim.Why, err = s.choose(ctx, tx, tree, claim, now)
				if first := s.routes[claim.Offer.Contract][0]; spared && claim.Offer.Quota != first {
					claim.StandsInFor = first
					claim.Why = claim.Offer.Quota + " stood in, because " + first + " was heading to run out"
				}
			}
			if err != nil {
				return err
			}
			command = claim
		}

		var viewErr, spendErr, startErr error
		var transitions []*taskv1.Transition
		transitions, refusal = task.Apply(tree, command, task.Env{
			Now: now, Lease: s.lease, Human: s.human, MonthlyBudget: s.monthlyBudget, DatePrices: true,
			// The locks of refuseIfStopped and on the tree keep another start, and another
			// hold, from being made meanwhile.
			Started: func() time.Time {
				started, err := lastStart(ctx, tx)
				startErr = err
				// The wait for a cheaper worker also begins anew when the request goes on.
				if held.LiftedAt != nil && held.LiftedAt.After(started) {
					started = *held.LiftedAt
				}
				return started
			},
			SpentElsewhere: func(since time.Time) int64 {
				own := task.CommittedSince(tree.Tasks(), since)
				if claim, ok := command.(task.Claim); ok && seen != nil && seen.since.Equal(since) &&
					claim.Offer.GetMaxMicrodollars() > s.monthlyBudget-seen.total {
					return seen.total - own
				}
				spent, err := lockSpending(ctx, tx, root, since)
				spendErr = err
				if err == nil && seen != nil {
					*seen = monthSeen{since: since, total: spent + own}
				}
				return spent
			},
			FindView: func(contract string, input *anypb.Any) *task.View {
				found, err := view.Find(ctx, tx, contract, input)
				if err != nil {
					viewErr = err
				}
				if found == nil {
					return nil
				}
				return &task.View{ID: found.Id, Value: found.Value, Retired: found.Retirement != nil}
			},
		})
		if viewErr != nil {
			return fmt.Errorf("find view: %w", viewErr)
		}
		if spendErr != nil {
			return spendErr
		}
		if startErr != nil {
			return startErr
		}
		if refusal != nil && !slices.ContainsFunc(tree.Tasks(), func(t *taskv1.Task) bool { return !bytes.Equal(encode(t), before[t.Id]) }) {
			return refusal
		}
		collided, err := saveTasks(ctx, tx, root, tree, before)
		if err != nil {
			return err
		}
		if collided != "" {
			refusal = task.QuestionTaken
			transitions = slices.DeleteFunc(transitions, func(transition *taskv1.Transition) bool {
				return transition.Task == collided
			})
		}
		if err := saveTransitions(ctx, tx, root, transitions); err != nil {
			return err
		}
		return saveViews(ctx, tx, tree, transitions)
	})
	if err != nil {
		return nil, err
	}
	return tree, refusal
}

// lock takes the exclusive right to change a tree. The row is created first,
// whatever the command, because a missing row cannot be locked, and another
// server could then add the tree while this one is looking at it.
func lock(ctx context.Context, tx pgx.Tx, root string) error {
	if _, err := tx.Exec(ctx, "INSERT INTO trees (root) VALUES ($1) ON CONFLICT DO NOTHING", root); err != nil {
		return fmt.Errorf("create tree: %w", err)
	}
	if _, err := tx.Exec(ctx, "SELECT FROM trees WHERE root = $1 FOR UPDATE", root); err != nil {
		return fmt.Errorf("lock tree: %w", err)
	}
	return nil
}

// monthSeen is what a request for work last saw committed in the month that
// began at since, in all trees. An attempt that would not have fitted then is
// refused without adding it all up again, which costs much while many tasks
// are held. Money freed meanwhile is found by the next request. Only a refusal
// may rest on this, never a start.
type monthSeen struct {
	since time.Time
	total int64
}

// spendingLock is an arbitrary number that every server agrees on.
const spendingLock = 7310022

// lockSpending takes the exclusive right to start paid attempts until tx ends,
// and returns what counts against the month's budget in the other trees. A claim
// of a paid attempt takes it, and giving up a task that the month held, each
// after the lock on its own tree and then the one on the stop, so no two can
// wait for each other.
func lockSpending(ctx context.Context, tx pgx.Tx, root string, since time.Time) (int64, error) {
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", spendingLock); err != nil {
		return 0, fmt.Errorf("lock spending: %w", err)
	}
	return committedSince(ctx, tx, root, since)
}

// committedSince adds up what counts against the budget of the month that began
// at since, in every tree but one. A row that did not change since then and is
// not running holds nothing that counts.
func committedSince(ctx context.Context, tx pgx.Tx, but string, since time.Time) (int64, error) {
	tasks, err := loadTasks(ctx, tx, "WHERE root <> $1 AND (changed_at >= $2 OR state = $3)",
		but, since, int32(taskv1.State_STATE_RUNNING))
	if err != nil {
		return 0, fmt.Errorf("add up the month's spending: %w", err)
	}
	return task.CommittedSince(tasks, since), nil
}

func saveTasks(ctx context.Context, tx pgx.Tx, root string, tree *task.Tree, before map[string][]byte) (string, error) {
	var collided string
	for _, t := range tree.Tasks() {
		record, stalled := encode(t), tree.Stalled(t)
		if bytes.Equal(record, before[t.Id]) && !stalled {
			continue
		}
		saved := `ON CONFLICT (id) DO UPDATE SET state = excluded.state, not_before = excluded.not_before,
				deadline = excluded.deadline, stalled = excluded.stalled, record = excluded.record, plan_wait = excluded.plan_wait`
		// Only a submission gives a key, so the task is new. An update leaves the key alone,
		// even on a server that does not know this version of the contract.
		key := tree.OpenKey(t.Id)
		if key != "" {
			saved = `ON CONFLICT (contract, open_key) WHERE human AND state = 2 AND open_key IS NOT NULL DO NOTHING`
		}
		done, err := tx.Exec(ctx, `
			INSERT INTO tasks (id, root, state, contract, contract_version, human, not_before, deadline, stalled, record, plan_wait, open_key)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, NULLIF($12, '')) `+saved,
			t.Id, root, int32(t.State), t.Contract, t.ContractVersion, t.Human,
			optionalTime(t.NotBefore), deadline(t), stalled, record, planWait(t), key)
		if err != nil {
			return "", fmt.Errorf("save task %s: %w", t.Id, err)
		}
		if done.RowsAffected() == 0 {
			collided = t.Id
		}
	}
	return collided, nil
}

func saveTransitions(ctx context.Context, tx pgx.Tx, root string, transitions []*taskv1.Transition) error {
	for _, transition := range transitions {
		if _, err := tx.Exec(ctx, "INSERT INTO transitions (root, record) VALUES ($1, $2)", root, encode(transition)); err != nil {
			return fmt.Errorf("save transition: %w", err)
		}
	}
	return nil
}

// saveViews offers the value of every task that just succeeded for reuse. The
// task keeps its own value even if an equal question was answered elsewhere at
// the same moment, because its dependents may already have used it.
//
// Storing a view locks it. Every tree stores its views in the same order, so
// that two trees cannot wait for each other.
func saveViews(ctx context.Context, tx pgx.Tx, tree *task.Tree, transitions []*taskv1.Transition) error {
	var answered []*taskv1.Task
	for _, transition := range transitions {
		if t := tree.Task(transition.Task); transition.To == taskv1.State_STATE_SUCCEEDED && t.ReusedView == 0 {
			answered = append(answered, t)
		}
	}
	slices.SortFunc(answered, func(a, b *taskv1.Task) int {
		return cmp.Or(strings.Compare(a.Contract, b.Contract), bytes.Compare(a.CompleteInput.Value, b.CompleteInput.Value))
	})
	for _, t := range answered {
		last := t.Attempts[len(t.Attempts)-1]
		by := &viewv1.Producer{Implementation: last.Implementation, Version: last.ImplementationVersion}
		if err := view.Offer(ctx, tx, t.Contract, t.ContractVersion, t.CompleteInput, t.Outcome.GetValue(), by, last.RetiredView); err != nil {
			return fmt.Errorf("save view of %s: %w", t.Id, err)
		}
	}
	return nil
}

// querier is the part of a pool or transaction that reads rows.
type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// loadTasks returns the tasks that the end of a SELECT statement chooses.
func loadTasks(ctx context.Context, db querier, which string, args ...any) ([]*taskv1.Task, error) {
	tasks, err := loadRecords[taskv1.Task](ctx, db, "SELECT record FROM tasks "+which, args...)
	if err != nil {
		return nil, fmt.Errorf("load tasks: %w", err)
	}
	return tasks, nil
}

func loadRecords[M any, P interface {
	*M
	proto.Message
}](ctx context.Context, db querier, sql string, args ...any) ([]P, error) {
	// Query reports its own failure through the rows it returns.
	rows, _ := db.Query(ctx, sql, args...)
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (P, error) {
		var record []byte
		err := row.Scan(&record)
		message := P(new(M))
		return message, errors.Join(err, decode(record, message))
	})
}

// decode reads a stored record into a message. A task may leave out a filled-in
// input that is the same as its input, and gets it back here.
func decode(record []byte, message proto.Message) error {
	err := proto.Unmarshal(record, message)
	if t, ok := message.(*taskv1.Task); ok && t.CompleteInputIsInput {
		t.CompleteInput, t.CompleteInputIsInput = proto.CloneOf(t.Input), false
	}
	return err
}

// encode returns the bytes that Denden stores for a message. Encoding fails
// only for text that is not UTF-8, which cannot arrive in a request.
func encode(message proto.Message) []byte {
	// A filled-in input that is the input is stored once.
	if t, ok := message.(*taskv1.Task); ok && t.CompleteInput != nil && proto.Equal(t.Input, t.CompleteInput) {
		filled := t.CompleteInput
		t.CompleteInput, t.CompleteInputIsInput = nil, true
		defer func() { t.CompleteInput, t.CompleteInputIsInput = filled, false }()
	}
	record, err := proto.MarshalOptions{Deterministic: true}.Marshal(message)
	if err != nil {
		panic(err)
	}
	return record
}

func optionalTime(t *timestamppb.Timestamp) *time.Time {
	if t == nil {
		return nil
	}
	at := t.AsTime()
	return &at
}

func deadline(t *taskv1.Task) *time.Time {
	if t.State != taskv1.State_STATE_RUNNING {
		return nil
	}
	return optionalTime(t.Attempts[len(t.Attempts)-1].Deadline)
}

// planWait is a candidate filter only. Avoid locking and decoding each
// postponed tree on every poll from every waiting plan.
func planWait(t *taskv1.Task) any {
	if !task.PlanWindow(t) {
		return nil
	}
	return task.PlanWaits(t)
}
