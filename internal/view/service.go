// Package view stores values derived under a contract, so that they can be
// reused instead of computed again.
package view

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/timestamppb"

	viewv1 "github.com/davecarr1024/denden/gen/denden/view/v1"
	"github.com/davecarr1024/denden/internal/contract"
	"github.com/davecarr1024/denden/internal/postgres"
	"github.com/davecarr1024/denden/internal/rpcerr"
	"github.com/davecarr1024/denden/internal/value"
)

const columns = `id, contract, contract_version, input_type, input, value_type, value,
	implementation, implementation_version, stored_at, retired_at, coalesce(retired_reason, '')`

// Service implements ViewService on PostgreSQL.
type Service struct {
	pool *pgxpool.Pool
	log  *slog.Logger
}

// NewService returns a view service that stores its views through pool.
func NewService(pool *pgxpool.Pool, log *slog.Logger) *Service {
	return &Service{pool: pool, log: log}
}

// FindView looks for a value that may be reused for an input.
func (s *Service) FindView(ctx context.Context, req *connect.Request[viewv1.FindViewRequest]) (*connect.Response[viewv1.FindViewResponse], error) {
	d, input, err := parseQuestion(req.Msg)
	if err != nil {
		return nil, err
	}
	if !d.Reusable {
		return connect.NewResponse(&viewv1.FindViewResponse{Finding: viewv1.Finding_FINDING_NOT_ALLOWED}), nil
	}
	found, err := latest(ctx, s.pool, d, input)
	switch {
	case err != nil:
		return nil, rpcerr.Storage(ctx, s.log, "find view", err)
	case found == nil:
		return connect.NewResponse(&viewv1.FindViewResponse{Finding: viewv1.Finding_FINDING_NEVER_STORED}), nil
	case found.Retirement != nil:
		return connect.NewResponse(&viewv1.FindViewResponse{
			Finding: viewv1.Finding_FINDING_RETIRED, Retirement: found.Retirement,
		}), nil
	}
	return connect.NewResponse(&viewv1.FindViewResponse{Finding: viewv1.Finding_FINDING_REUSABLE, View: found}), nil
}

// PutView stores a value, unless another caller stored one first.
func (s *Service) PutView(ctx context.Context, req *connect.Request[viewv1.PutViewRequest]) (*connect.Response[viewv1.PutViewResponse], error) {
	d, input, err := parseQuestion(req.Msg)
	if err != nil {
		return nil, err
	}
	if !d.Reusable {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("contract %s does not allow reuse", d.Name))
	}
	output, err := d.CheckOutput(input, req.Msg.Value)
	if err != nil {
		return nil, rpcerr.Invalid("%w", err)
	}
	if by := req.Msg.GetProducer(); by.GetImplementation() == "" || by.GetVersion() == "" {
		return nil, rpcerr.Invalid("a view needs the implementation that produced it, and its version")
	}
	if err := value.CheckText("the producer", req.Msg.Producer.Implementation, req.Msg.Producer.Version); err != nil {
		return nil, rpcerr.Invalid("%w", err)
	}
	stored, existed, err := put(ctx, s.pool, d, input, output, req.Msg.Producer, req.Msg.RetiredView)
	if errors.Is(err, errWithdrawn) {
		return nil, connect.NewError(connect.CodeAborted, err)
	}
	if err != nil {
		return nil, rpcerr.Storage(ctx, s.log, "put view", err)
	}
	return connect.NewResponse(&viewv1.PutViewResponse{View: stored, Existed: existed}), nil
}

var errWithdrawn = errors.New("a matching view was retired since you looked: look again")

