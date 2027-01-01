// Package scheduler makes the task rules durable and distributed. Any number of
// servers may run it at once: PostgreSQL holds all state and settles races.
package scheduler

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/rpcerr"
	"github.com/davecarr1024/denden/internal/task"
	"github.com/davecarr1024/denden/internal/value"
)

// maxIDLength is more than any ID that the rules allow, and less than
// PostgreSQL refuses to index.
const maxIDLength = 1000

// Service implements TaskService on PostgreSQL.
type Service struct {
	pool  *pgxpool.Pool
	log   *slog.Logger
	lease time.Duration
	human func(contract string) bool
	// monthlyBudget is what all trees together may spend in a calendar month.
	monthlyBudget int64
	routes        map[string][]string
	busyWait      time.Duration
	standIns      []string
	spares        func(task func(string) *taskv1.Task, t *taskv1.Task) bool
	disabled      []string
	paid          []string
	// kept spares readings the records that have not changed.
	kept *recordCache
}

// Options are the scheduler's settings.
type Options struct {
	// Lease is how long an attempt has before it must renew.
	Lease time.Duration
	// Human reports whether a contract is fulfilled by a person.
	Human func(contract string) bool
	// MonthlyBudget is the most that all tasks together may spend in a calendar
	// month, in millionths of a dollar. Zero allows no paid attempt.
	MonthlyBudget int64
	// Disabled lists plans whose registrations are turned off. Ordinary
	// offers such as review still run. Unlisted custom quotas keep working.
	Disabled []string
	// Paid lists the contracts that no implementation does for nothing. Only
	// their tasks end once the cap can no longer pay for them.
	Paid []string
	// Routes lists the plans compared for each shared contract, in tie-break
	// order. With just one plan, normal postponement applies.
	Routes map[string][]string
	// StandIns are the routed contracts whose first plan does the work unless it is
	// verifiably used up. Otherwise plans rank by what is left of
	// them, as plans.Left says.
	StandIns []string
	// Spares says whether a task of a stand-in contract may be kept off its first plan
	// while that one is heading to run out. It is then routed like any other work. Task
	// looks up a task of the same request. Nil means never.
	Spares func(task func(string) *taskv1.Task, t *taskv1.Task) bool
	// BusyWait is how long a ready task waits for a busy plan, rather than go to
	// one that runs out before its reset. Zero means a quarter of an hour.
	BusyWait time.Duration
}

// NewService returns a scheduler that stores its tasks through pool.
func NewService(pool *pgxpool.Pool, log *slog.Logger, options Options) *Service {
	return &Service{
		busyWait: cmp.Or(options.BusyWait, busyWait),
		kept:     newRecordCache(),
		pool:     pool, log: log, lease: options.Lease, human: options.Human,
		monthlyBudget: options.MonthlyBudget, routes: options.Routes, standIns: options.StandIns, spares: options.Spares, disabled: options.Disabled, paid: options.Paid,
	}
}

// do applies a command and turns failures into errors for the caller.
func (s *Service) do(ctx context.Context, action, id string, command task.Command) (*task.Tree, error) {
	return s.doSeeing(ctx, action, id, command, nil)
}

// doSeeing is do, with what one request for work has seen of the month so far.
func (s *Service) doSeeing(ctx context.Context, action, id string, command task.Command, seen *monthSeen) (*task.Tree, error) {
	if err := value.CheckText("the task ID", id); err != nil {
		return nil, rpcerr.Invalid("%w", err)
	}
	if len(id) > maxIDLength {
		return nil, rpcerr.Invalid("a task ID has at most %d bytes", maxIDLength)
	}
	tree, err := s.change(ctx, task.Root(id), command, seen)
	var refusal *task.Refusal
	if errors.As(err, &refusal) {
		failure := connect.NewError(codes[refusal.Kind], refusal)
		if refusal == task.QuestionTaken {
			detail, _ := connect.NewErrorDetail(&taskv1.OpenQuestionConflict{}) // An empty message always marshals.
			failure.AddDetail(detail)
		}
		return nil, failure
	}
	if err != nil {
		return nil, rpcerr.Storage(ctx, s.log.With("task", id), action, err)
	}
	return tree, nil
}

var codes = map[task.Kind]connect.Code{
	task.Invalid:   connect.CodeInvalidArgument,
	task.NotFound:  connect.CodeNotFound,
	task.Conflict:  connect.CodeFailedPrecondition,
	task.Elsewhere: connect.CodeAborted,
}

