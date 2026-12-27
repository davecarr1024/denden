//go:build integration

package view_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	testingv1 "github.com/davecarr1024/denden/gen/denden/testing/v1"
	"github.com/davecarr1024/denden/gen/denden/view/v1/viewv1connect"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/knowledgetest"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	"github.com/davecarr1024/denden/internal/view"
)

type sumAnswer = view.Answer[*testingv1.SumResponse]

func getSum(t *testing.T, views viewv1connect.ViewServiceClient, input *testingv1.SumRequest) sumAnswer {
	t.Helper()
	answer, err := view.Get(t.Context(), views, sum, add, input)
	if err != nil {
		t.Fatal(err)
	}
	return answer
}

func expectComputed(t *testing.T, got sumAnswer, want int64, why string) {
	t.Helper()
	if got.Reused || got.Value.Total != want || got.Why != why {
		t.Errorf("answer is %+v, want %d computed because %s", got, want, why)
	}
}

func expectReused(t *testing.T, got sumAnswer, want, id int64) {
	t.Helper()
	if why := fmt.Sprintf("view %d matches", id); !got.Reused || got.Value.Total != want || got.Why != why {
		t.Errorf("answer is %+v, want %d reused because %s", got, want, why)
	}
}

func TestGetComputesOnceAndExplainsEveryAnswer(t *testing.T) {
	t.Parallel()
	views := start(t)
	runs := 0
	counted := add
	counted.Run = func(ctx context.Context, request *testingv1.SumRequest) (*testingv1.SumResponse, error) {
		runs++
		return add.Run(ctx, request)
	}
	ask := func(wantRuns int) sumAnswer {
		t.Helper()
		answer, err := view.Get(t.Context(), views.client, sum, counted, terms(1, 2))
		if err != nil {
			t.Fatal(err)
		}
		if runs != wantRuns {
			t.Errorf("the implementation has run %d times, want %d", runs, wantRuns)
		}
		return answer
	}

	expectComputed(t, ask(1), 3, "no view matches")
	stored := views.find(terms(1, 2)).View
	expectReused(t, ask(1), 3, stored.Id)

	views.retire(stored, "doubted")
	expectComputed(t, ask(2), 3, "the matching view was retired: doubted")
	expectReused(t, ask(2), 3, views.find(terms(1, 2)).View.Id)
}

func TestGetRecordsWhichImplementationRan(t *testing.T) {
	t.Parallel()
	views := start(t)
	getSum(t, views.client, terms(1, 2))
	got := views.find(terms(1, 2)).View.Producer
	if got.Implementation != add.Name || got.Version != add.Version {
		t.Errorf("producer is {%v}, want %s %s", got, add.Name, add.Version)
	}
}

func TestGetNeverReusesWhatItsContractForbids(t *testing.T) {
	t.Parallel()
	views := start(t)
	rolls := 0
	die := view.Implementation[*testingv1.RollRequest, *testingv1.RollResponse]{
		Name: "die", Version: "v1",
		Run: func(context.Context, *testingv1.RollRequest) (*testingv1.RollResponse, error) {
			rolls++
			return &testingv1.RollResponse{Result: int32(rolls)}, nil
		},
	}

	for want := int32(1); want <= 2; want++ {
		got, err := view.Get(t.Context(), views.client, roll, die, &testingv1.RollRequest{Sides: 6})
		if err != nil {
			t.Fatal(err)
		}
		if got.Reused || got.Value.Result != want || got.Why != "the contract does not allow reuse" {
			t.Errorf("answer is %+v, want a new roll of %d", got, want)
		}
	}
	views.expectViews(roll.Name)
}

func TestAFailedImplementationStoresNothing(t *testing.T) {
	t.Parallel()
	views := start(t)
	tired := errors.New("too tired to add")
	failing := add
	failing.Run = func(context.Context, *testingv1.SumRequest) (*testingv1.SumResponse, error) {
		return total(99), tired
	}

	answer, err := view.Get(t.Context(), views.client, sum, failing, terms(1, 2))

	expectFailure(t, answer, err, sum.Name+": compute: too tired to add")
	if !errors.Is(err, tired) {
		t.Errorf("error = %v, want it to wrap the implementation's error", err)
	}
	views.expectViews(sum.Name)
}

func TestLosingARaceReturnsTheWinnersValue(t *testing.T) {
	t.Parallel()
	// Even an equal value belongs to whoever stored it.
	for _, winning := range []int64{3, 100} {
		views := start(t)
		slow := add
		slow.Run = func(ctx context.Context, request *testingv1.SumRequest) (*testingv1.SumResponse, error) {
			// Another caller answers while this one is still working.
			views.put(putSum(t, request, winning))
			return add.Run(ctx, request)
		}

		got, err := view.Get(t.Context(), views.client, sum, slow, terms(1, 2))
		if err != nil {
			t.Fatal(err)
		}

		winner := views.find(terms(1, 2)).View.Id
		if !got.Reused || got.Value.Total != winning || got.Why != fmt.Sprintf("view %d was stored first", winner) {
			t.Errorf("answer is %+v, want the winner's %d and its view %d", got, winning, winner)
		}
		expectReused(t, getSum(t, views.client, terms(1, 2)), winning, winner)
	}
}

func TestAnImplementationCannotChangeItsCallersInput(t *testing.T) {
	t.Parallel()
	views := start(t)
	sorting := add
	sorting.Run = func(ctx context.Context, request *testingv1.SumRequest) (*testingv1.SumResponse, error) {
		slices.Sort(request.Terms)
		return add.Run(ctx, request)
	}
	input := terms(2, 1)

	if _, err := view.Get(t.Context(), views.client, sum, sorting, input); err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(input.Terms, []int64{2, 1}) {
		t.Errorf("the caller's terms became %v", input.Terms)
	}
}

// This is the reason the two layers exist: a fact is recorded, a value is
// derived from it, and only what changed is computed again.
func TestAChangedFactIsTheOnlyThingComputedAgain(t *testing.T) {
	t.Parallel()
	server := servertest.Start(t, dbtest.URL(dbtest.New(t)))
	facts := knowledgetest.In(t, server.Knowledge)
	record := func(item string, replaces int32, lines int64) {
		t.Helper()
		request := knowledgetest.Request(item, replaces, "")
		request.Value = pack(t, terms(lines))
		facts.Put(request)
	}
	// linesIn adds up the latest facts about two repositories.
	linesIn := func(items ...string) sumAnswer {
		t.Helper()
		input := &testingv1.SumRequest{}
		for _, item := range items {
			fact := &testingv1.SumRequest{}
			if err := facts.Get(item, knowledgetest.Latest).Value.UnmarshalTo(fact); err != nil {
				t.Fatal(err)
			}
			input.Terms = append(input.Terms, fact.Terms...)
		}
		return getSum(t, server.Views, input)
	}
	record("repository/denden/lines", 0, 100)
	record("repository/loom/lines", 0, 20)
	record("repository/henka/lines", 0, 3)

	expectComputed(t, linesIn("repository/denden/lines", "repository/loom/lines"), 120, "no view matches")
	expectComputed(t, linesIn("repository/loom/lines", "repository/henka/lines"), 23, "no view matches")

	record("repository/denden/lines", 1, 150)

	expectComputed(t, linesIn("repository/denden/lines", "repository/loom/lines"), 170, "no view matches")
	if again := linesIn("repository/loom/lines", "repository/henka/lines"); !again.Reused || again.Value.Total != 23 {
		t.Errorf("answer is %+v, want 23 reused, because its facts did not change", again)
	}
}
