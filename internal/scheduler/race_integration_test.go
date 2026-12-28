//go:build integration

package scheduler_test

import (
	"fmt"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/testkit/eventually"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

const racers = 20

// race makes calls at the same moment, half of them on each server, and
// returns their results.
func race[R any](left, right server, call func(s server, racer int) (R, error)) []R {
	left.t.Helper()
	type result struct {
		got R
		err error
	}
	results := make(chan result, racers)
	begin := make(chan struct{})
	for racer := range racers {
		s := left
		if racer%2 == 1 {
			s = right
		}
		go func() {
			<-begin
			got, err := call(s, racer)
			results <- result{got, err}
		}()
	}
	close(begin)
	var all []R
	for range racers {
		r := eventually.Receive(left.t, limit, "every racer to finish", results)
		if r.err != nil {
			left.t.Fatalf("a racer failed: %v", r.err)
		}
		all = append(all, r.got)
	}
	return all
}

// refusals passes on every error but a refusal, whose code it returns.
func refusals(err error) (connect.Code, error) {
	if connect.CodeOf(err) == connect.CodeFailedPrecondition {
		return connect.CodeFailedPrecondition, nil
	}
	return 0, err
}

func TestRacingClaimsGiveEachTaskToOneWorker(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("big", tt.Study("rail"))
	big := left.claim("big", offer(study))
	var ids []string
	for i := range 6 {
		key := fmt.Sprintf("task-%d", i)
		left.submitChild(big, key, tt.Look(key))
		left.submit(key, tt.Look(key))
		ids = append(ids, "big/"+key, key)
	}

	claims := race(left, right, func(s server, racer int) ([]string, error) {
		var mine []string
		for {
			claimed, err := s.tryClaim(fmt.Sprintf("worker-%d", racer), offer(look))
			if err != nil || claimed.Task == nil {
				return mine, err
			}
			mine = append(mine, claimed.Task.Id)
		}
	})

	claimed := map[string]bool{}
	for _, mine := range claims {
		for _, id := range mine {
			if claimed[id] {
				t.Errorf("%s was given to two workers", id)
			}
			claimed[id] = true
		}
	}
	for _, id := range ids {
		if attempts := left.get(id).Attempts; !claimed[id] || len(attempts) != 1 {
			t.Errorf("%s was claimed: %t, with attempts %v; want one", id, claimed[id], attempts)
		}
	}
}

func TestRacingSubmitsOfOneKeyCreateOneTask(t *testing.T) {
	t.Parallel()
	left, right := start(t)

	submitted := race(left, right, func(s server, _ int) (*taskv1.Task, error) {
		return s.trySubmit(tt.Look("rail").Request("job", nil))
	})

	stored := left.get("job")
	for _, got := range submitted {
		if !proto.Equal(got, stored) {
			t.Errorf("a racer received {%v}, want {%v}", got, stored)
		}
	}
	left.expectHistory("job", "job blocked", "job ready")
}

func TestRacingSubmitsOfDifferentWorkHaveOneWinner(t *testing.T) {
	t.Parallel()
	left, right := start(t)

	codes := race(left, right, func(s server, racer int) (connect.Code, error) {
		_, err := s.trySubmit(tt.Look(fmt.Sprint(racer)).Request("job", nil))
		return refusals(err)
	})

	expectWinners(t, codes, 1)
	left.expectHistory("job", "job blocked", "job ready")
}

func TestRacingResultsHaveOneWinner(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("job", tt.Look("rail"))
	held := left.claim("job", offer(look))

	codes := race(left, right, func(s server, racer int) (connect.Code, error) {
		_, err := s.tryFinish(held, note(fmt.Sprint(racer)))
		return refusals(err)
	})

	expectWinners(t, codes, 1)
	left.expectHistory("job", "job blocked", "job ready", "job running", "job succeeded")
}

func expectWinners(t *testing.T, codes []connect.Code, want int) {
	t.Helper()
	winners := 0
	for _, code := range codes {
		if code == 0 {
			winners++
		}
	}
	if winners != want {
		t.Errorf("%d racers won, want %d", winners, want)
	}
}

func TestACapHoldsWhileClaimsRace(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("job", tt.Study("rail").Cap(35))
	job := left.claim("job", offer(study))
	for i := range racers {
		left.submitChild(job, fmt.Sprintf("part-%d", i), tt.Study("rail"))
	}

	claims := race(left, right, func(s server, _ int) (*taskv1.Lease, error) {
		claimed, err := s.tryClaim("ann", costing(study, 10))
		return claimed.GetLease(), err
	})

	var winners []*taskv1.Lease
	for _, held := range claims {
		if held != nil {
			winners = append(winners, held)
		}
	}
	if len(winners) != 3 {
		t.Fatalf("%d attempts at 10 each started under a cap of 35, want 3", len(winners))
	}
	// Money that turns out not to be spent becomes available again, once the
	// attempt has ended.
	right.finish(winners[0], note("cheap"))
	if err := right.tryReportUsage(winners[0], 0); err != nil {
		t.Fatal(err)
	}
	if claimed, err := left.tryClaim("ann", costing(study, 10)); err != nil || claimed.Task == nil {
		t.Errorf("claimed {%v}, %v; want another attempt", claimed, err)
	}
	left.claim("", costing(study, 10))
}

func TestCommandsOnOneTreeTakeTurns(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("job", tt.Look("rail"))
	left.submit("other", tt.Look("sea"))
	pool, pause := dbtest.Pausing(t, left.pool, "SELECT record FROM tasks")
	slow := serve(t, pool, lease)

	first := background(t, func() error { _, err := slow.tryClaim("first", offer(look)); return err })
	pause.Wait()
	second := background(t, func() error { return right.tryCancel("job") })
	dbtest.WaitUntilBlocked(t, left.pool)
	// Another tree is not held up.
	if err := right.tryCancel("other"); err != nil {
		t.Fatal(err)
	}
	pause.End()

	for _, finished := range []func() error{first, second} {
		if err := finished(); err != nil {
			t.Fatal(err)
		}
	}
	left.expectHistory("job", "job blocked", "job ready", "job running", "job cancelled")
}

func TestACommandWaitsForATreeThatDoesNotExistYet(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	pool, pause := dbtest.Pausing(t, left.pool, "FOR UPDATE")
	slow := serve(t, pool, lease)

	cancelled := background(t, func() error { return slow.tryCancel("job") })
	pause.Wait()
	submitted := background(t, func() error { _, err := right.trySubmit(tt.Look("rail").Request("job", nil)); return err })
	// Otherwise the cancellation would go on to change a tree that it has not
	// locked.
	dbtest.WaitUntilBlocked(t, left.pool)
	pause.End()

	expectError(t, cancelled(), connect.CodeNotFound, `no task "job"`)
	if err := submitted(); err != nil {
		t.Fatal(err)
	}
	left.expectState("job", tt.Ready)
}

func TestALeaseCanRunOutWhileACommandWaitsItsTurn(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("job", tt.Look("rail"))
	held := left.claim("job", offer(look))
	rival, err := left.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rival.Exec(t.Context(), "SELECT FROM trees FOR UPDATE"); err != nil {
		t.Fatal(err)
	}

	finished := background(t, func() error { _, err := right.tryFinish(held, note("late")); return err })
	dbtest.WaitUntilBlocked(t, left.pool)
	rewrite(t, rival, "job", func(stored *taskv1.Task) {
		var now time.Time
		if err := rival.QueryRow(t.Context(), "SELECT clock_timestamp()").Scan(&now); err != nil {
			t.Fatal(err)
		}
		stored.Attempts[0].Deadline = timestamppb.New(now)
	})
	if err := rival.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}

	expectError(t, finished(), connect.CodeFailedPrecondition, "attempt 1 of job is over")
	left.expectState("job", tt.Ready)
}

