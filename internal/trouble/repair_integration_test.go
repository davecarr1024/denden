//go:build integration

package trouble_test

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	decisionv1 "github.com/davecarr1024/denden/gen/denden/decision/v1"
	proposalv1 "github.com/davecarr1024/denden/gen/denden/proposal/v1"
	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/testkit/dbtest"
	"github.com/davecarr1024/denden/internal/trouble"
)

// head is the commit of the server in these tests.
var head = strings.Repeat("c", 40)

// later reads the requests for repairs as the database's clock will after a while.
type later struct {
	taskv1connect.TaskServiceClient
	by  time.Duration
	err error
}

func (l *later) List(ctx context.Context, r *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	if r.Msg.IdPrefix == "" {
		return l.TaskServiceClient.List(ctx, r)
	}
	if l.err != nil {
		return nil, l.err
	}
	got, err := l.TaskServiceClient.List(ctx, r)
	if err == nil {
		got.Msg.ReadAt = timestamppb.New(got.Msg.ReadAt.AsTime().Add(l.by))
	}
	return got, err
}

func releasedDen(t *testing.T) (*den, *later) {
	t.Helper()
	d := newDen(t)
	clock := &later{TaskServiceClient: d.tasks.TaskServiceClient}
	d.tasks.TaskServiceClient = clock
	d.s.Commit = head
	return d, clock
}

// breaks makes a request, not of the owner's, fail in a program of the server's commit.
func (d *den) breaks(key, why string) {
	d.t.Helper()
	d.attempt(key, &taskv1.FinishRequest{Result: &taskv1.FinishRequest_Failure{
		Failure: &taskv1.Failure{Reason: taskv1.Reason_REASON_INVALID_INPUT, Explanation: why}}})
}

func (d *den) attempt(key string, finish *taskv1.FinishRequest) {
	d.t.Helper()
	ctx := d.t.Context()
	if err := propose.Ask(ctx, d.tasks, key, head, "Review this."); err != nil {
		d.t.Fatal(err)
	}
	claimed, err := d.tasks.Claim(ctx, connect.NewRequest(&taskv1.ClaimRequest{Worker: "w", Offers: []*taskv1.Offer{{
		Contract: propose.Propose.Name, ContractVersion: propose.Propose.Version, Implementation: "i", ImplementationVersion: "1",
		Build: head,
	}}}))
	if err != nil {
		d.t.Fatal(err)
	}
	finish.Lease = claimed.Msg.Lease
	if _, err := d.tasks.Finish(ctx, connect.NewRequest(finish)); err != nil {
		d.t.Fatal(err)
	}
}

func (d *den) brings(why string, keys ...string) {
	d.t.Helper()
	for _, key := range keys {
		d.breaks(key, why)
	}
}

// repairs returns the requests that Denden started by itself.
func (d *den) repairs() []*taskv1.Task {
	d.t.Helper()
	got, err := d.tasks.TaskServiceClient.List(d.t.Context(), connect.NewRequest(&taskv1.ListRequest{Roots: true, IdPrefix: "fix-release-"}))
	if err != nil {
		d.t.Fatal(err)
	}
	return got.Msg.Tasks
}

func (d *den) expectRepairs(want int) {
	d.t.Helper()
	if got := d.repairs(); len(got) != want {
		d.t.Fatalf("%d repairs, want %d: %v", len(got), want, got)
	}
}

func (d *den) end(repair *taskv1.Task) {
	d.t.Helper()
	if _, err := d.tasks.TaskServiceClient.Cancel(d.t.Context(), connect.NewRequest(&taskv1.CancelRequest{Id: repair.Id, Reason: "done"})); err != nil {
		d.t.Fatal(err)
	}
}

// press puts the card of the only case in front of the owner, who answers it.
func (d *den) press(choice string) {
	d.t.Helper()
	if code := tap(d.t, d.s, "same-origin", report(d.t, d.s).Cases[0].Key); code != http.StatusSeeOther {
		d.t.Fatal(code)
	}
	id, _ := d.card()
	d.answer(id, &decisionv1.Response{Choice: choice})
}

func wishOf(t *testing.T, task *taskv1.Task) string {
	t.Helper()
	asked := &proposalv1.ProposeRequest{}
	if err := task.Input.UnmarshalTo(asked); err != nil || asked.Repository.GetCommit() != head {
		t.Fatal(asked, err)
	}
	return asked.Wish
}

