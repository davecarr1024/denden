//go:build integration

package view_test

import (
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	testingv1 "github.com/davecarr1024/denden/gen/denden/testing/v1"
	viewv1 "github.com/davecarr1024/denden/gen/denden/view/v1"
	"github.com/davecarr1024/denden/gen/denden/view/v1/viewv1connect"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
)

const limit = 30 * time.Second

// store is a view service as one test uses it. Its methods expect success.
type store struct {
	t      *testing.T
	client viewv1connect.ViewServiceClient
}

// start returns a server's empty store of views.
func start(t *testing.T) store {
	t.Helper()
	return store{t, servertest.Start(t, dbtest.URL(dbtest.New(t))).Views}
}

func (s store) find(input *testingv1.SumRequest) *viewv1.FindViewResponse {
	s.t.Helper()
	response, err := s.client.FindView(s.t.Context(), connect.NewRequest(&viewv1.FindViewRequest{Contract: sum.Name, ContractVersion: sum.Version, Input: pack(s.t, input)}))
	if err != nil {
		s.t.Fatalf("find view: %v", err)
	}
	return response.Msg
}

func (s store) put(request *viewv1.PutViewRequest) *viewv1.View {
	s.t.Helper()
	response, err := s.client.PutView(s.t.Context(), connect.NewRequest(request))
	if err != nil {
		s.t.Fatalf("put view: %v", err)
	}
	return response.Msg.View
}

func (s store) retire(v *viewv1.View, reason string) *viewv1.View {
	s.t.Helper()
	response, err := s.client.RetireView(s.t.Context(), connect.NewRequest(&viewv1.RetireViewRequest{Id: v.Id, Reason: reason}))
	if err != nil {
		s.t.Fatalf("retire view %d: %v", v.Id, err)
	}
	return response.Msg.View
}

// expectViews checks everything stored under a contract, in order.
func (s store) expectViews(contract string, want ...*viewv1.View) {
	s.t.Helper()
	response, err := s.client.ListViews(s.t.Context(), connect.NewRequest(&viewv1.ListViewsRequest{Contract: contract}))
	if err != nil {
		s.t.Fatalf("list views: %v", err)
	}
	var got []*viewv1.View
	for _, summary := range response.Msg.Views {
		response, err := s.client.GetView(s.t.Context(), connect.NewRequest(&viewv1.GetViewRequest{Id: summary.Id}))
		if err != nil {
			s.t.Fatalf("get view %d: %v", summary.Id, err)
		}
		v := response.Msg.View
		if want := (&viewv1.ViewSummary{
			Id: v.Id, Contract: v.Contract, ContractVersion: v.ContractVersion, Producer: v.Producer, StoredAt: v.StoredAt, Retirement: v.Retirement,
		}); !proto.Equal(summary, want) {
			s.t.Errorf("the summary is {%v}, want {%v}", summary, want)
		}
		got = append(got, v)
	}
	if len(got) != len(want) {
		s.t.Fatalf("listed %d views, want %d: %v", len(got), len(want), got)
	}
	for i := range got {
		expectView(s.t, got[i], want[i])
	}
}

func expectView(t *testing.T, got, want *viewv1.View) {
	t.Helper()
	if !proto.Equal(got, want) {
		t.Errorf("view is\n%v, want\n%v", got, want)
	}
}

func expectFinding(t *testing.T, got *viewv1.FindViewResponse, want viewv1.Finding) {
	t.Helper()
	if got.Finding != want {
		t.Errorf("finding is %v, want %v", got.Finding, want)
	}
	if (got.View != nil) != (want == viewv1.Finding_FINDING_REUSABLE) {
		t.Errorf("finding %v came with the view {%v}", got.Finding, got.View)
	}
}

func TestAStoredViewIsFoundWithEverythingItWasGiven(t *testing.T) {
	t.Parallel()
	views := start(t)
	sent := putSum(t, terms(1, 2), 3)

	stored := views.put(sent)

	if stored.Id == 0 || stored.StoredAt.AsTime().Unix() <= 0 {
		t.Errorf("view has ID %d and time %v, want both set", stored.Id, stored.StoredAt.AsTime())
	}
	expectView(t, stored, &viewv1.View{
		Id: stored.Id, Contract: sum.Name, ContractVersion: 1,
		Input: sent.Input, Value: sent.Value, Producer: sent.Producer, StoredAt: stored.StoredAt,
	})
	found := views.find(terms(1, 2))
	expectFinding(t, found, viewv1.Finding_FINDING_REUSABLE)
	expectView(t, found.View, stored)
}

func TestOnlyTheExactInputMatches(t *testing.T) {
	t.Parallel()
	views := start(t)
	views.put(putSum(t, terms(1, 2), 3))
	expectFinding(t, views.find(terms(2, 1)), viewv1.Finding_FINDING_NEVER_STORED)
}