func TestExpiryIsRecordedOnceWhenServersRace(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("job", tt.Look("rail"))
	left.hasty().claim("job", offer(look))

	race(left, right, func(s server, _ int) (any, error) { return nil, s.ExpireLeases(t.Context()) })

	left.expectHistory("job", "job blocked", "job ready", "job running", "job ready")
}

// Each tree answers the other's question on the way to its own answer.
func TestTreesThatStoreTheSameViewsDoNotDeadlock(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	children := map[string]*taskv1.Lease{}
	for root, styles := range map[string][2]string{"one": {"plain", "grand"}, "two": {"grand", "plain"}} {
		left.submit(root, tt.Draft(styles[0]))
		held := left.claim(root, offer(draft))
		left.submitChild(held, "child", tt.Draft(styles[1]))
		left.finish(held, handOff("child"))
		children[root] = left.claim(root+"/child", offer(draft))
	}
	pool, pause := dbtest.Pausing(t, left.pool, "INSERT INTO views")
	slow := serve(t, pool, lease)

	one := background(t, func() error { _, err := slow.tryFinish(children["one"], note("one")); return err })
	pause.Wait()
	two := background(t, func() error { _, err := right.tryFinish(children["two"], note("two")); return err })
	dbtest.WaitUntilBlocked(t, left.pool)
	pause.End()

	for root, finished := range map[string]func() error{"one": one, "two": two} {
		if err := finished(); err != nil {
			t.Errorf("finish %s: %v", root, err)
		}
		left.expectNote(root, root)
	}
	left.expectViews(draft, "one", "one")
}