func TestWhatCameWithAReleaseIsAskedAboutByItselfAndOnce(t *testing.T) {
	d, _ := releasedDen(t)
	d.brings("no file", "ask-1", "ask-2")

	d.look()
	d.look()

	d.expectRepairs(1)
	repair := d.repairs()[0]
	wish := wishOf(t, repair)
	if repair.Contract != propose.Propose.Name || repair.CapMicrodollars != 2_000_000 || repair.Origin.GetKind() != "denden" ||
		propose.FromBox(repair.Id) || !strings.Contains(wish, "needs a repair: New since the last release: ") ||
		!strings.Contains(wish, "What happened:\nno file") {
		t.Fatal(repair, wish)
	}
	if got := report(t, d.s).Cases; len(got) != 1 {
		t.Fatal("the case is not listed", got)
	}
	// Another server, or this one after a restart, starts nothing more.
	other := d.service(d.pool)
	other.Commit = head
	if err := other.Look(t.Context()); err != nil {
		t.Fatal(err)
	}
	d.expectRepairs(1)
	// Nor does the button of the same case, and the answer is taken.
	d.press("fix")
	d.look()
	if len(d.asked) != 0 || len(report(t, d.s).Cases) != 0 {
		t.Fatal(d.asked)
	}
}

func TestOnceARepairEndedTheButtonAsksInTheSameWords(t *testing.T) {
	d, _ := releasedDen(t)
	d.brings("no file", "ask-1", "ask-2")
	d.look()
	repair := d.repairs()[0]
	d.press("fix")
	// Whether it goes on cannot be read, so the answer waits.
	d.tasks.unread = repair.Id
	d.look()
	d.tasks.unread = ""
	d.end(repair)
	broken := d.service(dbtest.Breaking(t, d.pool, "SELECT pg_advisory_xact_lock"))
	broken.Commit = head
	if err := broken.Look(t.Context()); err != nil || len(d.asked) != 0 {
		t.Fatal(d.asked, err)
	}

	d.look()

	if len(d.asked) != 1 {
		t.Fatal(d.asked)
	}
	for _, wish := range d.asked {
		if wish != wishOf(t, repair) {
			t.Errorf("the button asked %q, and Denden %q", wish, wishOf(t, repair))
		}
	}
}

func TestOneRepairAtATimeAndOneADay(t *testing.T) {
	d, clock := releasedDen(t)
	d.brings("no file", "ask-1", "ask-2")
	d.brings("no disk", "ask-3", "ask-4")
	d.look()
	d.expectRepairs(1)
	first := d.repairs()[0]
	// However long it goes on, no other starts beside it.
	clock.by = 48 * time.Hour
	d.look()
	d.expectRepairs(1)

	d.end(first)
	clock.by = 23 * time.Hour
	d.look()
	d.expectRepairs(1)

	clock.by = 25 * time.Hour
	d.look()
	d.expectRepairs(2)

	// Each cause had its one.
	for _, repair := range d.repairs() {
		if repair.Id != first.Id {
			d.end(repair)
		}
	}
	clock.by = 72 * time.Hour
	d.look()
	d.expectRepairs(2)
}

func TestNoRepairStartsWhileItMayNot(t *testing.T) {
	for name, prevent := range map[string]func(*den){
		"Den is stopped": func(d *den) {
			s := trouble.New(d.pool, d.tasks, func(context.Context) (bool, error) { return true, nil }, slog.New(slog.DiscardHandler))
			s.Root, s.Settle, s.Ask, s.Commit = noDisk, 0, d.s.Ask, head
			d.s = s
		},
		"the server has just started": func(d *den) { d.s.Settle = time.Hour },
		"no request can be started":   func(d *den) { d.s.NoRequests = true },
		"there is no Ask":             func(d *den) { d.s.Ask = nil },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d, _ := releasedDen(t)
			d.brings("no file", "ask-1", "ask-2")
			prevent(d)
			d.look()
			d.expectRepairs(0)
		})
	}
}

