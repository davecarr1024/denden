//go:build integration

package scheduler_test

import (
	"context"
	"errors"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/davecarr1024/denden/internal/contract"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	viewv1 "github.com/davecarr1024/denden/gen/denden/view/v1"
	"github.com/davecarr1024/denden/internal/scheduler"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

// start returns two schedulers on one empty database.
func start(t *testing.T) (left, right server) {
	t.Helper()
	pool := dbtest.New(t)
	return serve(t, pool, lease), serve(t, dbtest.Another(t, pool), lease)
}

// hasty returns a third scheduler, whose leases have always just expired.
func (s server) hasty() server { return serve(s.t, s.pool, 0) }

func TestATaskReturnsEverythingItWasGiven(t *testing.T) {
	t.Parallel()
	left, right := start(t)

	submitted := left.submit("job", tt.Study("rail").Cap(100))

	if submitted.SubmittedAt.AsTime().Unix() <= 0 {
		t.Errorf("submitted at %v, want the time it was stored", submitted.SubmittedAt.AsTime())
	}
	input := tt.Study("rail").Request("", nil).Input
	want := &taskv1.Task{
		Id: "job", Contract: study, ContractVersion: 1, Input: input, CompleteInput: input, State: tt.Ready,
		CapMicrodollars: 100, SubmittedAt: submitted.SubmittedAt,
	}
	if !proto.Equal(submitted, want) {
		t.Errorf("submitted {%v}, want {%v}", submitted, want)
	}
	if got := right.get("job"); !proto.Equal(got, want) {
		t.Errorf("stored {%v}, want {%v}", got, want)
	}
}

func TestAClaimRecordsWhoIsWorkingAndHowLongItMay(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("job", tt.Study("rail").Cap(100))

	claimed, err := left.tryClaim("ann", costing(study, 40))
	if err != nil {
		t.Fatal(err)
	}

	if !proto.Equal(claimed.Lease, &taskv1.Lease{Task: "job", Attempt: 1}) || claimed.LeaseDuration.AsDuration() != lease {
		t.Errorf("lease is {%v} for %v, want the first attempt for %v", claimed.Lease, claimed.LeaseDuration.AsDuration(), lease)
	}
	stored := right.get("job")
	if !proto.Equal(claimed.Task, stored) {
		t.Errorf("claimed {%v}, but stored {%v}", claimed.Task, stored)
	}
	attempt := stored.Attempts[0]
	want := &taskv1.Attempt{
		Number: 1, Worker: "ann", Implementation: "pen", ImplementationVersion: "v2", State: tt.AttemptActive,
		StartedAt: attempt.StartedAt, Deadline: attempt.Deadline, ReservedMicrodollars: 40,
	}
	if !proto.Equal(attempt, want) || attempt.Deadline.AsTime().Sub(attempt.StartedAt.AsTime()) != lease {
		t.Errorf("attempt is {%v}, want {%v} with a deadline after %v", attempt, want, lease)
	}
}

func TestRenewingMovesTheDeadline(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("job", tt.Look("rail"))
	held := left.claim("job", offer(look))
	before := left.get("job").Attempts[0].Deadline.AsTime()

	renewed, err := right.tryRenew(held)

	if err != nil || renewed.LeaseDuration.AsDuration() != lease {
		t.Fatalf("renewed {%v}, %v; want %v more", renewed, err, lease)
	}
	if after := left.get("job").Attempts[0].Deadline.AsTime(); !after.After(before) {
		t.Errorf("the deadline moved from %v to %v, want later", before, after)
	}
}

func TestAnyServerCanContinueWhatAnotherBegan(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("job", tt.Study("rail"))
	job := right.claim("job", offer(study))
	left.submitChild(job, "facts", tt.Look("rail"))
	right.submitChild(job, "report", tt.Draft("plain").Fill("sources", "facts"))
	left.finish(job, handOff("report"))
	facts := right.claim("job/facts", offer(look), offer(draft))
	left.finish(facts, note("fact"))
	report := right.claim("job/report", offer(look), offer(draft))
	left.finish(report, note("report"))

	right.expectNote("job", "report")
	right.expectHistory("job",
		"job blocked", "job ready", "job running",
		"job/facts blocked", "job/facts ready", "job/report blocked", "job handed_off",
		"job/facts running", "job/facts succeeded", "job/report ready",
		"job/report running", "job/report succeeded", "job succeeded")
}

// An empty message encodes to no bytes, which are easily taken for no value.
func TestEmptyInputsAndValuesAreValues(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("job", tt.Look(""))
	job := right.claim("job", offer(look))
	left.submitChild(job, "draft", tt.Draft(""))
	left.finish(job, handOff("draft"))
	left.finish(right.claim("job/draft", offer(draft)), note(""))
	right.expectNote("job", "")
	right.expectViews(look, "")
	right.expectViews(draft, "")

	left.submit("again", tt.Look(""))
	right.expectNote("again", "")
}

func TestHistoryBelongsToOneTree(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	left.submit("one", tt.Look("rail"))
	left.submit("two", tt.Look("rail"))
	left.expectHistory("one", "one blocked", "one ready")
}

func TestARepeatedRequestReturnsWhatTheFirstDid(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	first := left.submit("job", tt.Look("rail"))
	if again := right.submit("job", tt.Look("rail")); !proto.Equal(again, first) {
		t.Errorf("submitting again returned {%v}, want {%v}", again, first)
	}
	held := left.claim("job", offer(look))
	finished := left.finish(held, note("fact"))
	if again := right.finish(held, note("fact")); !proto.Equal(again, finished) {
		t.Errorf("finishing again returned {%v}, want {%v}", again, finished)
	}
	left.expectHistory("job", "job blocked", "job ready", "job running", "job succeeded")
}

func TestCancellingStopsATree(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("job", tt.Study("rail"))
	job := left.claim("job", offer(study))
	left.submitChild(job, "facts", tt.Look("rail"))

	response, err := right.Cancel(t.Context(), connect.NewRequest(&taskv1.CancelRequest{Id: "job", Reason: "rain"}))

	if err != nil || response.Msg.Task.GetState() != tt.Cancelled || response.Msg.Task.GetId() != "job" {
		t.Errorf("cancelled {%v}, %v; want the job, cancelled", response, err)
	}
	left.expectState("job/facts", tt.Cancelled)
	left.claim("", offer(look))
}

func TestAPersonAnswersWhatNoWorkerMayClaim(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("ask", tt.Review("draft"))
	right.claim("", offer(review))

	answered, err := right.tryAnswer("ask", tt.No)

	if err != nil || answered.State != tt.Succeeded || !proto.Equal(answered.Outcome.GetValue(), tt.Pack(tt.No)) {
		t.Errorf("answered {%v}, %v; want success with a no", answered, err)
	}
	if stored := left.get("ask"); !stored.Human || !proto.Equal(stored, answered) {
		t.Errorf("stored {%v}, want {%v}", stored, answered)
	}
}

func TestAClaimTakesTheOldestTaskItCan(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("foreign", tt.Study("rail"))
	rewrite(t, left.pool, "foreign", otherVersion)
	left.submit("postponed", tt.Study("rail"))
	left.finish(left.claim("postponed", offer(study)), postpone(time.Hour))
	left.submit("poor", tt.Study("rail").Cap(9))
	left.submit("z-older", tt.Study("rail").Cap(10))
	left.submit("a-newer", tt.Study("rail").Cap(10))

	right.claim("", offer(look))
	right.claim("z-older", costing(study, 10))
	right.claim("a-newer", costing(study, 10))
	right.claim("", costing(study, 10))
	right.claim("poor", costing(study, 9))
	right.claim("")
}

// Looking for work happens often, so it must not lock trees in vain.
func TestAClaimDoesNotTouchTasksItCannotHave(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	left.submit("postponed", tt.Study("rail"))
	left.finish(left.claim("postponed", offer(study)), postpone(time.Hour))
	left.submit("person", tt.Review("draft"))
	left.submit("foreign", tt.Look("rail"))
	rewrite(t, left.pool, "foreign", otherVersion)
	watched := serve(t, dbtest.Breaking(t, left.pool, "begin"), lease)

	watched.claim("", offer(study), offer(review), offer(look))
}

func TestAPostponedTaskIsClaimedOnceItsTimeComes(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	left.submit("job", tt.Study("rail"))
	left.finish(left.claim("job", offer(study)), postpone(time.Hour))
	left.claim("", offer(study))

	rewrite(t, left.pool, "job", func(stored *taskv1.Task) { stored.NotBefore = stored.SubmittedAt })

	left.claim("job", offer(study))
}

func TestATaskOfAnotherVersionIsLeftToAnotherServer(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	left.submit("foreign", tt.Look("rail"))
	rewrite(t, left.pool, "foreign", otherVersion)
	left.submit("job", tt.Look("sea"))
	newer := offer(look)
	newer.ContractVersion = 7

	left.claim("", newer)
	left.expectState("foreign", tt.Ready)
	left.claim("job", offer(look))
}

// While servers are being replaced, the one that sees the last dependency
// succeed may lack the version of the task that waits for it.
func TestATaskThatOneServerCannotUnblockIsUnblockedByAnother(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("job", tt.Study("rail"))
	job := left.claim("job", offer(study))
	left.submitChild(job, "facts", tt.Look("rail"))
	left.submitChild(job, "text", tt.Draft("plain").Fill("sources", "facts"))
	rewrite(t, left.pool, "job/text", otherVersion)
	left.finish(left.claim("job/facts", offer(look)), note("seen"))
	left.expectState("job/text", tt.Blocked)
	stored := contents(t, left.pool)
	left.expire()
	left.expectContents(stored) // A server without the version leaves it alone.

	rewrite(t, left.pool, "job/text", func(stored *taskv1.Task) { stored.ContractVersion = 1 })
	right.expire()

	left.expectState("job/text", tt.Ready)
	stored = contents(t, left.pool)
	left.expire()
	left.expectContents(stored)
}

func TestAValueMadeBeforeARetirementIsNotReused(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	left.submit("first", tt.Look("rail"))
	left.submit("second", tt.Look("rail"))
	first, second := left.claim("first", offer(look)), left.claim("second", offer(look))
	left.finish(first, note("wrong"))
	if _, err := left.pool.Exec(t.Context(), "UPDATE views SET retired_at = clock_timestamp(), retired_reason = 'wrong'"); err != nil {
		t.Fatal(err)
	}

	left.finish(second, note("wrong again"))

	left.expectNote("second", "wrong again")
	left.expectViews(look, "wrong")
	left.submit("third", tt.Look("rail"))
	history := left.history("third")
	if why := history[len(history)-1].Why; why != "its input is complete, and view 1 was retired" {
		t.Errorf("third is ready because %q", why)
	}
}

func TestARetrySeesARetirementTheFirstAttemptMissed(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("first", tt.Look("rail"))
	right.submit("second", tt.Look("rail"))
	first := left.claim("first", offer(look))
	right.hasty().claim("second", offer(look))
	left.finish(first, note("wrong"))
	if _, err := left.pool.Exec(t.Context(), "UPDATE views SET retired_at = '2099-01-01', retired_reason = 'wrong'"); err != nil {
		t.Fatal(err)
	}
	right.expire()
	rewrite(t, right.pool, "second", func(stored *taskv1.Task) { stored.NotBefore = stored.SubmittedAt })

	left.finish(right.claim("second", offer(look)), note("right"))

	left.expectViews(look, "wrong", "right")
	right.submit("third", tt.Look("rail"))
	right.expectNote("third", "right")
}

// Children do not stop reuse if the first attempt already saw the retirement.
func TestARetryWithChildrenKeepsTheRetirementItSaw(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	left.submit("first", tt.Look("rail"))
	left.finish(left.claim("first", offer(look)), note("wrong"))
	if _, err := left.pool.Exec(t.Context(), "UPDATE views SET retired_at = now(), retired_reason = 'wrong'"); err != nil {
		t.Fatal(err)
	}
	left.submit("second", tt.Look("rail"))
	left.submitChild(left.claim("second", offer(look)), "part", tt.Look("signal"))
	rewrite(t, left.pool, "second", func(stored *taskv1.Task) { stored.Attempts[0].Deadline = stored.SubmittedAt })
	left.expire()
	rewrite(t, left.pool, "second", func(stored *taskv1.Task) { stored.NotBefore = stored.SubmittedAt })

	left.finish(left.claim("second", offer(look)), note("right"))

	left.expectViews(look, "wrong", "right")
	left.submit("third", tt.Look("rail"))
	left.expectNote("third", "right")
}

// A worker may offer several versions of a contract, or a cheap and a costly
// way to fulfil one.
func TestEveryOfferCounts(t *testing.T) {
	t.Parallel()
	other := offer(study)
	other.ContractVersion = 7
	for name, offers := range map[string][]*taskv1.Offer{
		"usable first":  {offer(study), other, costing(study, 10)},
		"usable last":   {costing(study, 10), other, offer(study)},
		"usable middle": {other, offer(study), costing(study, 10)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			left, _ := start(t)
			left.submit("job", tt.Study("rail"))
			left.claim("job", offers...)
		})
	}
}

