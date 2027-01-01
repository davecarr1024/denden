//go:build integration

package pages_test

import (
	"context"
	"errors"
	"html"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	taskv1 "github.com/davecarr1024/denden/gen/denden/task/v1"
	"github.com/davecarr1024/denden/gen/denden/task/v1/taskv1connect"
	"github.com/davecarr1024/denden/internal/authority"
	"github.com/davecarr1024/denden/internal/pages"
	"github.com/davecarr1024/denden/internal/propose"
	"github.com/davecarr1024/denden/internal/testkit/servertest"
	tt "github.com/davecarr1024/denden/internal/testkit/tasktest"
)

// requests are stored tasks. Each answer is a copy, because what a reader may not
// see is taken out of it.
type requests struct {
	taskv1connect.TaskServiceClient
	tasks []*taskv1.Task
}

func (r requests) List(_ context.Context, asked *connect.Request[taskv1.ListRequest]) (*connect.Response[taskv1.ListResponse], error) {
	listed := &taskv1.ListResponse{ReadAt: timestamppb.Now()}
	for _, t := range r.tasks {
		if !asked.Msg.WaitingForPerson && !strings.Contains(t.Id, "/") {
			listed.Tasks = append(listed.Tasks, proto.CloneOf(t))
		}
	}
	return connect.NewResponse(listed), nil
}

func (r requests) Get(_ context.Context, asked *connect.Request[taskv1.GetRequest]) (*connect.Response[taskv1.GetResponse], error) {
	for _, t := range r.tasks {
		if t.Id == asked.Msg.Id {
			return connect.NewResponse(&taskv1.GetResponse{Task: proto.CloneOf(t)}), nil
		}
	}
	return nil, connect.NewError(connect.CodeNotFound, errors.New("no such task"))
}

// readBy returns a page as somebody sees it who may only read.
func readBy(t *testing.T, tasks taskv1connect.TaskServiceClient, path string) string {
	t.Helper()
	api := around(tasks)
	api.Tasks = authority.ReadTasks{TaskServiceClient: tasks}
	handler := authority.Entrance(authority.Only([]string{"ann"}))(pages.Handler(api, "denden", "", (&servertest.Logs{}).Logger()))
	request, answer := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, http.NoBody), httptest.NewRecorder()
	request.Header.Set("Tailscale-User-Login", "eve")
	handler.ServeHTTP(answer, request)
	if answer.Code != http.StatusOK {
		t.Fatalf("%s = %d:\n%s", path, answer.Code, answer.Body.String())
	}
	return html.UnescapeString(answer.Body.String())
}

func cancelledFor(id, cause string) *taskv1.Task {
	return &taskv1.Task{Id: id, State: taskv1.State_STATE_CANCELLED, Outcome: &taskv1.Outcome{Kind: &taskv1.Outcome_Failure{
		Failure: &taskv1.Failure{Reason: taskv1.Reason_REASON_CANCELLED, Explanation: "secret", Cause: cause},
	}}}
}

func TestAReaderDoesNotSeeAnExpiredQuestionListedAsUnprepared(t *testing.T) {
	t.Parallel()
	expired, followUp, byHand, unread := propose.NewWishKey(), propose.NewWishKey(), propose.NewWishKey(), propose.NewWishKey()
	question := cancelledFor(expired+"/decide", "")
	question.ExpiresAt = timestamppb.Now()
	stored := requests{tasks: []*taskv1.Task{
		cancelledFor(expired, question.Id), question,
		// Cancelled with a task that took over, which is no question that lapsed.
		cancelledFor(followUp, followUp+"/follow-up"), cancelledFor(followUp+"/follow-up", ""),
		cancelledFor(byHand, ""),
		cancelledFor(unread, unread+"/gone"),
	}}
	for _, root := range stored.tasks {
		if !strings.Contains(root.Id, "/") {
			root.Contract = propose.Propose.Name
		}
	}

	_, listed, _ := strings.Cut(readBy(t, stored, "/for-you"), `<section id="unprepared">`)
	listed, _, _ = strings.Cut(listed, "</section>")
	for key, want := range map[string]bool{expired: false, followUp: true, byHand: true, unread: true} {
		if strings.Contains(listed, key) != want {
			t.Errorf("%s listed is %v, want %v:\n%s", key, !want, want, listed)
		}
	}
}

func TestAReaderIsToldThatAQuestionWasNotAnswered(t *testing.T) {
	t.Parallel()
	question := cancelledFor("job/decide", "")
	question.ExpiresAt = timestamppb.Now()
	body := readBy(t, changing{tree: []*taskv1.Task{cancelledFor("job", question.Id), question}}, "/task?id=job")
	if !strings.Contains(body, `<p class="result">The question was not answered within a week.</p>`) || strings.Contains(body, "secret") {
		t.Errorf("a reader is told:\n%s", body)
	}
}

func TestATaskPageLeadsToWhereItsQuestionIsAnswered(t *testing.T) {
	t.Parallel()
	s := asked(t, "ask")
	s.submit(nil, "old", tt.Review("draft"))
	s.expect("/task?id=ask", http.StatusOK, `href="/decision?id=ask"`, "scripts/denden answer ask")

	// A question without a brief is answered only at a terminal.
	s.lacks("/task?id=old", "/decision?")

	if got := s.post("same-origin", "id=ask&choice=yes"); got != http.StatusSeeOther {
		t.Fatalf("the answer gave %d", got)
	}
	s.lacks("/task?id=ask", "/decision?")
}

// lacks checks that a page is there and does not show a part.
func (s *site) lacks(path, part string) {
	s.t.Helper()
	got, body := servertest.Get(s.t, s.URL+path)
	if got != http.StatusOK || strings.Contains(body, part) {
		s.t.Errorf("%s = %d, want a page without %q:\n%s", path, got, part, body)
	}
}
