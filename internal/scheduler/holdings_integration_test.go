//go:build integration

package scheduler_test

import (
	"log/slog"
	"math"
	"testing"
	"time"

	"connectrpc.com/connect"

	"github.com/davecarr1024/denden/internal/scheduler"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

func TestTheHoldsOfRequestsAreRead(t *testing.T) {
	pool, log := dbtest.New(t), slog.New(slog.DiscardHandler)
	options := scheduler.Options{Lease: time.Minute, MonthlyBudget: math.MaxInt64, Human: func(string) bool { return false }}
	s := scheduler.NewService(pool, log, options)
	ctx := t.Context()
	if _, err := s.Submit(ctx, connect.NewRequest(tt.Look("rail").Request("job", nil))); err != nil {
		t.Fatal(err)
	}
	wentOn := func() time.Time {
		t.Helper()
		at, err := s.LetGoOn(ctx, "job")
		if err != nil {
			t.Fatal(err)
		}
		return at
	}

	if err := s.Hold(ctx, "job", 0, "ann"); err != nil {
		t.Fatal(err)
	}
	if at := wentOn(); !at.IsZero() {
		t.Errorf("a held request went on at %v", at)
	}
	first, err := s.Holding(ctx, "job")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.GoOn(ctx, "job", first.Number, "bob"); err != nil {
		t.Fatal(err)
	}
	if wentOn().IsZero() {
		t.Error("when the request went on is not known")
	}
	if err := s.Hold(ctx, "job", first.Number, "cat"); err != nil {
		t.Fatal(err)
	}

	holds, err := s.Holdings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	of := holds["job"]
	if len(holds) != 1 || len(of) != 2 || of[0].LiftedAt == nil || of[0].LiftedBy != "bob" || !of[1].Holds() || of[1].By != "cat" {
		t.Errorf("holds = %+v, want the lifted one and then the one that holds", holds)
	}

	broken := scheduler.NewService(dbtest.Breaking(t, pool, "FROM request_holds WHERE lifted_at"), log, options)
	if _, err := broken.Holdings(ctx); err == nil {
		t.Error("read holds that could not be read")
	}
	broken = scheduler.NewService(dbtest.Breaking(t, pool, "FROM request_holds WHERE root"), log, options)
	if _, err := broken.LetGoOn(ctx, "job"); err == nil {
		t.Error("read a hold that could not be read")
	}
}
