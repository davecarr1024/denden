package pages_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/pages"
)

// History gives a long scheduler no transitions. The page of changes reads them
// of every ended request.
func (long) History(context.Context, *connect.Request[taskv1.HistoryRequest]) (*connect.Response[taskv1.HistoryResponse], error) {
	return connect.NewResponse(&taskv1.HistoryResponse{}), nil
}

func TestTheChangesSayHowLongEndedOnesTookAndWhatTheyUsed(t *testing.T) {
	t.Parallel()
	succeeded, failed := taskv1.State_STATE_SUCCEEDED, taskv1.State_STATE_FAILED
	attempt := func(quota string, reserved, used int64) *taskv1.Attempt {
		a := &taskv1.Attempt{Quota: quota, ReservedMicrodollars: reserved, State: taskv1.AttemptState_ATTEMPT_STATE_SUCCEEDED}
		if used > 0 {
			a.Usage = &taskv1.Usage{Microdollars: used}
		}
		return a
	}
	ended := func(id string, state taskv1.State, attempts ...*taskv1.Attempt) *taskv1.Task {
		root := asking(t, id, id, state)
		root.SubmittedAt = timestamppb.New(noon.Add(-2 * time.Hour))
		root.Attempts = attempts
		return root
	}
	moved := func(id string, to taskv1.State, before time.Duration) *taskv1.Transition {
		return &taskv1.Transition{Task: id, To: to, At: timestamppb.New(noon.Add(-before))}
	}
	scheduler := underWay{
		tasks: []*taskv1.Task{
			ended("done", succeeded, attempt("claude-plan", 500000, 300000)),
			{Id: "done/write", State: succeeded, Attempts: []*taskv1.Attempt{
				attempt("claude-plan", 500000, 0), attempt("codex-plan", 200000, 0), attempt("", 400000, 100000),
			}},
			ended("free", failed, attempt("", 0, 0)),
			ended("untaken", taskv1.State_STATE_CANCELLED),
		},
		history: []*taskv1.Transition{
			moved("done", taskv1.State_STATE_HANDED_OFF, time.Hour),
			moved("done/write", succeeded, 45*time.Minute),
			moved("done", succeeded, 30*time.Minute),
			moved("free", failed, time.Hour),
			moved("untaken", taskv1.State_STATE_CANCELLED, 105*time.Minute),
		},
	}
	answer, _ := open(scheduler, "/changes")
	if answer.Code != http.StatusOK {
		t.Fatalf("status = %d:\n%s", answer.Code, answer.Body)
	}
	rows := map[string]string{}
	for _, row := range strings.Split(answer.Body.String(), `<tr data-task="`)[1:] {
		id, rest, _ := strings.Cut(row, `"`)
		rows[id], _, _ = strings.Cut(rest, "</tr>")
	}
	for id, want := range map[string]string{
		"done":    "<td>1h30m0s</td><td>$0.1000; $0.8000 of the cap used on claude-plan; $0.2000 of the cap used on codex-plan</td>",
		"free":    "<td>1h0m0s</td><td>$0.0000</td>",
		"untaken": "<td>15m0s</td><td>$0.0000</td>",
	} {
		if !strings.HasSuffix(rows[id], want) {
			t.Errorf("%s does not end with %s:\n%s", id, want, rows[id])
		}
	}

}

// counted is a scheduler that counts what a page reads of each request. The
// reads of one of them may hang until they are given up.
type counted struct {
	underWay
	hangs            string
	mu               sync.Mutex
	trees, histories map[string]int
}

func (c *counted) read(ctx context.Context, counts *map[string]int, root string) error {
	c.mu.Lock()
	if *counts == nil {
		*counts = map[string]int{}
	}
	(*counts)[root]++
	c.mu.Unlock()
	if root == c.hangs {
		<-ctx.Done()
		return connect.NewError(connect.CodeDeadlineExceeded, ctx.Err())
	}
	return nil
}

func (c *counted) List(ctx context.Context, r *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	if r.Msg.Root != "" {
		if err := c.read(ctx, &c.trees, r.Msg.Root); err != nil {
			return nil, err
		}
	}
	return c.underWay.List(ctx, r)
}

func (c *counted) History(ctx context.Context, r *connect.Request[taskv1.HistoryRequest]) (*connect.Response[taskv1.HistoryResponse], error) {
	if err := c.read(ctx, &c.histories, r.Msg.Root); err != nil {
		return nil, err
	}
	return c.underWay.History(ctx, r)
}

// visits opens the page of changes of one server again and again, and returns
// its rows.
func visits(t *testing.T, tasks taskv1connect.TaskServiceClient) func() map[string]string {
	t.Helper()
	handler := pages.Handler(around(tasks), "denden", "", nil)
	return func() map[string]string {
		t.Helper()
		answer := httptest.NewRecorder()
		handler.ServeHTTP(answer, httptest.NewRequest(http.MethodGet, "/changes", nil))
		if answer.Code != http.StatusOK {
			t.Fatalf("status = %d:\n%s", answer.Code, answer.Body)
		}
		rows := map[string]string{}
		for _, row := range strings.Split(answer.Body.String(), `<tr data-task="`)[1:] {
			id, rest, _ := strings.Cut(row, `"`)
			rows[id], _, _ = strings.Cut(rest, "</tr>")
		}
		return rows
	}
}