// Submit adds a task.
func (s *Service) Submit(ctx context.Context, req *connect.Request[taskv1.SubmitRequest]) (*connect.Response[taskv1.SubmitResponse], error) {
	command := task.Submit{Request: req.Msg}
	tree, err := s.do(ctx, "submit", command.ID(), command)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&taskv1.SubmitResponse{Task: tree.Task(command.ID())}), nil
}

// Get returns a task as it is now.
func (s *Service) Get(ctx context.Context, req *connect.Request[taskv1.GetRequest]) (*connect.Response[taskv1.GetResponse], error) {
	tasks, readAt, err := s.load(ctx, "get", true, "WHERE id = $1 ORDER BY position", req.Msg.Id)
	if err != nil {
		return nil, err
	}
	if len(tasks) == 0 {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("no task %q", req.Msg.Id))
	}
	return connect.NewResponse(&taskv1.GetResponse{Task: tasks[0], ReadAt: readAt}), nil
}

// List returns matching tasks, oldest first unless the request says otherwise.
func (s *Service) List(ctx context.Context, req *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	if req.Msg.Limit < 0 {
		return nil, rpcerr.Invalid("the limit must not be negative")
	}
	if _, known := taskv1.Progress_name[int32(req.Msg.Progress)]; !known {
		return nil, rpcerr.Invalid("this server does not know progress %d", req.Msg.Progress)
	}
	if err := value.CheckText("the start of an ID", req.Msg.IdPrefix); err != nil {
		return nil, rpcerr.Invalid("%w", err)
	}
	// Any other list can need more than is kept, and would push out what pages use.
	keep := req.Msg.Root != "" || req.Msg.Roots || req.Msg.WaitingForPerson
	tasks, readAt, err := s.load(ctx, "list", keep, `
		WHERE ($1 = '' OR root = $1) AND ($2 = 0 OR state = $2)
			AND (NOT $3 OR (human AND state = $4)) AND (NOT $5 OR id = root)
			AND ($6 = 0 OR ($6 = $7) = (state IN ($8, $9, $10))) AND starts_with(id, $13)
		ORDER BY CASE WHEN $11 THEN -(SELECT max(number) FROM transitions WHERE transitions.root = tasks.root) END, position
		LIMIT nullif($12::integer, 0)`,
		req.Msg.Root, int32(req.Msg.State), req.Msg.WaitingForPerson, int32(taskv1.State_STATE_READY), req.Msg.Roots,
		int32(req.Msg.Progress), int32(taskv1.Progress_PROGRESS_ENDED),
		int32(taskv1.State_STATE_SUCCEEDED), int32(taskv1.State_STATE_FAILED), int32(taskv1.State_STATE_CANCELLED),
		req.Msg.LastChangedFirst, req.Msg.Limit, req.Msg.IdPrefix)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&taskv1.ListResponse{Tasks: tasks, ReadAt: readAt}), nil
}

// load returns tasks, and the time when they were read. If keep is true, it uses
// and adds to the records that are kept.
func (s *Service) load(ctx context.Context, action string, keep bool, which, id string, args ...any) ([]*taskv1.Task, *timestamppb.Timestamp, error) {
	if err := value.CheckText("the task ID", id); err != nil {
		return nil, nil, rpcerr.Invalid("%w", err)
	}
	var tasks []*taskv1.Task
	var readAt time.Time
	// At this level, everything is read as it was at the first statement.
	snapshot := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
	err := pgx.BeginTxFunc(ctx, s.pool, snapshot, func(tx pgx.Tx) error {
		var stalled []string
		// Naming the states, which are the only ones that stall, lets it use an index.
		var started time.Time
		err := tx.QueryRow(ctx, "SELECT clock_timestamp(), pg_postmaster_start_time(), array(SELECT id FROM tasks WHERE state IN ($1, $2) AND stalled)",
			int32(taskv1.State_STATE_BLOCKED), int32(taskv1.State_STATE_HANDED_OFF)).Scan(&readAt, &started, &stalled)
		if err == nil {
			all := append([]any{id}, args...)
			if keep {
				tasks, err = s.kept.load(ctx, tx, started, which, all...)
			} else {
				tasks, err = loadTasks(ctx, tx, which, all...)
			}
		}
		var left int64
		if err == nil {
			left, err = s.monthLeft(ctx, tx, tasks, readAt)
		}
		explain(tasks, stalled, left)
		return err
	})
	if err != nil {
		return nil, nil, rpcerr.Storage(ctx, s.log, action, err)
	}
	return tasks, timestamppb.New(readAt), nil
}

