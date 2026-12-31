// Package plans keeps how much of each subscription plan is used.
package plans

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"

	planv1 "github.com/davecarr1024/denden/gen/denden/plan/v1"
	"github.com/davecarr1024/denden/internal/postgres"
	"github.com/davecarr1024/denden/internal/rpcerr"
	"github.com/davecarr1024/denden/internal/value"
)

// Bounds on a reading, far above what any provider reports.
const (
	maxName    = 100
	maxWindows = 20
)

// Service is the PlanService of a server.
type Service struct {
	pool *pgxpool.Pool
	log  *slog.Logger
}

// NewService returns a service that keeps readings in the database.
func NewService(pool *pgxpool.Pool, log *slog.Logger) *Service {
	return &Service{pool: pool, log: log}
}

func check(r *planv1.Reading) error {
	names := []string{r.GetPlan()}
	for _, w := range r.GetWindows() {
		names = append(names, w.GetName())
		if w.UsedPercent < 0 || w.UsedPercent > 100 {
			return errors.New("a window is from 0 to 100 percent used")
		}
		if w.ResetsAt != nil && w.ResetsAt.CheckValid() != nil {
			return errors.New("a window resets at a time that is not one")
		}
	}
	for _, name := range names {
		if name == "" || len(name) > maxName {
			return errors.New("a plan and each window need a name of at most 100 bytes")
		}
	}
	switch {
	case len(r.GetWindows()) == 0 || len(r.GetWindows()) > maxWindows:
		return errors.New("a reading has from 1 to 20 windows")
	case r.StopPercent < 1 || r.StopPercent > 100:
		return errors.New("a plan stops at 1 to 100 percent")
	case r.ReadAt.CheckValid() != nil:
		return errors.New("a reading needs the time at which it was read")
	}
	return value.CheckText("a name", names...)
}

// ReportReading stores a reading, unless a later one of the plan is stored.
func (s *Service) ReportReading(ctx context.Context, req *connect.Request[planv1.ReportReadingRequest]) (*connect.Response[planv1.ReportReadingResponse], error) {
	r := req.Msg.GetReading()
	if err := check(r); err != nil {
		return nil, rpcerr.Invalid("%w", err)
	}
	// Writing a list of checked messages cannot fail.
	windows, _ := protojson.Marshal(&planv1.Reading{Windows: r.Windows})
	// A time ahead of the database's would keep every later reading out.
	_, err := s.pool.Exec(ctx, `
		INSERT INTO plan_readings AS stored (plan, read_at, stop_percent, windows)
		VALUES ($1, LEAST($2, clock_timestamp()), $3, $4::jsonb -> 'windows')
		ON CONFLICT (plan) DO UPDATE
		SET read_at = excluded.read_at, stop_percent = excluded.stop_percent, windows = excluded.windows
		WHERE stored.read_at < excluded.read_at`, r.Plan, r.ReadAt.AsTime(), r.StopPercent, string(windows))
	if err != nil {
		return nil, rpcerr.Storage(ctx, s.log, "report a plan's reading", err)
	}
	return connect.NewResponse(&planv1.ReportReadingResponse{}), nil
}

// ListReadings returns the latest reading of each plan.
func (s *Service) ListReadings(ctx context.Context, _ *connect.Request[planv1.ListReadingsRequest]) (*connect.Response[planv1.ListReadingsResponse], error) {
	response := &planv1.ListReadingsResponse{}
	err := postgres.Read(ctx, s.pool, func(tx pgx.Tx, at time.Time) (err error) {
		response.ReadAt = timestamppb.New(at)
		response.Readings, err = latest(ctx, tx)
		return err
	})
	if err != nil {
		return nil, rpcerr.Storage(ctx, s.log, "list plans' readings", err)
	}
	return connect.NewResponse(response), nil
}

// Latest returns the latest reading of each plan, for a caller within the server.
func (s *Service) Latest(ctx context.Context) ([]*planv1.Reading, error) { return latest(ctx, s.pool) }

func latest(ctx context.Context, from interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}) ([]*planv1.Reading, error) {
	// Query reports its own failure through the rows it returns.
	rows, _ := from.Query(ctx, `
		SELECT plan, read_at, stop_percent, jsonb_build_object('windows', windows)::text
		FROM plan_readings ORDER BY plan`)
	return pgx.CollectRows(rows, reading)
}

func reading(row pgx.CollectableRow) (*planv1.Reading, error) {
	var plan, windows string
	var at time.Time
	var stop int32
	err := row.Scan(&plan, &at, &stop, &windows)
	r := &planv1.Reading{}
	// A newer server may have stored more about a window than this one knows.
	err = errors.Join(err, protojson.UnmarshalOptions{DiscardUnknown: true}.Unmarshal([]byte(windows), r))
	r.Plan, r.ReadAt, r.StopPercent = plan, timestamppb.New(at), stop
	return r, err
}