// done is a request that ended after an hour and a half, with one attempt that
// set money aside.
func done(t *testing.T, id string, used int64) *taskv1.Task {
	t.Helper()
	root := asking(t, id, id, taskv1.State_STATE_SUCCEEDED)
	root.SubmittedAt = timestamppb.New(noon.Add(-2 * time.Hour))
	a := &taskv1.Attempt{ReservedMicrodollars: 200000}
	if used > 0 {
		a.Usage = &taskv1.Usage{Microdollars: used}
	}
	root.Attempts = []*taskv1.Attempt{a}
	return root
}

func ending(ids ...string) (history []*taskv1.Transition) {
	for _, id := range ids {
		history = append(history, &taskv1.Transition{Task: id, To: taskv1.State_STATE_SUCCEEDED, At: timestamppb.New(noon.Add(-30 * time.Minute))})
	}
	return history
}

func TestTheChangesReadAgainOnlyWhatCanStillChange(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		open := done(t, "open", 0)
		scheduler := &counted{underWay: underWay{tasks: []*taskv1.Task{done(t, "paid", 100000), open}, history: ending("paid", "open")}}
		visit := visits(t, scheduler)
		expect := func(cost string, paidTrees, openTrees int) {
			t.Helper()
			rows := visit()
			if want := "<td>1h30m0s</td><td>" + cost + "</td>"; !strings.HasSuffix(rows["open"], want) {
				t.Errorf("open does not end with %s:\n%s", want, rows["open"])
			}
			if got := scheduler.trees; got["paid"] != paidTrees || got["open"] != openTrees {
				t.Errorf("trees read = %v, want %d of paid and %d of open", got, paidTrees, openTrees)
			}
			if got := scheduler.histories; got["paid"] != 1 || got["open"] != 1 {
				t.Errorf("histories read = %v, want each once", got)
			}
		}
		unknown := "$0.0000 and $0.2000 set aside, real cost unknown"
		expect(unknown, 1, 1)
		open.Attempts[0].Usage = &taskv1.Usage{Microdollars: 100000}
		expect(unknown, 1, 1) // It is not yet time to look again.
		time.Sleep(time.Minute)
		expect("$0.1000", 1, 2)
		time.Sleep(time.Minute)
		expect("$0.1000", 1, 2)
	})
}

func TestACostOfAChangeWithATaskThatHasNotEndedIsReadAgainSoon(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		child := &taskv1.Task{Id: "left/write", State: taskv1.State_STATE_RUNNING}
		scheduler := &counted{underWay: underWay{tasks: []*taskv1.Task{done(t, "left", 100000), child}, history: ending("left")}}
		visit := visits(t, scheduler)
		expect := func(cost string, trees int) {
			t.Helper()
			row := visit()["left"]
			if want := "<td>1h30m0s</td><td>" + cost + "</td>"; !strings.HasSuffix(row, want) {
				t.Errorf("left does not end with %s:\n%s", want, row)
			}
			if got := scheduler.trees["left"]; got != trees {
				t.Errorf("trees read = %d, want %d", got, trees)
			}
		}
		expect("$0.1000", 1)
		child.State = taskv1.State_STATE_SUCCEEDED
		child.Attempts = []*taskv1.Attempt{{Usage: &taskv1.Usage{Microdollars: 100000}}}
		time.Sleep(time.Minute)
		expect("$0.2000", 2)
		time.Sleep(time.Hour)
		expect("$0.2000", 2) // All have ended and reported, so it is kept for good.
	})
}

func TestACostThatAnAttemptWithNothingSetAsideMayStillReportIsReadAgainLater(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		free := done(t, "free", 0)
		free.Attempts[0].ReservedMicrodollars = 0
		scheduler := &counted{underWay: underWay{tasks: []*taskv1.Task{free}, history: ending("free")}}
		visit := visits(t, scheduler)
		expect := func(cost string, trees int) {
			t.Helper()
			row := visit()["free"]
			if want := "<td>1h30m0s</td><td>" + cost + "</td>"; !strings.HasSuffix(row, want) {
				t.Errorf("free does not end with %s:\n%s", want, row)
			}
			if got := scheduler.trees["free"]; got != trees {
				t.Errorf("trees read = %d, want %d", got, trees)
			}
		}
		expect("$0.0000", 1)
		free.Attempts[0].Usage = &taskv1.Usage{Microdollars: 100000}
		time.Sleep(time.Minute)
		expect("$0.0000", 1)
		time.Sleep(time.Hour)
		expect("$0.1000", 2)
		time.Sleep(time.Hour)
		expect("$0.1000", 2)
	})
}