// monthLeft returns what is left of the month's budget, if any of the tasks was
// held by it, because only then does it matter.
func (s *Service) monthLeft(ctx context.Context, tx pgx.Tx, tasks []*taskv1.Task, now time.Time) (int64, error) {
	if s.monthlyBudget == 0 || !slices.ContainsFunc(tasks, func(t *taskv1.Task) bool { return t.MonthlyHeldMicrodollars > 0 }) {
		return 0, nil
	}
	spent, err := committedSince(ctx, tx, "", task.MonthStart(now))
	return s.monthlyBudget - spent, err
}

// explain fills in what readers may know about why tasks wait, and leaves out
// what is no longer true because a server without the field moved a task on.
func explain(tasks []*taskv1.Task, stalled []string, monthLeft int64) {
	for _, t := range tasks {
		t.Stalled = slices.Contains(stalled, t.Id)
		if t.State != taskv1.State_STATE_READY {
			t.UnaffordableMicrodollars, t.UnaffordableSince, t.MonthlyHeldMicrodollars = 0, nil, 0
			continue
		}
		if t.MonthlyHeldMicrodollars <= monthLeft {
			t.MonthlyHeldMicrodollars = 0 // A new month, or a higher budget.
		}
		// This server can neither hand out such a task nor accept an answer to it.
		t.Stalled = !contract.Takes(t.Contract, t.ContractVersion)
	}
}

// History returns every transition of a root task and its descendants.
func (s *Service) History(ctx context.Context, req *connect.Request[taskv1.HistoryRequest]) (*connect.Response[taskv1.HistoryResponse], error) {
	if err := value.CheckText("the task ID", req.Msg.Root); err != nil {
		return nil, rpcerr.Invalid("%w", err)
	}
	transitions, err := loadRecords[taskv1.Transition](ctx, s.pool,
		"SELECT record FROM transitions WHERE root = $1 ORDER BY number", req.Msg.Root)
	if err != nil {
		return nil, rpcerr.Storage(ctx, s.log, "history", err)
	}
	if len(transitions) == 0 {
		return nil, connect.NewError(connect.CodeNotFound, fmt.Errorf("no root task %q", req.Msg.Root))
	}
	return connect.NewResponse(&taskv1.HistoryResponse{Transitions: transitions}), nil
}

// Cancel stops a task and everything below it.
func (s *Service) Cancel(ctx context.Context, req *connect.Request[taskv1.CancelRequest]) (*connect.Response[taskv1.CancelResponse], error) {
	tree, err := s.do(ctx, "cancel", req.Msg.Id, task.Cancel{Task: req.Msg.Id, Reason: req.Msg.Reason})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&taskv1.CancelResponse{Task: tree.Task(req.Msg.Id)}), nil
}

// Answer fulfils a task that waits for a person.
func (s *Service) Answer(ctx context.Context, req *connect.Request[taskv1.AnswerRequest]) (*connect.Response[taskv1.AnswerResponse], error) {
	tree, err := s.do(ctx, "answer", req.Msg.Id, task.Answer{Task: req.Msg.Id, By: req.Msg.By, ContractVersion: req.Msg.ContractVersion, Value: req.Msg.Value})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&taskv1.AnswerResponse{Task: tree.Task(req.Msg.Id)}), nil
}