func TestNoOtherKindOfCaseStartsARepair(t *testing.T) {
	d, _ := releasedDen(t)
	d.fail(propose.NewWishKey(), "A wish.", "broke")
	d.fail(propose.NewWishKey(), "Another.", "broke")
	d.breaks("ask-1", "only once")
	d.fail("ask-2", "Review this.", "there before")
	d.brings("there before", "ask-3", "ask-4")
	d.s.WentBack = "abcdef012345 "

	d.look()

	if got := report(t, d.s).Cases; len(got) < 5 {
		t.Fatal("too few cases to tell", got)
	}
	d.expectRepairs(0)
}

func TestTheFailureOfARepairStartsNoRepair(t *testing.T) {
	d, _ := releasedDen(t)
	d.breaks("ask-1", "no file")
	d.attempt("fix-abc", &taskv1.FinishRequest{Result: &taskv1.FinishRequest_RetryBecause{RetryBecause: "no file"}})

	d.look()

	got := report(t, d.s).Cases
	if len(got) != 1 || got[0].Task != "fix-abc" || !strings.HasPrefix(got[0].Title, "New since") {
		t.Fatal(got)
	}
	d.expectRepairs(0)
}

func TestWhatSomebodyAnsweredStartsNoRepair(t *testing.T) {
	for name, answer := range map[string]func(*den){
		"dismissed": func(d *den) {
			d.press("no")
			d.look()
		},
		"an answer that could not be acted on yet": func(d *den) {
			d.press("fix")
			d.s.Ask = func(context.Context, string, string) error { return errors.New("broken") }
		},
		"acted on before there were marks": func(d *den) { d.exec("UPDATE troubles SET handled = 'fix'") },
		"dismissed, and back under another key": func(d *den) {
			d.press("no")
			d.look()
			d.exec("UPDATE troubles SET seen_at = seen_at - interval '1 hour' WHERE starts_with(key, 'cause|')")
			d.look()
			d.breaks("ask-5", "no file")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d, _ := releasedDen(t)
			d.brings("no file", "ask-1", "ask-2")
			d.s.Settle = time.Hour
			d.look()
			answer(d)
			d.s.Settle = 0
			d.look()
			d.look()
			d.expectRepairs(0)
		})
	}
}

func TestACardThatNobodyAnsweredDoesNotHoldARepairBack(t *testing.T) {
	d, _ := releasedDen(t)
	d.brings("no file", "ask-1", "ask-2")
	d.s.Settle = time.Hour
	d.look()
	tap(t, d.s, "same-origin", "cause|ask-2|no file")
	id, _ := d.card()
	d.s.Settle = 0
	// Whether it was answered cannot be read.
	d.tasks.unread = id
	d.look()
	d.expectRepairs(0)
	d.tasks.unread = ""

	d.look()

	d.expectRepairs(1)
}

func TestTheButtonOfAnyOtherCauseAsksAsBefore(t *testing.T) {
	d, _ := releasedDen(t)
	d.breaks("ask-1", "only once")
	d.look()
	d.press("fix")
	d.look()
	if len(d.asked) != 1 {
		t.Fatal(d.asked)
	}
	d.expectRepairs(0)
}

func TestARepairThatCannotBeStartedIsTriedAgain(t *testing.T) {
	d, clock := releasedDen(t)
	d.brings("no file", "ask-1", "ask-2")
	broken := errors.New("broken")
	for _, fail := range []func(bool){
		func(on bool) { d.tasks.submit = map[bool]error{true: broken}[on] },
		func(on bool) { clock.err = map[bool]error{true: broken}[on] },
		func(on bool) { d.tasks.unread = map[bool]string{true: "ask-2"}[on] },
	} {
		fail(true)
		d.look() // The look itself succeeds.
		fail(false)
		d.expectRepairs(0)
	}
	for _, text := range []string{"pg_try_advisory_xact_lock", "starts_with(key, $3)"} {
		s := d.service(dbtest.Breaking(t, d.pool, text))
		s.Commit = head
		if err := s.Look(t.Context()); err != nil {
			t.Fatal(err)
		}
		d.expectRepairs(0)
	}
	// Another server is about to start one.
	other, err := d.pool.Begin(t.Context())
	if err == nil {
		_, err = other.Exec(t.Context(), "SELECT pg_advisory_xact_lock(7310023)")
	}
	if err != nil {
		t.Fatal(err)
	}
	d.look()
	d.expectRepairs(0)
	if err := other.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}

	d.look()

	d.expectRepairs(1)
}