// The retirement starts first but the worker cannot see it when it claims.
func TestAnAttemptCannotPublishAcrossAnUncommittedRetirement(t *testing.T) {
	t.Parallel()
	left, right := start(t)
	left.submit("first", tt.Look("rail"))
	right.submit("second", tt.Look("rail"))
	left.finish(left.claim("first", offer(look)), note("wrong"))
	retiring := dbtest.Begin(t, left.pool)
	if _, err := retiring.Exec(t.Context(), "UPDATE views SET retired_at = now(), retired_reason = 'wrong'"); err != nil {
		t.Fatal(err)
	}
	second := right.claim("second", offer(look))
	if err := retiring.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}

	right.finish(second, note("wrong again"))

	left.expectNote("second", "wrong again")
	left.submit("third", tt.Look("rail"))
	left.expectState("third", tt.Ready)
	left.expectViews(look, "wrong")
}

// A retry gets the children it already has back, with their old results. Its
// own result may then carry the fault that was retired.
func TestARetryWithChildrenStoresNothingAcrossARetirement(t *testing.T) {
	t.Parallel()
	for name, last := range map[string]*taskv1.FinishRequest{
		"await":   note("wrong"),
		"handoff": handOff("part"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			left, right := start(t)
			left.submit("first", tt.Look("rail"))
			right.submit("second", tt.Look("rail"))
			first := left.claim("first", offer(look))
			second := right.claim("second", offer(look))
			right.submitChild(second, "part", tt.Look("signal"))
			right.finish(right.claim("second/part", offer(look)), note("wrong"))
			left.finish(first, note("wrong"))
			rewrite(t, right.pool, "second", func(stored *taskv1.Task) { stored.Attempts[0].Deadline = stored.SubmittedAt })
			right.expire()
			if _, err := left.pool.Exec(t.Context(), "UPDATE views SET retired_at = now(), retired_reason = 'wrong'"); err != nil {
				t.Fatal(err)
			}
			rewrite(t, right.pool, "second", func(stored *taskv1.Task) { stored.NotBefore = stored.SubmittedAt })
			retry := right.claim("second", offer(look))
			right.submitChild(retry, "part", tt.Look("signal"))
			right.expectNote("second/part", "wrong")

			right.finish(retry, last)

			right.expectNote("second", "wrong")
			left.expectViews(look, "wrong", "wrong")
			left.submit("third", tt.Look("rail"))
			left.expectState("third", tt.Ready)
		})
	}
}