func TestListingFilters(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("b", tt.Study("rail"))
	b := left.claim("b", offer(study))
	left.submitChild(b, "review", tt.Review("draft"))
	left.submitChild(b, "facts", tt.Look("rail"))
	left.submit("a", tt.Look("rail"))
	left.submit("c", tt.Review("draft"))
	if _, err := left.tryAnswer("c", tt.Yes); err != nil {
		t.Fatal(err)
	}
	left.submitChild(b, "more", tt.Look("sea")) // Now b is the last to change, and still the oldest.

	for _, test := range []struct {
		name   string
		filter *taskv1.ListRequest
		want   []string
	}{
		{"everything, oldest first", &taskv1.ListRequest{}, []string{"b", "b/review", "b/facts", "a", "c", "b/more"}},
		{"one tree", &taskv1.ListRequest{Root: "b"}, []string{"b", "b/review", "b/facts", "b/more"}},
		{"one state", &taskv1.ListRequest{State: tt.Ready}, []string{"b/review", "b/facts", "a", "b/more"}},
		{"waiting for a person", &taskv1.ListRequest{WaitingForPerson: true}, []string{"b/review"}},
		{"only roots", &taskv1.ListRequest{Roots: true}, []string{"b", "a", "c"}},
		{"every filter must match", &taskv1.ListRequest{Roots: true, State: tt.Ready}, []string{"a"}},
		{"names that start alike", &taskv1.ListRequest{IdPrefix: "b/f"}, []string{"b/facts"}},
		{"a name is no pattern", &taskv1.ListRequest{IdPrefix: "%"}, []string{}},
		{"no match", &taskv1.ListRequest{Root: "b/facts"}, []string{}},
		{"unfinished", &taskv1.ListRequest{Progress: taskv1.Progress_PROGRESS_UNFINISHED}, []string{"b", "b/review", "b/facts", "a", "b/more"}},
		{"ended", &taskv1.ListRequest{Progress: taskv1.Progress_PROGRESS_ENDED}, []string{"c"}},
		{"last changed first", &taskv1.ListRequest{Roots: true, LastChangedFirst: true}, []string{"b", "c", "a"}},
		{"the first two", &taskv1.ListRequest{Limit: 2}, []string{"b", "b/review"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := right.in(t).list(test.filter); !slices.Equal(got, test.want) {
				t.Errorf("listed %q, want %q", got, test.want)
			}
		})
	}
}