// Claim first considers ordinary work. A registration also advertises
// availability to other schedulers, even when there are no tasks yet.
func (s *Service) Claim(ctx context.Context, req *connect.Request[taskv1.ClaimRequest]) (*connect.Response[taskv1.ClaimResponse], error) {
	contracts, versions := []string{}, []int32{}
	texts := []string{req.Msg.Worker}
	offers := slices.DeleteFunc(slices.Clone(req.Msg.Offers), func(o *taskv1.Offer) bool {
		return len(s.routes[o.GetContract()]) > 0 && slices.Contains(s.disabled, o.Quota) || s.uninvited(o)
	})
	ordinary := len(offers)
	for _, offer := range req.Msg.Registrations {
		if plans := s.routes[offer.GetContract()]; len(plans) > 0 && !slices.Contains(s.disabled, offer.Quota) && !s.uninvited(offer) {
			offers = append(offers, offer)
		}
	}
	// Whether each offer is routed, and the same again for each version that it takes.
	var routed, routedVersions []bool
	var quotas []string
	var numbers []int32
	for i, offer := range offers {
		routed = append(routed, s.routed(offer.Contract, offer.Quota))
		// A worker of the current version also looks for tasks of older ones that
		// this program still takes.
		taken := []int32{offer.ContractVersion}
		if d, err := contract.Find(offer.Contract); err == nil && d.Version == offer.ContractVersion {
			taken = append(taken, d.Older()...)
		}
		for _, version := range taken {
			contracts, versions = append(contracts, offer.Contract), append(versions, version)
			quotas = append(quotas, offer.Quota)
			routedVersions = append(routedVersions, routed[i])
			numbers = append(numbers, int32(i+1)) // #nosec G115 -- a request holds few offers.
		}
		// A view of the value will name the implementation.
		texts = append(texts, offer.Contract, offer.Implementation, offer.ImplementationVersion, offer.Quota)
	}
	if err := value.CheckText("the offer", texts...); err != nil {
		return nil, rpcerr.Invalid("%w", err)
	}
	// This only looks for candidates. Another worker may take one first, or it
	// may be held by its budget, which the rules decide under the tree's lock.
	// Query reports its own failure through the rows it returns.
	rows, _ := s.pool.Query(ctx, `
		SELECT id, number FROM tasks JOIN unnest($2::text[], $3::integer[], $4::boolean[], $5::text[], $7::integer[])
		AS offers (contract, contract_version, routed, quota, number) USING (contract, contract_version)
		-- Only to spare the work. Each claim asks again, in its own transaction.
		WHERE state=$1 AND NOT human AND (SELECT stopped FROM stop) IS NOT TRUE AND CASE WHEN routed AND plan_wait IS NOT NULL
            THEN coalesce((plan_wait ->> quota)::timestamptz <= clock_timestamp(), true)
            ELSE coalesce(not_before <= clock_timestamp(), true) END
			AND NOT EXISTS (SELECT FROM request_holds h WHERE h.root = tasks.root AND h.lifted_at IS NULL)
		ORDER BY (number > $6), position, number`,
		int32(taskv1.State_STATE_READY), contracts, versions, routedVersions, quotas, ordinary, numbers)
	type candidate struct {
		ID    string
		Offer int // Counted from 1.
	}
	candidates, err := pgx.CollectRows(rows, pgx.RowToStructByPos[candidate])
	if err != nil {
		return nil, rpcerr.Storage(ctx, s.log, "look for work", err)
	}
	var failure error // One tree that cannot be read must not hold up the others.
	var seen monthSeen
	var unpaid []string           // Tasks of a paid contract that an offer was too dear for.
	tooDear := map[string]int64{} // A price that was too dear for each of them.
	untried := map[string]bool{}  // Tasks that an offer may yet take.
	for i, c := range candidates {
		offer := offers[c.Offer-1]
		tree, err := s.doSeeing(ctx, "claim", c.ID, task.Claim{Task: c.ID, Worker: req.Msg.Worker, Offer: offer, Routed: routed[c.Offer-1]}, &seen)
		switch connect.CodeOf(err) {
		case connect.CodeUnavailable:
			failure = err
			untried[c.ID] = true
			continue
		case connect.CodeFailedPrecondition:
			if errors.Is(err, task.ErrUnaffordable) && slices.Contains(s.paid, offer.Contract) {
				unpaid = append(unpaid, c.ID)
				tooDear[c.ID] = offer.MaxMicrodollars
			}
			continue
		}
		if err != nil {
			return nil, err
		}
		claimed := tree.Task(c.ID)
		// A cheaper offer that this request has not tried yet may still take a task.
		for _, rest := range candidates[i+1:] {
			if offers[rest.Offer-1].MaxMicrodollars < tooDear[rest.ID] {
				untried[rest.ID] = true
			}
		}
		// Ending a task of the claimed one's own request could cancel what was just
		// claimed, so the next look does that. A failure is logged, and the claim
		// has been made all the same.
		others := slices.DeleteFunc(unpaid, func(id string) bool { return task.Root(id) == task.Root(claimed.Id) })
		_ = s.giveUp(ctx, others, untried)
		return connect.NewResponse(&taskv1.ClaimResponse{
			Task:          claimed,
			Lease:         &taskv1.Lease{Task: claimed.Id, Attempt: int32(len(claimed.Attempts))},
			LeaseDuration: durationpb.New(s.lease),
		}), nil
	}
	// Only now, so that no other offer of this request could still have taken it.
	if err := s.giveUp(ctx, unpaid, untried); err != nil {
		failure = err
	}
	if failure != nil {
		return nil, failure
	}
	// Only an idle worker advertises capacity. A busy reviewer must not
	// repeatedly win work it cannot take.
	for i, offer := range offers {
		if routed[i] {
			if err := s.register(ctx, offer); err != nil {
				return nil, rpcerr.Storage(ctx, s.log, "register implementation", err)
			}
		}
	}
	return connect.NewResponse(&taskv1.ClaimResponse{}), nil
}

