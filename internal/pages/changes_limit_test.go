package pages_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
)

// noting notes the requests whose history or tree is read.
type noting struct {
	underWay
	histories, trees *[]string
}

func (n noting) List(ctx context.Context, r *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	// What is happening now reads trees of its own, which are not counted here.
	if r.Msg.Progress != taskv1.Progress_PROGRESS_UNSPECIFIED {
		return connect.NewResponse(&taskv1.ListResponse{}), nil
	}
	if r.Msg.Root != "" {
		*n.trees = append(*n.trees, r.Msg.Root)
	}
	return n.underWay.List(ctx, r)
}

func (n noting) History(ctx context.Context, r *connect.Request[taskv1.HistoryRequest]) (*connect.Response[taskv1.HistoryResponse], error) {
	*n.histories = append(*n.histories, r.Msg.Root)
	return n.underWay.History(ctx, r)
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
	answer, _ := open(noting{scheduler, &histories, &trees}, "/changes")
	if answer.Code != http.StatusOK {
		t.Fatalf("status = %d:\n%s", answer.Code, answer.Body)
	}
	for what, read := range map[string][]string{"histories": histories, "trees": trees} {
		ended := slices.DeleteFunc(read, func(id string) bool { return id == "open" })
		if !slices.Equal(ended, want) {
			t.Errorf("read the %s of %q, want %q", what, ended, want)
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