func TestReadingTellsTheTimeOfTheDatabase(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("job", tt.Look("rail"))
	left.claim("job", offer(look))
	started := right.get("job").Attempts[0].StartedAt.AsTime()

	got, err := right.Get(t.Context(), connect.NewRequest(&taskv1.GetRequest{Id: "job"}))
	if err != nil {
		t.Fatal(err)
	}
	listed, err := right.List(t.Context(), connect.NewRequest(&taskv1.ListRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	first, second := got.Msg.ReadAt.AsTime(), listed.Msg.ReadAt.AsTime()
	if !first.After(started) || !second.After(first) || second.Sub(started) > limit {
		t.Errorf("started %v, read at %v and %v; want them soon after each other", started, first, second)
	}
}

func TestAListRefusesWhatItCannotDo(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	_, err := left.List(t.Context(), connect.NewRequest(&taskv1.ListRequest{Limit: -1}))
	expectError(t, err, connect.CodeInvalidArgument, "the limit must not be negative")
	_, err = left.List(t.Context(), connect.NewRequest(&taskv1.ListRequest{Progress: 9}))
	expectError(t, err, connect.CodeInvalidArgument, "this server does not know progress 9")
	_, err = left.List(t.Context(), connect.NewRequest(&taskv1.ListRequest{IdPrefix: "a\x00"}))
	expectError(t, err, connect.CodeInvalidArgument, "the start of an ID")
}

func TestRefusalsSayWhatIsWrong(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("job", tt.Look("rail"))
	held := left.claim("job", offer(look))
	left.submit("done", tt.Look("sea"))
	left.finish(left.claim("done", offer(look)), note("fact"))

	const invalid, notFound, conflict = connect.CodeInvalidArgument, connect.CodeNotFound, connect.CodeFailedPrecondition
	missing := calls(right, "missing")
	for _, test := range []struct {
		name string
		call func() error
		code connect.Code
		want string
	}{
		{"get a missing task", missing["get"], notFound, `no task "missing"`},
		{"history of a missing task", missing["history"], notFound, `no root task "missing"`},
		{"cancel a missing task", missing["cancel"], notFound, `no task "missing"`},
		{"answer a missing task", missing["answer"], notFound, `no task "missing"`},
		{"renew a missing task", missing["renew"], notFound, `no task "missing"`},
		{"finish a missing task", missing["finish"], notFound, `no task "missing"`},
		{"report usage of a missing task", missing["report usage"], notFound, `no attempt 1 of "missing"`},
		{"submit under a missing task", missing["submit"], notFound, `no task "missing"`},
		{"finish without a lease", func() error { _, err := right.tryFinish(nil, note("x")); return err }, notFound, `no task ""`},
		{"renew without a lease", func() error { _, err := right.tryRenew(nil); return err }, notFound, `no task ""`},
		{"answer a worker's task", func() error { _, err := right.tryAnswer("job", tt.Yes); return err }, invalid, "not waiting for a person"},
		{"finish without a result", func() error { _, err := right.tryFinish(held, &taskv1.FinishRequest{}); return err }, invalid, "finishing needs a result"},
		{"report a negative cost", func() error { return right.tryReportUsage(held, -1) }, invalid, "cannot be negative"},
		{"submit something else", func() error { _, err := right.trySubmit(tt.Look("x").Request("job", nil)); return err }, conflict, "asks for something else"},
		{"finish twice", func() error {
			_, err := right.tryFinish(&taskv1.Lease{Task: "done", Attempt: 1}, note("other"))
			return err
		}, conflict, "attempt 1 of done is over"},
		{"offer to spend what is not permitted", func() error {
			left.submit("free", tt.Look("moon"))
			_, err := right.tryClaim("ann", costing(look, 1))
			return err
		}, invalid, "does not permit spending"},
	} {
		t.Run(test.name, func(t *testing.T) {
			expectError(t, test.call(), test.code, test.want)
		})
	}
}

func TestTheOriginIsStoredAndNeverChanges(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	request := tt.Look("rail").Request("job", nil)
	request.Origin = &taskv1.Origin{Kind: "github", Link: "https://example.invalid/pull/7#issuecomment-1"}
	first, err := left.trySubmit(request)
	if err != nil {
		t.Fatal(err)
	}

	again := tt.Look("rail").Request("job", nil)
	again.Origin = &taskv1.Origin{Kind: "cli"}
	second, err := right.trySubmit(again)
	if err != nil {
		t.Fatal(err)
	}

	for _, got := range []*taskv1.Task{first, second, right.get("job")} {
		if !proto.Equal(got.Origin, request.Origin) {
			t.Errorf("the origin is {%v}, want {%v}", got.Origin, request.Origin)
		}
	}
}

// randomKey returns text that does not compress, because PostgreSQL compresses
// text before it applies some of its limits.
func randomKey(length int) string {
	letters := make([]byte, length)
	for i := range letters {
		letters[i] = byte('a' + rand.IntN(26))
	}
	return string(letters)
}

func TestTheLongestIDIsStored(t *testing.T) {
	t.Parallel()
	const longestKey, deepest = 60, 16
	left, _ := start(t)
	var owner *taskv1.Lease
	for range deepest {
		submitted := left.submitChild(owner, randomKey(longestKey), tt.Study("rail"))
		owner = left.claim(submitted.Id, offer(study))
	}
	left.expectState(owner.Task, tt.Running)
}

func TestARefusedRequestStoresNothing(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	long := randomKey(10_000)
	empty := contents(t, left.pool)

	for name, request := range map[string]*taskv1.SubmitRequest{
		"no key":           tt.Look("rail").Request("", nil),
		"invalid key":      tt.Look("rail").Request("Upper", nil),
		"huge key":         tt.Look("rail").Request(long, nil),
		"unknown contract": tt.Any("no.such.Contract", tt.Note("x")).Request("job", nil),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := left.trySubmit(request)
			expectError(t, err, connect.CodeInvalidArgument, "")
		})
	}
	for _, owner := range []string{"missing", long} {
		if _, err := left.trySubmit(tt.Look("rail").Request("job", &taskv1.Lease{Task: owner, Attempt: 1})); err == nil {
			t.Error("a task without an owner was accepted")
		}
	}
	left.expectContents(empty)
}