func TestAContractThatForbidsReuseNeverHasAView(t *testing.T) {
	t.Parallel()
	response, err := start(t).client.FindView(t.Context(), connect.NewRequest(&viewv1.FindViewRequest{
		Contract: roll.Name, ContractVersion: roll.Version, Input: pack(t, &testingv1.RollRequest{Sides: 6}),
	}))
	if err != nil {
		t.Fatal(err)
	}
	expectFinding(t, response.Msg, viewv1.Finding_FINDING_NOT_ALLOWED)
}

func TestTheFirstStoredValueWinsForEveryImplementation(t *testing.T) {
	t.Parallel()
	views := start(t)
	first := views.put(putSum(t, terms(1, 2), 3))
	rival := putSum(t, terms(1, 2), 4)
	rival.Producer = &viewv1.Producer{Implementation: "guess", Version: "v2"}

	expectView(t, views.put(rival), first)

	expectView(t, views.find(terms(1, 2)).View, first)
	views.expectViews(sum.Name, first)
}

func TestARetiredViewExplainsItself(t *testing.T) {
	t.Parallel()
	views := start(t)
	stored := views.put(putSum(t, terms(1, 2), 4))

	retired := views.retire(stored, "wrong total")

	if retired.Retirement.GetView() != stored.Id || retired.Retirement.GetReason() != "wrong total" || retired.Retirement.GetRetiredAt().AsTime().Before(stored.StoredAt.AsTime()) {
		t.Errorf("retirement is {%v}, want the reason and a time after %v", retired.Retirement, stored.StoredAt.AsTime())
	}
	found := views.find(terms(1, 2))
	expectFinding(t, found, viewv1.Finding_FINDING_RETIRED)
	if !proto.Equal(found.Retirement, retired.Retirement) {
		t.Errorf("found the retirement {%v}, want {%v}", found.Retirement, retired.Retirement)
	}
	// Everything but the retirement is unchanged.
	stored.Retirement = retired.Retirement
	expectView(t, retired, stored)
}

func TestRetiringTwiceKeepsTheFirstReason(t *testing.T) {
	t.Parallel()
	views := start(t)
	first := views.retire(views.put(putSum(t, terms(1, 2), 4)), "wrong total")
	expectView(t, views.retire(first, "changed my mind"), first)
}

func TestAViewCanBeStoredAgainAfterRetirement(t *testing.T) {
	t.Parallel()
	views := start(t)
	wrong := views.retire(views.put(putSum(t, terms(1, 2), 4)), "wrong total")

	again := putSum(t, terms(1, 2), 3)
	again.RetiredView = views.find(terms(1, 2)).Retirement.View
	right := views.put(again)

	expectFinding(t, views.find(terms(1, 2)), viewv1.Finding_FINDING_REUSABLE)
	expectView(t, views.find(terms(1, 2)).View, right)
	views.expectViews(sum.Name, right, wrong)
}

func TestTheLatestRetirementExplainsWhyNothingWasFound(t *testing.T) {
	t.Parallel()
	views := start(t)
	first := views.retire(views.put(putSum(t, terms(1, 2), 4)), "first mistake")
	again := putSum(t, terms(1, 2), 5)
	again.RetiredView = first.Id
	views.retire(views.put(again), "second mistake")

	if got := views.find(terms(1, 2)).Retirement.GetReason(); got != "second mistake" {
		t.Errorf("reason is %q, want the second mistake", got)
	}
}

func TestRepeatingAnOldRequestNeverBringsBackAWithdrawnValue(t *testing.T) {
	t.Parallel()
	views := start(t)
	request := putSum(t, terms(1, 2), 4)
	views.retire(views.put(request), "wrong total")

	_, err := views.client.PutView(t.Context(), connect.NewRequest(request))

	expectError(t, err, connect.CodeAborted, "retired since you looked")
	expectFinding(t, views.find(terms(1, 2)), viewv1.Finding_FINDING_RETIRED)
}

func TestUnknownViewsAreNotFound(t *testing.T) {
	t.Parallel()
	views := start(t).client
	_, err := views.RetireView(t.Context(), connect.NewRequest(&viewv1.RetireViewRequest{Id: 7, Reason: "wrong"}))
	expectError(t, err, connect.CodeNotFound, "no view 7")
	_, err = views.GetView(t.Context(), connect.NewRequest(&viewv1.GetViewRequest{Id: 7}))
	expectError(t, err, connect.CodeNotFound, "no view 7")
}

func TestViewsAreListedNewestFirstByContract(t *testing.T) {
	t.Parallel()
	views := start(t)
	first := views.retire(views.put(putSum(t, terms(1), 1)), "unwanted")
	second := views.put(putSum(t, terms(2), 2))
	third := views.put(putSum(t, terms(3), 3))

	views.expectViews(sum.Name, third, second, first)
	views.expectViews(roll.Name)
}