func TestACostThatCannotBeReadAgainIsKeptAndTriedAfterAWhile(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		scheduler := &counted{underWay: underWay{tasks: []*taskv1.Task{done(t, "open", 0)}, history: ending("open")}}
		visit := visits(t, scheduler)
		expect := func(trees int) {
			t.Helper()
			row := visit()["open"]
			if want := "<td>$0.0000 and $0.2000 set aside, real cost unknown</td>"; !strings.HasSuffix(row, want) {
				t.Errorf("open does not end with %s:\n%s", want, row)
			}
			if got := scheduler.trees["open"]; got != trees {
				t.Errorf("trees read = %d, want %d", got, trees)
			}
		}
		expect(1)
		scheduler.failTree = true
		time.Sleep(time.Minute)
		expect(2)
		expect(2)
		time.Sleep(time.Minute)
		expect(3)
	})
}

// lostOnce is a scheduler whose first read of a tree hangs until it is given up.
type lostOnce struct {
	underWay
	trees atomic.Int32
}

func (l *lostOnce) List(ctx context.Context, r *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	if r.Msg.Root != "" && l.trees.Add(1) == 1 {
		<-ctx.Done()
		return nil, connect.NewError(connect.CodeDeadlineExceeded, ctx.Err())
	}
	return l.underWay.List(ctx, r)
}

func TestAVisitThatCouldNotReadACostDoesNotEraseWhatAnotherRead(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		scheduler := &lostOnce{underWay: underWay{tasks: []*taskv1.Task{done(t, "open", 0)}, history: ending("open")}}
		visit := visits(t, scheduler)
		var slow sync.WaitGroup
		slow.Go(func() { visit() })
		synctest.Wait() // It now hangs, with nothing kept yet.
		visit()
		slow.Wait()

		scheduler.failTree = true
		want := "<td>$0.0000 and $0.2000 set aside, real cost unknown</td>"
		if row := visit()["open"]; !strings.HasSuffix(row, want) {
			t.Errorf("open does not end with %s:\n%s", want, row)
		}
	})
}

func TestWhatIsKeptOfAChangeThatIsNoLongerListedIsForgotten(t *testing.T) {
	t.Parallel()
	tasks := []*taskv1.Task{done(t, "paid", 100000)}
	scheduler := &counted{underWay: underWay{tasks: tasks, history: ending("paid")}}
	visit := visits(t, scheduler)
	visit()
	scheduler.tasks = nil
	visit()
	scheduler.tasks = tasks
	visit()
	if trees, histories := scheduler.trees["paid"], scheduler.histories["paid"]; trees != 2 || histories != 2 {
		t.Errorf("read %d trees and %d histories, want 2 of each", trees, histories)
	}
}

func TestTheChangesLoseOnlyTheCellThatCouldNotBeRead(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		failTree, failsHistory bool
		want                   string
	}{
		"tree":    {failTree: true, want: "<td>1h30m0s</td><td></td>"},
		"history": {failsHistory: true, want: "<td></td><td>$0.1000</td>"},
	} {
		scheduler := &counted{underWay: underWay{
			tasks: []*taskv1.Task{done(t, "paid", 100000)}, history: ending("paid"),
			failTree: test.failTree, failsHistory: test.failsHistory,
		}}
		visit := visits(t, scheduler)
		if row := visit()["paid"]; !strings.HasSuffix(row, test.want) {
			t.Errorf("without the %s, the row does not end with %s:\n%s", name, test.want, row)
		}
		scheduler.failTree, scheduler.failsHistory = false, false
		if row, want := visit()["paid"], "<td>1h30m0s</td><td>$0.1000</td>"; !strings.HasSuffix(row, want) {
			t.Errorf("once the %s can be read, the row does not end with %s:\n%s", name, want, row)
		}
	}
}

func TestAChangeThatIsSlowToReadDoesNotHoldUpTheOthers(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		tasks := []*taskv1.Task{done(t, "slow", 100000), done(t, "quick", 100000), asking(t, "busy", "busy", taskv1.State_STATE_READY)}
		scheduler := &counted{hangs: "slow", underWay: underWay{tasks: tasks, history: ending("slow", "quick")}}
		visit := visits(t, scheduler)

		start := time.Now()
		rows := visit()
		if took := time.Since(start); took != time.Second {
			t.Errorf("the page took %s, want 1s", took)
		}
		if !strings.Contains(rows["busy"], "<br>now planning") {
			t.Errorf("busy does not say what it does:\n%s", rows["busy"])
		}
		for _, id := range []string{"slow", "quick"} {
			if !strings.HasSuffix(rows[id], "<td></td><td></td>") {
				t.Errorf("%s has cells that were not read:\n%s", id, rows[id])
			}
		}

		time.Sleep(time.Second)
		rows = visit() // What was never tried comes first.
		if want := "<td>1h30m0s</td><td>$0.1000</td>"; !strings.HasSuffix(rows["quick"], want) {
			t.Errorf("quick does not end with %s:\n%s", want, rows["quick"])
		}

		scheduler.hangs = "busy"
		rows = visit()
		if strings.Contains(rows["busy"], "<br>now ") || !strings.HasSuffix(rows["slow"], "<td>1h30m0s</td><td>$0.1000</td>") {
			t.Errorf("want only what busy does left out:\n%s\n%s", rows["busy"], rows["slow"])
		}
	})
}
