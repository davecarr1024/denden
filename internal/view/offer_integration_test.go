//go:build integration

package view_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/protobuf/proto"

	testingv1 "github.com/davecarr1024/denden/gen/denden/testing/v1"
	viewv1 "github.com/davecarr1024/denden/gen/denden/view/v1"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/view"
)

var adder = &viewv1.Producer{Implementation: "add", Version: "v1"}

// offerSum offers a total for the terms 1 and 2.
func offerSum(t *testing.T, pool *pgxpool.Pool, value, retiredView int64) {
	t.Helper()
	if err := view.Offer(t.Context(), pool, sum.Name, sum.Version, pack(t, terms(1, 2)), pack(t, total(value)), adder, retiredView); err != nil {
		t.Fatalf("offer %d: %v", value, err)
	}
}

func findSum(t *testing.T, pool *pgxpool.Pool) *viewv1.View {
	t.Helper()
	found, err := view.Find(t.Context(), pool, sum.Name, pack(t, terms(1, 2)))
	if err != nil {
		t.Fatalf("find: %v", err)
	}
	return found
}

func expectNoViews(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	var stored int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM views").Scan(&stored); err != nil || stored != 0 {
		t.Errorf("%d views are stored, %v; want none", stored, err)
	}
}

func TestAnOfferedValueIsFound(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	if found := findSum(t, pool); found != nil {
		t.Errorf("found {%v} before anything was offered", found)
	}

	offerSum(t, pool, 3, 0)
	offerSum(t, pool, 4, 0)

	found := findSum(t, pool)
	expectView(t, found, &viewv1.View{
		Id: found.GetId(), Contract: sum.Name, ContractVersion: 1, Input: pack(t, terms(1, 2)),
		Value: pack(t, total(3)), Producer: adder, StoredAt: found.GetStoredAt(),
	})
}

func TestARetiredViewMakesRoomForAnother(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	offerSum(t, pool, 4, 0)
	if _, err := pool.Exec(t.Context(), "UPDATE views SET retired_at = now(), retired_reason = 'wrong total'"); err != nil {
		t.Fatal(err)
	}
	retired := findSum(t, pool)
	if retired.GetRetirement().GetReason() != "wrong total" {
		t.Errorf("found {%v}, want the retired view and why it was retired", retired)
	}

	// Work that began before the retirement may have the same fault.
	offerSum(t, pool, 4, 0)
	if found := findSum(t, pool); !proto.Equal(found, retired) {
		t.Errorf("found {%v}, which was made before the retirement", found)
	}

	offerSum(t, pool, 3, retired.Id)

	if found := findSum(t, pool); !proto.Equal(found.GetValue(), pack(t, total(3))) {
		t.Errorf("found {%v}, want the new value", found)
	}

	// Having seen an earlier retirement is not enough: it must be the latest.
	if _, err := pool.Exec(t.Context(), "UPDATE views SET retired_at = now(), retired_reason = 'also wrong' WHERE retired_at IS NULL"); err != nil {
		t.Fatal(err)
	}
	replacement := findSum(t, pool)
	offerSum(t, pool, 5, retired.Id)
	if found := findSum(t, pool); !proto.Equal(found, replacement) {
		t.Errorf("found {%v}, want the retired replacement {%v}", found, replacement)
	}

	offerSum(t, pool, 5, replacement.GetId())

	if found := findSum(t, pool); found.GetRetirement() != nil || !proto.Equal(found.GetValue(), pack(t, total(5))) {
		t.Errorf("found {%v}, want a value that may be reused", found)
	}
}

func TestNothingIsStoredOrFoundWithoutAContractThatAllowsIt(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	for _, test := range []struct {
		name          string
		contract      string
		version       int32
		input, output proto.Message
	}{
		{"unknown contract", "no.such.Contract", 1, terms(1), total(1)},
		{"another version", sum.Name, 2, terms(1), total(1)},
		{"reuse is forbidden", roll.Name, roll.Version, &testingv1.RollRequest{Sides: 6}, &testingv1.RollResponse{Result: 4}},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := pack(t, test.input)
			if err := view.Offer(t.Context(), pool, test.contract, test.version, input, pack(t, test.output), adder, 0); err != nil {
				t.Errorf("offer: %v", err)
			}
			if found, err := view.Find(t.Context(), pool, test.contract, input); found != nil || err != nil {
				t.Errorf("found {%v}, %v; want nothing", found, err)
			}
			expectNoViews(t, pool)
		})
	}
}

func TestAnOfferBelongsToItsTransaction(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	changedMind := errors.New("changed my mind")

	err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
		input := pack(t, terms(1, 2))
		if err := view.Offer(t.Context(), tx, sum.Name, sum.Version, input, pack(t, total(3)), adder, 0); err != nil {
			return err
		}
		if found, err := view.Find(t.Context(), tx, sum.Name, input); found == nil || err != nil {
			t.Errorf("found {%v}, %v inside the transaction; want the offer", found, err)
		}
		return changedMind
	})

	if !errors.Is(err, changedMind) {
		t.Fatal(err)
	}
	expectNoViews(t, pool)
}

func TestFindAndOfferReportStorageFailures(t *testing.T) {
	t.Parallel()
	broken := dbtest.Breaking(t, dbtest.New(t), "views")
	input := pack(t, terms(1))
	if _, err := view.Find(t.Context(), broken, sum.Name, input); err == nil {
		t.Error("find succeeded without its storage")
	}
	if err := view.Offer(t.Context(), broken, sum.Name, sum.Version, input, pack(t, total(1)), adder, 0); err == nil {
		t.Error("offer succeeded without its storage")
	}
}
