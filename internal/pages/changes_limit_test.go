package pages_test

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/internal/pages"
)

// noting notes the requests whose history or tree is read.
type noting struct {
	underWay
	histories, trees *[]string
}

func (n noting) List(ctx context.Context, r *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	if r.Msg.Root != "" {
		*n.trees = append(*n.trees, r.Msg.Root)
	}
	return n.underWay.List(ctx, r)
}

func (n noting) History(ctx context.Context, r *connect.Request[taskv1.HistoryRequest]) (*connect.Response[taskv1.HistoryResponse], error) {
	*n.histories = append(*n.histories, r.Msg.Root)
	return n.underWay.History(ctx, r)
}

// unanswering is a scheduler that gives no tree and no history until the caller
// gives up. It notes until when each tree was waited for.
type unanswering struct {
	filtering
	waits *[]time.Time
}

func (u unanswering) List(ctx context.Context, r *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	if r.Msg.Root != "" {
		until, _ := ctx.Deadline()
		*u.waits = append(*u.waits, until)
		<-ctx.Done()
		return nil, connect.NewError(connect.CodeDeadlineExceeded, ctx.Err())
	}
	return u.filtering.List(ctx, r)
}

func (u unanswering) History(ctx context.Context, _ *connect.Request[taskv1.HistoryRequest]) (*connect.Response[taskv1.HistoryResponse], error) {
	<-ctx.Done()
	return nil, connect.NewError(connect.CodeDeadlineExceeded, ctx.Err())
}

func TestTheRowsShareOneWaitForTheScheduler(t *testing.T) {
	t.Parallel()
	f := newFiltering()
	for i := range 8 {
		id := fmt.Sprintf("open-%d", i)
		f.tasks = append(f.tasks, asking(t, id, id, taskv1.State_STATE_READY))
	}
	answer := httptest.NewRecorder()
	// Each tree that cannot be read is logged.
	log := slog.New(slog.DiscardHandler)
	var waits []time.Time
	pages.Handler(around(unanswering{f, &waits}), "denden", "", log).ServeHTTP(answer, httptest.NewRequest(http.MethodGet, "/changes", nil))
	if answer.Code != http.StatusOK {
		t.Fatalf("status = %d:\n%s", answer.Code, answer.Body)
	}
	// Every row waits until the same moment, however busy the machine is. A wait
	// for each row would end at another one for each.
	if len(waits) == 0 || slices.ContainsFunc(waits, func(until time.Time) bool { return until.IsZero() || !until.Equal(waits[0]) }) {
		t.Errorf("the rows do not share one wait: %v", waits)
	}
	if rows := strings.Count(answer.Body.String(), `<tr data-task="`); rows != 8 {
		t.Errorf("%d rows, want 8:\n%s", rows, answer.Body)
	}
}

func TestTheChangesMeasureOnlyThoseThatEndedLast(t *testing.T) {
	t.Parallel()
	succeeded := taskv1.State_STATE_SUCCEEDED
	var scheduler underWay
	var want []string
	add := func(id string, state taskv1.State) *taskv1.Task {
		root := asking(t, id, id, state)
		root.Attempts = []*taskv1.Attempt{{}}
		scheduler.tasks = append(scheduler.tasks, root)
		scheduler.history = append(scheduler.history, &taskv1.Transition{Task: id, To: state, At: timestamppb.New(noon)})
		return root
	}
	// Neither another kind of request nor an unfinished change is one of the ten.
	add("other", succeeded).Contract = "another"
	add("open", taskv1.State_STATE_READY)
	// The latest changed come first.
	for i := range 12 {
		id := fmt.Sprintf("done-%02d", i)
		add(id, succeeded)
		if i < 10 {
			want = append(want, id)
		}
	}
	var histories, trees []string
	answer, _ := open(noting{scheduler, &histories, &trees}, "/bootstrap")
	if answer.Code != http.StatusOK {
		t.Fatalf("status = %d:\n%s", answer.Code, answer.Body)
	}
	for what, read := range map[string][]string{"histories": histories, "trees": trees} {
		ended := slices.DeleteFunc(read, func(id string) bool { return id == "open" })
		// What is happening now also reads the other request among the ten that
		// ended last, and nothing a second time.
		if wanted := append(slices.Clone(want), "other"); !slices.Equal(ended, wanted) {
			t.Errorf("read the %s of %q, want %q", what, ended, wanted)
		}
	}
	rows := strings.Split(answer.Body.String(), `<tr data-task="`)[1:]
	if len(rows) != 13 {
		t.Fatalf("%d rows, want 13:\n%s", len(rows), answer.Body)
	}
	for _, row := range rows {
		id, rest, _ := strings.Cut(row, `"`)
		cells, _, _ := strings.Cut(rest, "</tr>")
		empty := strings.HasSuffix(cells, "<td></td><td></td>")
		if measured := slices.Contains(want, id); measured == empty {
			t.Errorf("%s: measured = %t:\n%s", id, measured, cells)
		}
	}
}