// put stores a value or returns the one that is already there. It returns
// errWithdrawn if a different matching view has been retired since the caller
// looked. A caller that saw no retirement passes zero.
func put(ctx context.Context, db database, d contract.Definition, input, output *anypb.Any, by *viewv1.Producer, retiredView int64) (v *viewv1.View, existed bool, err error) {
	question := fingerprint(d, input)
	err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		// The no-op update locks an existing row and makes the statement return
		// it, so the answer is right even if that view is being retired at the
		// same moment. Only a row that was just inserted has no xmax.
		rows, _ := tx.Query(ctx, `
			INSERT INTO views (contract, contract_version, fingerprint, input_type, input,
				value_type, value, implementation, implementation_version)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			ON CONFLICT (fingerprint) WHERE retired_at IS NULL DO UPDATE SET fingerprint = excluded.fingerprint
			RETURNING `+columns+`, xmax <> 0`,
			d.Name, d.Version, question, input.MessageName(), value.ToStored(input),
			output.MessageName(), value.ToStored(output), by.Implementation, by.Version)
		v, err = pgx.CollectExactlyOneRow(rows, func(row pgx.CollectableRow) (*viewv1.View, error) { return scan(row, &existed) })
		if err != nil || existed {
			return err
		}
		// The insert may have waited for a retirement, which only a new
		// statement is sure to see.
		var latest int64
		err = tx.QueryRow(ctx, `
			SELECT coalesce(max(id), 0) FROM views
			WHERE fingerprint = $1 AND retired_at IS NOT NULL`, question).Scan(&latest)
		if err == nil && latest != retiredView {
			err = errWithdrawn
		}
		return err
	})
	return v, existed, err
}

// RetireView stops a view from being reused.
func (s *Service) RetireView(ctx context.Context, req *connect.Request[viewv1.RetireViewRequest]) (*connect.Response[viewv1.RetireViewResponse], error) {
	if req.Msg.Reason == "" {
		return nil, rpcerr.Invalid("retiring a view needs a reason")
	}
	if err := value.CheckText("the reason", req.Msg.Reason); err != nil {
		return nil, rpcerr.Invalid("%w", err)
	}
	retired, err := one(ctx, s.pool, `
		UPDATE views SET retired_at = coalesce(retired_at, now()), retired_reason = coalesce(retired_reason, $2)
		WHERE id = $1 RETURNING `+columns, req.Msg.Id, req.Msg.Reason)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, noView(req.Msg.Id)
	}
	if err != nil {
		return nil, rpcerr.Storage(ctx, s.log, "retire view", err)
	}
	return connect.NewResponse(&viewv1.RetireViewResponse{View: retired}), nil
}

