package pages_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
)

// laterBook is read so long after noon, knows of later transitions, and fails
// the histories of the broken requests.
type laterBook struct {
	taskv1connect.TaskServiceClient
	later  *time.Duration
	since  *[]*taskv1.Transition
	broken map[string]bool
}

func (b laterBook) List(ctx context.Context, r *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	response, err := b.TaskServiceClient.List(ctx, r)
	if err != nil {
		return nil, err
	}
	copied := proto.CloneOf(response.Msg)
	copied.ReadAt = timestamppb.New(noon.Add(*b.later))
	return connect.NewResponse(copied), nil
}

func (b laterBook) History(ctx context.Context, r *connect.Request[taskv1.HistoryRequest]) (*connect.Response[taskv1.HistoryResponse], error) {
	if b.broken[r.Msg.Root] {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("secret detail"))
	}
	response, err := b.TaskServiceClient.History(ctx, r)
	if err != nil {
		return nil, err
	}
	for _, change := range *b.since {
		if change.Task == r.Msg.Root+"/write" {
			response.Msg.Transitions = append(response.Msg.Transitions, change)
		}
	}
	return response, nil
}

func TestBootstrapReadsPastAKeptRequestThatChangedLater(t *testing.T) {
	t.Parallel()
	book := changeBook{}
	book.add(t, pastChange{id: "moved", state: failedState, asked: 7 * oneDay, ended: 6 * oneDay})
	book.add(t, pastChange{id: "behind", state: failedState, asked: 2 * oneDay, ended: oneDay})
	api := lessonAPI(book, lessonShelf{})
	later, since := time.Duration(0), []*taskv1.Transition{}
	api.Tasks = laterBook{TaskServiceClient: api.Tasks, later: &later, since: &since}
	handler := lessonPages(api)

	shows(t, unchangedOf(t, handler, ""), "<h2>2 of 2 requests of the last 7 days ended without a change</h2>")
	since = append(since, &taskv1.Transition{Task: "moved/write", At: timestamppb.New(noon)})
	later = 2 * oneDay
	shows(t, unchangedOf(t, handler, ""), "<h2>1 of 1 request of the last 7 days ended without a change</h2>")
}

func TestBootstrapReadsOnPastRequestsThatCannotBeRead(t *testing.T) {
	t.Parallel()
	book, broken := changeBook{}, map[string]bool{}
	for i := range 41 {
		id := fmt.Sprintf("r-%02d", i)
		book.add(t, pastChange{id: id, state: failedState, asked: 50 * time.Hour, ended: time.Duration(i+1) * time.Hour})
		broken[id] = i < 40
	}
	api := lessonAPI(book, lessonShelf{})
	later := time.Duration(0)
	api.Tasks = laterBook{TaskServiceClient: api.Tasks, later: &later, since: &[]*taskv1.Transition{}, broken: broken}
	handler := lessonPages(api)

	shows(t, unchangedOf(t, handler, ""), "Partial: no request without a change is among those")
	shows(t, unchangedOf(t, handler, ""), "Partial: at least 1 request of the last 7 days")
	clear(broken)
	unchangedOf(t, handler, "")
	shows(t, unchangedOf(t, handler, ""), "<h2>41 of 41 requests of the last 7 days ended without a change</h2>")
}