func TestAnExpiredAttemptCannotAct(t *testing.T) {
	t.Parallel()
	for name, act := range map[string]func(server, *taskv1.Lease) error{
		"finish": func(s server, held *taskv1.Lease) error { _, err := s.tryFinish(held, note("late")); return err },
		"renew":  func(s server, held *taskv1.Lease) error { _, err := s.tryRenew(held); return err },
		"submit": func(s server, held *taskv1.Lease) error {
			_, err := s.trySubmit(tt.Look("sea").Request("child", held))
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			left, right := start(t)
			left.submit("job", tt.Study("rail"))
			held := left.hasty().claim("job", offer(study))

			expectError(t, act(right, held), connect.CodeFailedPrecondition, "attempt 1 of job is over")

			// The expiry is saved although the command that noticed it is refused.
			left.expectHistory("job", "job blocked", "job ready", "job running", "job ready")
			stored := left.get("job")
			if stored.State != tt.Ready || stored.Attempts[0].State != tt.AttemptExpired {
				t.Errorf("stored {%v}, want it ready after an expired attempt", stored)
			}
		})
	}
}

func TestUsageCanBeReportedAfterAnAttemptExpired(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("job", tt.Study("rail").Cap(100))
	held := left.hasty().claim("job", costing(study, 40))

	if err := right.tryReportUsage(held, 25); err != nil {
		t.Fatal(err)
	}

	attempt := left.get("job").Attempts[0]
	if attempt.State != tt.AttemptExpired || attempt.Usage.GetMicrodollars() != 25 {
		t.Errorf("attempt is {%v}, want it expired at a cost of 25", attempt)
	}
}