// GetView returns one view, even if it is retired.
func (s *Service) GetView(ctx context.Context, req *connect.Request[viewv1.GetViewRequest]) (*connect.Response[viewv1.GetViewResponse], error) {
	response := &viewv1.GetViewResponse{}
	err := postgres.Read(ctx, s.pool, func(tx pgx.Tx, at time.Time) (err error) {
		response.ReadAt = timestamppb.New(at)
		response.View, err = one(ctx, tx, `SELECT `+columns+` FROM views WHERE id = $1`, req.Msg.Id)
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, noView(req.Msg.Id)
	}
	if err != nil {
		return nil, rpcerr.Storage(ctx, s.log, "get view", err)
	}
	return connect.NewResponse(response), nil
}

func noView(id int64) error {
	return connect.NewError(connect.CodeNotFound, fmt.Errorf("no view %d", id))
}

// ListViews describes the views of one contract or of all, newest first.
func (s *Service) ListViews(ctx context.Context, req *connect.Request[viewv1.ListViewsRequest]) (*connect.Response[viewv1.ListViewsResponse], error) {
	if err := value.CheckText("the contract", req.Msg.Contract); err != nil {
		return nil, rpcerr.Invalid("%w", err)
	}
	if req.Msg.Limit < 0 {
		return nil, rpcerr.Invalid("the limit must not be negative")
	}
	response := &viewv1.ListViewsResponse{}
	err := postgres.Read(ctx, s.pool, func(tx pgx.Tx, at time.Time) (err error) {
		response.ReadAt = timestamppb.New(at)
		// Query reports its own failure through the rows it returns.
		rows, _ := tx.Query(ctx, `
			SELECT id, contract, contract_version, implementation, implementation_version, stored_at, retired_at, coalesce(retired_reason, '')
			FROM views WHERE $1 = '' OR contract = $1 ORDER BY id DESC LIMIT nullif($2::integer, 0)`, req.Msg.Contract, req.Msg.Limit)
		response.Views, err = pgx.CollectRows(rows, summary)
		return errors.Join(err, tx.QueryRow(ctx, "SELECT count(*) FROM views WHERE $1 = '' OR contract = $1", req.Msg.Contract).Scan(&response.Total))
	})
	if err != nil {
		return nil, rpcerr.Storage(ctx, s.log, "list views", err)
	}
	return connect.NewResponse(response), nil
}

func summary(row pgx.CollectableRow) (*viewv1.ViewSummary, error) {
	v := &viewv1.ViewSummary{Producer: &viewv1.Producer{}}
	var stored time.Time
	var retired *time.Time
	var reason string
	err := row.Scan(&v.Id, &v.Contract, &v.ContractVersion, &v.Producer.Implementation, &v.Producer.Version, &stored, &retired, &reason)
	v.StoredAt, v.Retirement = timestamppb.New(stored), retirement(v.Id, retired, reason)
	return v, err
}

// database is a pool or a transaction.
type database interface {
	Begin(ctx context.Context) (pgx.Tx, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

func one(ctx context.Context, db database, sql string, args ...any) (*viewv1.View, error) {
	rows, _ := db.Query(ctx, sql, args...)
	return pgx.CollectExactlyOneRow(rows, func(row pgx.CollectableRow) (*viewv1.View, error) { return scan(row) })
}

// scan reads the columns of a view, and any that follow them into more.
func scan(row pgx.CollectableRow, more ...any) (*viewv1.View, error) {
	v := &viewv1.View{Producer: &viewv1.Producer{}}
	var inputType, valueType, reason string
	var input, output []byte
	var stored time.Time
	var retired *time.Time
	err := row.Scan(append([]any{
		&v.Id, &v.Contract, &v.ContractVersion, &inputType, &input, &valueType, &output,
		&v.Producer.Implementation, &v.Producer.Version, &stored, &retired, &reason,
	}, more...)...)
	v.Input, v.Value = value.FromStored(inputType, input), value.FromStored(valueType, output)
	v.StoredAt, v.Retirement = timestamppb.New(stored), retirement(v.Id, retired, reason)
	return v, err
}

// retirement returns nil for a view that has not been retired.
func retirement(view int64, at *time.Time, reason string) *viewv1.Retirement {
	if at == nil {
		return nil
	}
	return &viewv1.Retirement{View: view, Reason: reason, RetiredAt: timestamppb.New(*at)}
}

// question is what finding and storing a view have in common.
type question interface {
	GetContract() string
	GetContractVersion() int32
	GetInput() *anypb.Any
}

// parseQuestion finds the contract and checks its version and input.
func parseQuestion(q question) (contract.Definition, *anypb.Any, error) {
	d, err := contract.Find(q.GetContract())
	if err != nil {
		return d, nil, rpcerr.Invalid("%w", err)
	}
	if q.GetContractVersion() != d.Version {
		return d, nil, connect.NewError(connect.CodeFailedPrecondition,
			fmt.Errorf("this server has version %d of %s, not %d", d.Version, d.Name, q.GetContractVersion()))
	}
	input, err := d.CheckInput(q.GetInput())
	if err != nil {
		return d, nil, rpcerr.Invalid("%w", err)
	}
	return d, input, nil
}

// reusable returns a contract, and whether this program has it and its values
// may be reused.
func reusable(name string) (contract.Definition, bool) {
	d, err := contract.Find(name)
	return d, err == nil && d.Reusable
}

// Find returns the view that may be reused for a canonical input, or else the
// latest retired one, or else nil. It is for code that already holds a
// transaction.
func Find(ctx context.Context, db database, name string, input *anypb.Any) (*viewv1.View, error) {
	d, ok := reusable(name)
	if !ok {
		return nil, nil
	}
	return latest(ctx, db, d, input)
}

func latest(ctx context.Context, db database, d contract.Definition, input *anypb.Any) (*viewv1.View, error) {
	// A reusable view sorts before every retired one.
	found, err := one(ctx, db, `SELECT `+columns+` FROM views WHERE fingerprint = $1
		ORDER BY retired_at IS NOT NULL, id DESC LIMIT 1`, fingerprint(d, input))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return found, err
}

// Offer stores a canonical value for reuse, if its contract allows that and no
// view answers the same question yet. It stores nothing for a version of a
// contract that this program does not have, or if a matching view was retired
// since the work began, because the new value may have the same fault.
func Offer(ctx context.Context, db database, name string, version int32, input, output *anypb.Any, by *viewv1.Producer, retiredView int64) error {
	d, ok := reusable(name)
	if !ok || d.Version != version {
		return nil
	}
	_, _, err := put(ctx, db, d, input, output, by, retiredView)
	if errors.Is(err, errWithdrawn) {
		return nil
	}
	return err
}