func TestTheViewsOfAllContractsAreListedTogetherUpToALimit(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	views := store{t, servertest.Start(t, dbtest.URL(pool)).Views}
	first, second := views.put(putSum(t, terms(1), 1)), views.put(putSum(t, terms(2), 2))
	// The tests here know only one contract that has views.
	if _, err := pool.Exec(t.Context(), "UPDATE views SET contract = 'another.Contract' WHERE id = $1", second.Id); err != nil {
		t.Fatal(err)
	}
	second.Contract = "another.Contract"
	views.expectViews("", second, first)
	views.expectViews(sum.Name, first)

	latest, err := views.client.ListViews(t.Context(), connect.NewRequest(&viewv1.ListViewsRequest{Limit: 1}))
	if err != nil || len(latest.Msg.Views) != 1 || latest.Msg.Views[0].Id != second.Id || latest.Msg.Total != 2 || latest.Msg.ReadAt.AsTime().Before(second.StoredAt.AsTime()) {
		t.Errorf("the latest view is {%v}, %v; want view %d of 2, read after it was stored", latest, err, second.Id)
	}
}

func TestRacingWritersAllReceiveTheSameView(t *testing.T) {
	t.Parallel()
	const writers = 20
	views := start(t)
	type result struct {
		view *viewv1.View
		err  error
	}
	results := make(chan result, writers)
	begin := make(chan struct{})
	for writer := range writers {
		request := putSum(t, terms(1, 2), int64(writer))
		go func() {
			<-begin
			response, err := views.client.PutView(t.Context(), connect.NewRequest(request))
			if err != nil {
				results <- result{err: err}
				return
			}
			results <- result{view: response.Msg.View}
		}()
	}
	close(begin)

	var received []*viewv1.View
	for range writers {
		r := eventually.Receive(t, limit, "every writer to finish", results)
		if r.err != nil {
			t.Fatalf("a writer failed: %v", r.err)
		}
		received = append(received, r.view)
	}

	winner := views.find(terms(1, 2)).View
	for _, got := range received {
		expectView(t, got, winner)
	}
	views.expectViews(sum.Name, winner)
}

// whileRetiring calls during while another transaction is retiring a view, and
// lets that transaction finish only once the call is waiting for it.
func whileRetiring(t *testing.T, reason string, during func(store, *viewv1.View) (*viewv1.View, error)) (store, *viewv1.View) {
	t.Helper()
	pool := dbtest.New(t)
	views := store{t, servertest.Start(t, dbtest.URL(pool)).Views}
	stored := views.put(putSum(t, terms(1, 2), 4))
	rival := dbtest.Begin(t, pool)
	if _, err := rival.Exec(t.Context(), "UPDATE views SET retired_at = now(), retired_reason = $1", reason); err != nil {
		t.Fatal(err)
	}

	type result struct {
		view *viewv1.View
		err  error
	}
	results := make(chan result, 1)
	go func() {
		view, err := during(views, stored)
		results <- result{view, err}
	}()
	dbtest.WaitUntilBlocked(t, pool)
	if err := rival.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}

	r := eventually.Receive(t, limit, "the waiting call to finish", results)
	if r.err != nil {
		t.Fatalf("the waiting call failed: %v", r.err)
	}
	return views, r.view
}

func TestRepeatingARequestDuringARetirementBringsNothingBack(t *testing.T) {
	t.Parallel()
	var refusal error

	views, _ := whileRetiring(t, "wrong total", func(views store, stored *viewv1.View) (*viewv1.View, error) {
		_, refusal = views.client.PutView(t.Context(), connect.NewRequest(putSum(t, terms(1, 2), 4)))
		return stored, nil
	})

	expectError(t, refusal, connect.CodeAborted, "retired since you looked")
	expectFinding(t, views.find(terms(1, 2)), viewv1.Finding_FINDING_RETIRED)
}

func TestTheLatestRetirementIsThatOfTheNewestView(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	views := store{t, servertest.Start(t, dbtest.URL(pool)).Views}
	first := views.retire(views.put(putSum(t, terms(1, 2), 4)), "first mistake")
	again := putSum(t, terms(1, 2), 5)
	again.RetiredView = first.Id
	second := views.retire(views.put(again), "second mistake")
	// The database's clock was set back between the two.
	if _, err := pool.Exec(t.Context(), "UPDATE views SET retired_at = '2020-01-01' WHERE id = $1", second.Id); err != nil {
		t.Fatal(err)
	}

	again.RetiredView = views.find(terms(1, 2)).Retirement.GetView()

	if again.RetiredView != second.Id {
		t.Errorf("found the retirement of view %d, want %d", again.RetiredView, second.Id)
	}
	views.put(again)
}

func TestTheFirstOfTwoRacingRetirementsWins(t *testing.T) {
	t.Parallel()

	_, got := whileRetiring(t, "first", func(views store, stored *viewv1.View) (*viewv1.View, error) {
		response, err := views.client.RetireView(t.Context(), connect.NewRequest(&viewv1.RetireViewRequest{Id: stored.Id, Reason: "second"}))
		if err != nil {
			return nil, err
		}
		return response.Msg.View, nil
	})

	if got.Retirement.GetReason() != "first" {
		t.Errorf("reason is %q, want the first", got.Retirement.GetReason())
	}
}