func TestExpiringLeasesFreesOnlyWhatRanOut(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	for _, key := range []string{"late-1", "late-2"} {
		left.submit(key, tt.Look("rail"))
		left.hasty().claim(key, offer(look))
	}
	left.submit("live", tt.Look("rail"))
	left.claim("live", offer(look))

	for _, s := range []server{left, right} {
		if err := s.ExpireLeases(t.Context()); err != nil {
			t.Fatal(err)
		}
	}

	left.expectState("live", tt.Running)
	for _, key := range []string{"late-1", "late-2"} {
		left.expectHistory(key, key+" blocked", key+" ready", key+" running", key+" ready")
	}
}

func TestOneUnreadableTreeDoesNotStopExpiry(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	keys := []string{"a", "b", "c"}
	for _, key := range keys {
		left.submit(key, tt.Look("rail"))
		left.hasty().claim(key, offer(look))
	}
	for _, key := range []string{"a", "c"} {
		if _, err := left.pool.Exec(t.Context(), `UPDATE tasks SET record = '\xff' WHERE id = $1`, key); err != nil {
			t.Fatal(err)
		}
	}

	err := left.ExpireLeases(t.Context())

	for _, key := range []string{"a", "c"} {
		expectError(t, err, connect.CodeUnknown, "expire leases of "+key+": load tasks")
	}
	left.expectState("b", tt.Ready)
}

func TestWatchExpiresLeasesAgainAndAgain(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	ctx, stop := context.WithCancel(t.Context())
	stopped := background(t, func() error { right.Watch(ctx, time.Millisecond); return nil })

	for _, key := range []string{"first", "second"} {
		left.submit(key, tt.Look("rail"))
		left.hasty().claim(key, offer(look))
		eventually.Within(t, limit, key+" to be ready again", func() error {
			if left.get(key).State != tt.Ready {
				return errors.New("still running")
			}
			return nil
		})
		// Once its retry delay ends, this older task would be claimed ahead
		// of the next one. The test must also work on a busy machine.
		if err := left.tryCancel(key); err != nil {
			t.Fatal(err)
		}
	}

	stop()
	_ = stopped()
}

func TestAReusableSuccessIsReusedByAnotherTree(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("first", tt.Look("rail"))
	left.finish(left.claim("first", offer(look)), note("fact"))

	stored := left.views(look)
	if len(stored) != 1 {
		t.Fatalf("stored views %v, want one", stored)
	}
	want := &viewv1.View{
		Id: stored[0].Id, Contract: look, ContractVersion: 1, StoredAt: stored[0].StoredAt,
		Input: tt.Look("rail").Request("", nil).Input, Value: tt.Pack(tt.Note("fact")),
		Producer: &viewv1.Producer{Implementation: "pen", Version: "v2"},
	}
	if !proto.Equal(stored[0], want) {
		t.Errorf("stored {%v}, want {%v}", stored[0], want)
	}

	reused := right.submit("second", tt.Look("rail"))
	if reused.State != tt.Succeeded || reused.ReusedView != want.Id || len(reused.Attempts) != 0 {
		t.Errorf("the second task is {%v}, want it to have reused view %d", reused, want.Id)
	}
	right.expectNote("second", "fact")
	right.expectViews(look, "fact")
	if other := right.submit("third", tt.Look("sea")); other.State != tt.Ready {
		t.Errorf("another question is %s, want ready", other.State)
	}
}

func TestAForwardedValueIsReusedByAnotherTree(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("job", tt.Look("rail"))
	job := left.claim("job", offer(look))
	left.submitChild(job, "draft", tt.Draft("plain"))
	left.finish(job, handOff("draft"))
	left.finish(left.claim("job/draft", offer(draft)), note("story"))

	// Both questions now have an answer.
	left.expectViews(look, "story")
	left.expectViews(draft, "story")
	if reused := right.submit("again", tt.Look("rail")); reused.State != tt.Succeeded || reused.ReusedView == 0 {
		t.Errorf("the same question is {%v}, want a reused view", reused)
	}
	right.expectNote("again", "story")
}