// giveUp ends those of the tasks that can never be paid for, and say why, except
// the ones that an offer may yet take. It returns the last failure of storage.
func (s *Service) giveUp(ctx context.Context, ids []string, untried map[string]bool) error {
	var failure error
	for _, id := range ids {
		if untried[id] {
			continue
		}
		if _, err := s.do(ctx, "give up", id, task.GiveUp{Task: id}); connect.CodeOf(err) == connect.CodeUnavailable {
			failure = err
		}
	}
	return failure
}

// Renew gives an attempt more time.
func (s *Service) Renew(ctx context.Context, req *connect.Request[taskv1.RenewRequest]) (*connect.Response[taskv1.RenewResponse], error) {
	if _, err := s.do(ctx, "renew", req.Msg.GetLease().GetTask(), task.Renew{Lease: req.Msg.Lease}); err != nil {
		return nil, err
	}
	return connect.NewResponse(&taskv1.RenewResponse{LeaseDuration: durationpb.New(s.lease)}), nil
}

// Finish ends an attempt with its result.
func (s *Service) Finish(ctx context.Context, req *connect.Request[taskv1.FinishRequest]) (*connect.Response[taskv1.FinishResponse], error) {
	id := req.Msg.GetLease().GetTask()
	tree, err := s.do(ctx, "finish", id, task.Finish{Request: req.Msg, Routed: s.routed})
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&taskv1.FinishResponse{Task: tree.Task(id)}), nil
}

// ReportUsage records what an attempt cost.
func (s *Service) ReportUsage(ctx context.Context, req *connect.Request[taskv1.ReportUsageRequest]) (*connect.Response[taskv1.ReportUsageResponse], error) {
	command := task.ReportUsage{Lease: req.Msg.Lease, Usage: req.Msg.Usage}
	if _, err := s.do(ctx, "report usage", req.Msg.GetLease().GetTask(), command); err != nil {
		return nil, err
	}
	return connect.NewResponse(&taskv1.ReportUsageResponse{}), nil
}

// ExpireLeases ends attempts that ran out of time, which frees their tasks even
// if nobody asks about them, and questions that lapsed. It also goes on with tasks that a server with
// another version of their contract had to leave. Every server does this. Doing
// it twice is harmless.
func (s *Service) ExpireLeases(ctx context.Context) error {
	// Query reports its own failure through the rows it returns.
	rows, _ := s.pool.Query(ctx, `
		SELECT DISTINCT root, CASE WHEN stalled THEN contract ELSE '' END, contract_version FROM tasks
		WHERE (state IN ($1, $4) AND deadline <= clock_timestamp()) OR (state IN ($2, $3) AND stalled)`,
		int32(taskv1.State_STATE_RUNNING), int32(taskv1.State_STATE_BLOCKED), int32(taskv1.State_STATE_HANDED_OFF),
		int32(taskv1.State_STATE_READY))
	type waiting struct {
		Root, Stalled string // Stalled is the contract that some server lacked.
		Version       int32
	}
	found, err := pgx.CollectRows(rows, pgx.RowToStructByPos[waiting])
	if err != nil {
		return fmt.Errorf("look for expired leases: %w", err)
	}
	roots := map[string]bool{}
	for _, w := range found {
		if w.Stalled == "" || contract.Takes(w.Stalled, w.Version) {
			roots[w.Root] = true
		}
	}
	var failures []error // One tree that cannot be read must not hold up the others.
	for root := range roots {
		if _, err := s.change(ctx, root, task.Expire{}, nil); err != nil {
			failures = append(failures, fmt.Errorf("expire leases of %s: %w", root, err))
		}
	}
	return errors.Join(failures...)
}

// Watch expires leases at every interval until ctx ends.
func (s *Service) Watch(ctx context.Context, interval time.Duration) {
	for {
		if err := s.ExpireLeases(ctx); err != nil && ctx.Err() == nil {
			s.log.WarnContext(ctx, "expiring leases failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}