func TestATaskReusesAViewOnceItsInputIsComplete(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	for _, key := range []string{"first", "second"} {
		left.submit(key, tt.Study("rail"))
		job := left.claim(key, offer(study))
		left.submitChild(job, "facts", tt.Study("rail"))
		left.submitChild(job, "draft", tt.Draft("plain").Fill("sources", "facts"))
		left.finish(left.claim(key+"/facts", offer(study)), note("fact"))
		if key == "first" {
			left.finish(left.claim("first/draft", offer(draft)), note("story"))
		}
	}
	right.expectNote("second/draft", "story")
	right.expectViews(draft, "story")
}

func TestOnlyReusableSuccessesBecomeViews(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("study", tt.Study("rail"))
	left.finish(left.claim("study", offer(study)), note("fact"))
	left.submit("failed", tt.Look("rail"))
	left.finish(left.claim("failed", offer(look)), &taskv1.FinishRequest{Result: &taskv1.FinishRequest_Failure{
		Failure: &taskv1.Failure{Reason: taskv1.Reason_REASON_NOT_POSSIBLE, Explanation: "no map"},
	}})

	left.expectViews(study)
	left.expectViews(look)
	if again := right.submit("again", tt.Study("rail")); again.State != tt.Ready {
		t.Errorf("a question that forbids reuse is %s, want ready", again.State)
	}
}

func TestATaskKeepsItsOwnValueWhenAnotherIsAlreadyStored(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("one", tt.Look("rail"))
	right.submit("two", tt.Look("rail"))
	one, two := left.claim("one", offer(look)), right.claim("two", offer(look))

	left.finish(one, note("first"))
	right.finish(two, note("second"))

	left.expectNote("one", "first")
	left.expectNote("two", "second")
	left.expectViews(look, "first")
}

// A server that has another version of a contract can finish the task that took
// over, but leaves the value and its view to a server that has the version.
func TestAValueWaitsForAServerWithItsContractVersion(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("job", tt.Look("rail"))
	job := left.claim("job", offer(look))
	left.submitChild(job, "draft", tt.Draft("plain"))
	left.finish(job, handOff("draft"))
	child := left.claim("job/draft", offer(draft))
	rewrite(t, left.pool, "job", otherVersion)

	right.finish(child, note("story"))

	right.expectViews(draft, "story")
	right.expire()
	right.expectState("job", tt.HandedOff)
	right.expectViews(look)
	if !left.get("job").Stalled {
		t.Error("the task does not say that it waits for another server")
	}

	rewrite(t, left.pool, "job", func(job *taskv1.Task) { job.ContractVersion = 1 })
	left.expire()
	left.expectNote("job", "story")
	left.expectViews(look, "story")
	if left.get("job").Stalled {
		t.Error("the task still waits for another server")
	}
}

func TestReadingSaysWhatWaitsForAnotherServer(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("ask", tt.Review("draft"))
	left.submit("done", tt.Look("rail"))
	left.finish(left.claim("done", offer(look)), note("seen"))
	rewrite(t, left.pool, "ask", otherVersion)
	// As a server without these fields leaves them, when it finishes the task.
	rewrite(t, left.pool, "done", func(done *taskv1.Task) {
		done.ContractVersion, done.Stalled, done.UnaffordableMicrodollars = 7, true, 200
	})
	listed, err := right.List(t.Context(), connect.NewRequest(&taskv1.ListRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	for _, tasks := range [][]*taskv1.Task{listed.Msg.Tasks, {right.get("ask"), right.get("done")}} {
		if ask, done := tasks[0], tasks[1]; !ask.Stalled || done.Stalled || done.UnaffordableMicrodollars != 0 {
			t.Errorf("read {%v} and {%v}, want only the question to wait for another server", ask, done)
		}
	}
}

func TestARefusedPriceIsStoredAlthoughNothingElseChanged(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("job", tt.Study("rail").Cap(100))
	for _, price := range []int64{300, 200, 200} {
		claimed, err := left.Claim(t.Context(), connect.NewRequest(&taskv1.ClaimRequest{Worker: "ann", Offers: []*taskv1.Offer{costing(study, price)}}))
		if err != nil || claimed.Msg.Lease != nil {
			t.Fatalf("claimed {%v}, %v; want nothing", claimed, err)
		}
		if got := right.get("job").UnaffordableMicrodollars; got != price {
			t.Errorf("the task waits for %d, want %d", got, price)
		}
	}
	right.expectHistory("job", "job blocked", "job ready")
}

func TestServersGiveUpOnceATaskHasWaitedForACheaperWorker(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("job", tt.Study("rail").Cap(100))
	left.claim("", costing(study, 300))
	first := right.get("job").UnaffordableSince
	if first == nil {
		t.Fatal("the task does not say since when it waits")
	}
	left.claim("", costing(study, 200))
	if since := right.get("job").UnaffordableSince; !proto.Equal(since, first) {
		t.Errorf("a lower price moved the time from %v to %v", first.AsTime(), since.AsTime())
	}
	rewrite(t, left.pool, "job", func(job *taskv1.Task) {
		job.UnaffordableSince = timestamppb.New(first.AsTime().Add(-15 * time.Minute))
	})

	race(left, right, func(s server, _ int) (*taskv1.Lease, error) {
		response, err := s.tryClaim("ann", costing(study, 200))
		return response.GetLease(), err
	})

	right.expectState("job", tt.Failed)
	right.expectHistory("job", "job blocked", "job ready", "job failed")
	failure := right.get("job").Outcome.GetFailure()
	if want := "only $0.000100 was left of the cap, and the lowest price of an attempt was $0.000200"; failure.GetReason() != taskv1.Reason_REASON_BUDGET_EXHAUSTED || failure.GetExplanation() != want {
		t.Errorf("it failed with {%v}, want %q", failure, want)
	}
}

// Giving a request up cancels its tasks, so not one that the same look has just claimed.
func TestALookDoesNotGiveUpTheRequestThatItClaimsFrom(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	left.submit("job", tt.Study("rail").Cap(100))
	owner := left.claim("job", costing(study, 100))
	left.submitChild(owner, "look", tt.Look("sea"))
	left.finish(owner, postpone(time.Millisecond))
	time.Sleep(5 * time.Millisecond)
	spent := &taskv1.ReportUsageRequest{Lease: owner, Usage: &taskv1.Usage{Microdollars: 100}}
	if _, err := left.ReportUsage(t.Context(), connect.NewRequest(spent)); err != nil {
		t.Fatal(err)
	}

	child := left.claim("job/look", costing(study, 100), offer(look))

	left.expectState("job", tt.Ready)
	left.finish(child, note("seen"))
	left.claim("", costing(study, 100))
	left.expectState("job", tt.Failed)
}

func TestTheWaitForACheaperWorkerBeginsAnewWhenWorkIsStartedAgain(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("job", tt.Study("rail").Cap(100))
	left.claim("", costing(study, 300))
	rewrite(t, left.pool, "job", func(job *taskv1.Task) {
		job.UnaffordableSince = timestamppb.New(job.UnaffordableSince.AsTime().Add(-15 * time.Minute))
	})
	left.stop(true)
	left.stop(false)

	right.claim("", costing(study, 300))
	right.expectState("job", tt.Ready)

	// When the start cannot be read, that is reported and the task is left.
	broken := serve(t, dbtest.Breaking(t, left.pool, "SELECT max(at) FROM stop_changes"), lease)
	if _, err := broken.tryClaim("worker", costing(study, 300)); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("claim = %v, want unavailable", err)
	}

	// As if the start were 15 minutes ago.
	if _, err := left.pool.Exec(t.Context(), "UPDATE stop_changes SET at = at - interval '15 minutes'"); err != nil {
		t.Fatal(err)
	}
	right.claim("", costing(study, 300))
	right.expectState("job", tt.Failed)
}

func TestPreflightNamesUnfinishedTasksThatThisProgramCannotFinish(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	left.submit("done", tt.Look("rail"))
	left.finish(left.claim("done", offer(look)), note("seen"))
	left.submit("known", tt.Look("sea"))
	left.submit("old", tt.Look("road"))
	rewrite(t, left.pool, "done", otherVersion)
	if err := scheduler.Preflight(t.Context(), left.pool); err != nil {
		t.Errorf("preflight = %v, although only a finished task has another version", err)
	}
	rewrite(t, left.pool, "old", otherVersion)
	err := scheduler.Preflight(t.Context(), left.pool)
	if want := "finish or cancel these first: old needs version 7 of " + look; err == nil || err.Error() != want {
		t.Errorf("preflight = %v, want %q", err, want)
	}
}

// takesOlder makes a contract look as if it had an older version, whose tasks are still
// taken because it has since gained one optional thing.
func takesOlder(t *testing.T, name string) {
	t.Helper()
	parts, err := contract.Shape(name)
	if err != nil {
		t.Fatal(err)
	}
	d, err := contract.Find(name)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(parts) && !d.Takes(0); i++ {
		contract.AddShape(name, 0, slices.Delete(slices.Clone(parts), i, i+1))
	}
}

func TestAWorkerGetsATaskOfAVersionThatIsStillTaken(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	takesOlder(t, study)
	left.submit("old", tt.Study("rail"))
	rewrite(t, left.pool, "old", func(t *taskv1.Task) { t.ContractVersion = 0 })
	if err := scheduler.Preflight(t.Context(), left.pool); err != nil {
		t.Errorf("preflight = %v", err)
	}
	left.claim("old", offer(study))
}

func TestPreflightChecksFinishedChildrenOnlyWhileTheirParentCanReplay(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	left.submit("job", tt.Study("rail"))
	job := left.claim("job", offer(study))
	left.submitChild(job, "facts", tt.Look("rail"))
	left.finish(left.claim("job/facts", offer(look)), note("fact"))
	left.submitChild(job, "report", tt.Draft("plain").Fill("sources", "facts"))
	rewrite(t, left.pool, "job/facts", otherVersion)
	check := func() {
		t.Helper()
		err := scheduler.Preflight(t.Context(), left.pool)
		if want := "finish or cancel these first: job needs version 7 of " + look; err == nil || err.Error() != want {
			t.Errorf("preflight = %v, want %q", err, want)
		}
	}
	check()
	left.finish(job, postpone(time.Nanosecond))
	check()
	left.finish(left.claim("job", offer(study)), handOff("report"))
	if err := scheduler.Preflight(t.Context(), left.pool); err != nil {
		t.Errorf("handed off parent cannot replay its finished child: %v", err)
	}
}

func TestAClaimEndsATaskThatNothingIsLeftToPayFor(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	left.spendCap()

	// An offer that costs nothing, later in the same request, still takes it.
	left.finish(left.claim("job", costing(study, 1), offer(study)), postpone(time.Nanosecond))

	// A failure that cannot be saved is reported.
	broken := serve(t, dbtest.Breaking(t, left.pool, "INSERT INTO transitions"), lease)
	if _, err := broken.tryClaim("worker", costing(study, 1)); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("claim = %v, want unavailable", err)
	}
	// Nor is the task given up while the claim of another offer for it failed so.
	broken = serve(t, dbtest.Breaking(t, left.pool, "INSERT INTO transitions"), lease)
	if _, err := broken.tryClaim("worker", costing(study, 1), offer(study)); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("claim = %v, want unavailable", err)
	}
	if tried := broken.logs.Find("storage failed", servertest.Fields{"action": "give up"}); len(tried) != 0 {
		t.Errorf("it was given up all the same: %v", tried)
	}

	// With nothing left, when work was last started does not matter.
	broken = serve(t, dbtest.Breaking(t, left.pool, "SELECT max(at) FROM stop_changes"), lease)
	broken.claim("", costing(study, 1))
	left.expectState("job", tt.Failed)
}

func TestAClaimThatFindsOtherWorkStillEndsATaskThatWaitedEnough(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("job", tt.Study("rail").Cap(100))
	left.claim("", costing(study, 300))
	rewrite(t, left.pool, "job", func(job *taskv1.Task) {
		job.UnaffordableSince = timestamppb.New(job.UnaffordableSince.AsTime().Add(-15 * time.Minute))
	})
	left.submit("first", tt.Look("rail"))
	left.submit("second", tt.Look("sea"))

	// A failure to end it is logged, and does not take the claim away.
	broken := serve(t, dbtest.Breaking(t, left.pool, "SELECT max(at) FROM stop_changes"), lease)
	broken.claim("first", costing(study, 300), offer(look))
	if tried := broken.logs.Find("storage failed", servertest.Fields{"action": "give up"}); len(tried) == 0 {
		t.Error("the failure to give it up was not logged")
	}
	left.expectState("job", tt.Ready)

	right.claim("second", costing(study, 300), offer(look))
	right.expectState("job", tt.Failed)
}

func TestAClaimOfOtherWorkLeavesATaskThatAnUntriedOfferMayTake(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	left.spendCap()
	left.submit("other", tt.Look("rail"))
	left.Service = scheduler.NewService(left.pool, left.logs.Logger(), scheduler.Options{
		Lease: lease, MonthlyBudget: math.MaxInt64, Paid: []string{study}, Routes: map[string][]string{study: {"plan"}},
		Human: func(string) bool { return false },
	})
	free := offer(study)
	free.Quota = "plan"

	// Registrations come after all ordinary work, so this one is not reached.
	claimed, err := left.Claim(t.Context(), connect.NewRequest(&taskv1.ClaimRequest{
		Worker: "ann", Offers: []*taskv1.Offer{costing(study, 1), offer(look)}, Registrations: []*taskv1.Offer{free},
	}))
	if err != nil || claimed.Msg.Task.GetId() != "other" {
		t.Fatalf("claimed {%v}, %v; want other", claimed, err)
	}
	left.expectState("job", tt.Ready)
}

func TestATaskIsNotGivenUpOnceWorkIsStoppedAfterItsPriceWasRefused(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	left.spendCap()
	pool, pause := dbtest.Pausing(t, left.pool, "commit")
	slow := serve(t, pool, lease)

	claimed := background(t, func() error { _, err := slow.tryClaim("ann", costing(study, 1)); return err })
	pause.Wait() // The refusal is saved.
	left.stop(true)
	pause.End()

	if err := claimed(); err != nil {
		t.Fatal(err)
	}
	left.expectState("job", tt.Ready)
	left.stop(false)
	left.claim("", costing(study, 1))
	left.expectState("job", tt.Failed)
}

func TestAStartAfterAPriceWasRefusedBeginsTheWaitAnew(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	left.submit("job", tt.Study("rail").Cap(100))
	left.claim("", costing(study, 300))
	rewrite(t, left.pool, "job", func(job *taskv1.Task) {
		job.UnaffordableSince = timestamppb.New(job.UnaffordableSince.AsTime().Add(-15 * time.Minute))
	})
	pool, pause := dbtest.Pausing(t, left.pool, "commit")
	slow := serve(t, pool, lease)

	// A lower price, so that the refusal has something to save.
	claimed := background(t, func() error { _, err := slow.tryClaim("ann", costing(study, 200)); return err })
	pause.Wait()
	left.stop(true)
	left.stop(false)
	pause.End()

	if err := claimed(); err != nil {
		t.Fatal(err)
	}
	left.expectState("job", tt.Ready)
}

// A contract that can be done for nothing, such as a comparison by rules, waits
// for whoever does that, however often the price is refused.
func TestATaskThatCanBeDoneForFreeIsNotGivenUp(t *testing.T) {
	t.Parallel()
	left, _ := start(t)
	left.Service = scheduler.NewService(left.pool, left.logs.Logger(), scheduler.Options{
		Lease: lease, MonthlyBudget: math.MaxInt64, Human: func(string) bool { return false },
	})
	left.spendCap()

	left.claim("", costing(study, 1))
	left.claim("job", costing(study, 1), offer(study))
}

// spendCap submits the task "job", has one attempt use all of its cap, and
// leaves it ready for another.
func (s server) spendCap() {
	s.t.Helper()
	s.submit("job", tt.Study("rail").Cap(100))
	first := s.claim("job", costing(study, 100))
	if err := s.tryReportUsage(first, 100); err != nil {
		s.t.Fatal(err)
	}
	s.finish(first, postpone(time.Nanosecond))
}
